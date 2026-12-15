package prove

import (
	"context"
	"math/big"
	"math/rand"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/formancehq/numscript/internal/ansi"
	"github.com/formancehq/numscript/internal/funds"
	"github.com/formancehq/numscript/internal/prove/encode"
	"github.com/formancehq/numscript/internal/prove/prop"
	"github.com/formancehq/numscript/internal/prove/smt"
	"github.com/formancehq/numscript/internal/typecheck"
	"github.com/stretchr/testify/require"
)

const walletDir = "testdata/system/wallet"

const p2pDir = "testdata/system/p2p"

func loadSystem(t *testing.T, names ...string) []Script {
	t.Helper()
	return loadSystemFrom(t, walletDir, names...)
}

func loadSystemFrom(t *testing.T, dir string, names ...string) []Script {
	t.Helper()
	var scripts []Script
	for _, n := range names {
		scripts = append(scripts, loadScript(t, filepath.Join(dir, n+".num")))
	}
	return scripts
}

func loadSpec(t *testing.T, name string) []prop.Property {
	t.Helper()
	return loadSpecFrom(t, walletDir, name)
}

func loadSpecFrom(t *testing.T, dir, name string) []prop.Property {
	t.Helper()
	content, err := os.ReadFile(filepath.Join(dir, name))
	require.NoError(t, err)
	props, errs := prop.ParseFile(string(content))
	require.Empty(t, errs)
	return props
}

// statuses summarizes a report as "name: script=status ..." lines.
func statuses(r *SystemReport) map[string]string {
	out := map[string]string{}
	for _, inv := range r.Invariants {
		var parts []string
		if !inv.BaseHolds {
			parts = append(parts, "zero=fails")
		}
		for _, p := range inv.Preserved {
			if p.Status != Valid {
				parts = append(parts, p.Script+"="+p.Status.String())
			}
		}
		out["inv "+inv.Property.Name] = strings.Join(parts, " ")
	}
	for _, st := range r.Steps {
		var parts []string
		for _, res := range st.Results {
			if res.Status != Valid {
				parts = append(parts, res.Script+"="+res.Status.String())
			}
		}
		out["step "+st.Property.Name] = strings.Join(parts, " ")
	}
	return out
}

var wallet = []string{"deposit", "transfer", "fee", "withdraw"}

func TestSystemWallet(t *testing.T) {
	requireZ3(t)
	ctx := context.Background()

	r, err := CheckSystem(ctx, loadSystem(t, wallet...), loadSpec(t, "wallet.spec"), Options{Solver: smt.Solver{}})
	require.NoError(t, err)
	require.Equal(t, map[string]string{
		"inv users_non_negative":            "",
		"inv fees_non_negative":             "",
		"inv world_only_issues":             "",
		"inv conservation":                  "",
		"step fees_never_decrease":          "",
		"step runs_keep_users_non_negative": "",
	}, statuses(r))
	require.True(t, r.InvariantsProved())
	require.Equal(t, 0, r.ExitCode())
	randomWalk(t, ctx, loadSystem(t, wallet...), r)
}

// Without conservation, world_only_issues is true but not inductive: the
// induction step for withdraw starts from a state where a user holds money
// @world never issued.
func TestSystemWalletWeak(t *testing.T) {
	requireZ3(t)
	r, err := CheckSystem(context.Background(), loadSystem(t, wallet...), loadSpec(t, "weak.spec"), Options{Solver: smt.Solver{}})
	require.NoError(t, err)
	require.Equal(t, "withdraw=counterexample", statuses(r)["inv world_only_issues"])
	for _, inv := range r.Invariants {
		if inv.Property.Name != "world_only_issues" {
			continue
		}
		cti := inv.Preserved[3]
		require.Equal(t, "withdraw", cti.Script)
		world := cti.Before[encode.Key{Account: "world", Asset: "USD/2"}]
		bob := cti.Before[encode.Key{Account: "users:bob", Asset: "USD/2"}]
		require.True(t, world.Sign() <= 0 && bob.Cmp(big.NewInt(50)) >= 0 && new(big.Int).Add(world, big.NewInt(50)).Sign() > 0,
			"the CTI is a state the invariants allow and withdraw breaks: world=%s bob=%s", world, bob)
	}
	require.Equal(t, 1, r.ExitCode())
}

// Preservation assumes every invariant: with contradictory invariants every
// preservation check passes, so the one that holds at zero passes its own
// checks while deposit breaks it.
func TestSystemConditionalInvariant(t *testing.T) {
	requireZ3(t)
	props, errs := prop.ParseFile(`
inv positive: bal(@users:alice, USD/2) > 0
inv not_positive: bal(@users:alice, USD/2) <= 0
`)
	require.Empty(t, errs)
	r, err := CheckSystem(context.Background(), loadSystem(t, "deposit"), props, Options{Solver: smt.Solver{}})
	require.NoError(t, err)
	require.False(t, r.Invariants[0].ChecksPass())
	require.True(t, r.Invariants[1].ChecksPass())
	require.False(t, r.InvariantsProved())
	require.Equal(t, 1, r.ExitCode())
	out := r.Pretty()
	require.Contains(t, out, mark(false)+" positive      not proved")
	require.Contains(t, out, ansi.ColorYellow("!")+" not_positive  conditional")
	require.NotContains(t, out, "  proved ")
}

// An overdraft on a user account breaks the non-negativity of users.
func TestSystemWalletOverdraft(t *testing.T) {
	requireZ3(t)
	r, err := CheckSystem(context.Background(), loadSystem(t, append(wallet, "advance")...), loadSpec(t, "wallet.spec"), Options{Solver: smt.Solver{}})
	require.NoError(t, err)
	got := statuses(r)
	require.Equal(t, "advance=counterexample", got["inv users_non_negative"])
	require.Equal(t, "advance=counterexample", got["step runs_keep_users_non_negative"])
	require.Equal(t, "", got["inv conservation"])
	require.False(t, r.InvariantsProved())
}

// A script var is a free input of every run: the invariants survive a deposit
// of any amount, and a step scoped to the deposit can name the amount.
func TestSystemVars(t *testing.T) {
	requireZ3(t)
	ctx := context.Background()
	scripts := loadSystem(t, append(wallet, "deposit_n")...)
	r, err := CheckSystem(ctx, scripts, loadSpec(t, "vars.spec"), Options{Solver: smt.Solver{}})
	require.NoError(t, err)
	got := statuses(r)
	for _, name := range []string{"inv users_non_negative", "inv fees_non_negative", "inv world_only_issues", "inv conservation", "step deposit_credits"} {
		require.Equal(t, "", got[name], name)
	}
	require.Equal(t, "deposit_n=counterexample", got["step deposit_positive"])
	require.True(t, r.InvariantsProved())
	for _, st := range r.Steps {
		if st.Property.Script != "" {
			require.Len(t, st.Results, 1)
			require.Equal(t, "deposit_n", st.Results[0].Script)
		}
		if st.Property.Name == "deposit_positive" {
			require.Equal(t, "0", st.Results[0].Vars.Ints["n"].String())
		}
	}
	require.Contains(t, r.Pretty(), "  variables:\n    $n = 0\n")
	require.Equal(t, 1, r.ExitCode())
	randomWalk(t, ctx, scripts, r)
}

// Account and string vars make each script a family of transactions over
// every account: the invariants hold for every user, and the steps scoped
// to a script name its account vars.
func TestSystemAccountVars(t *testing.T) {
	requireZ3(t)
	ctx := context.Background()
	scripts := loadSystemFrom(t, p2pDir, "deposit", "transfer", "withdraw", "payout")
	r, err := CheckSystem(ctx, scripts, loadSpecFrom(t, p2pDir, "p2p.spec"), Options{Solver: smt.Solver{}})
	require.NoError(t, err)
	require.Equal(t, map[string]string{
		"inv users_non_negative":             "",
		"inv treasury_non_negative":          "",
		"step transfer_leaves_world":         "",
		"step deposit_credits":               "",
		"step deposit_is_paid_by_world":      "",
		"step payout_leaves_world":           "payout=counterexample",
		"step payout_leaves_world_otherwise": "",
		"step payout_spares_treasury":        "payout=counterexample",
	}, statuses(r))
	require.True(t, r.InvariantsProved())
	for _, st := range r.Steps {
		switch st.Property.Name {
		case "payout_leaves_world":
			vars := st.Results[0].Vars.Strs
			require.True(t, vars["from"] == "world" || vars["to"] == "world", "vars %v", vars)
		case "payout_spares_treasury":
			require.Equal(t, "treasury", st.Results[0].Vars.Strs["from"])
		}
	}
	require.Contains(t, r.Pretty(), "    $from = @treasury\n")
	randomWalk(t, ctx, scripts, r)
}

// An overdraft on any user breaks the non-negativity of users: the
// counterexample is a user nobody names.
func TestSystemAccountVarsOverdraft(t *testing.T) {
	requireZ3(t)
	scripts := loadSystemFrom(t, p2pDir, "deposit", "transfer", "withdraw", "advance")
	props, errs := prop.ParseFile("inv users_non_negative: forall @u in @users:*: bal(@u, USD/2) >= 0")
	require.Empty(t, errs)
	r, err := CheckSystem(context.Background(), scripts, props, Options{Solver: smt.Solver{}})
	require.NoError(t, err)
	require.Equal(t, "advance=counterexample", statuses(r)["inv users_non_negative"])
	cti := r.Invariants[0].Preserved[3]
	id := cti.Vars.Strs["id"]
	require.True(t, cti.Problem.IsFresh(id), "$id = %q", id)
	require.Negative(t, cti.Replay.After[encode.Key{Account: "users:" + id, Asset: "USD/2"}].Sign())

	// an invariant about deeper accounts is broken by an id of two segments
	props, errs = prop.ParseFile("inv deep_users_non_negative: forall @u in @users:*:*: bal(@u, USD/2) >= 0")
	require.Empty(t, errs)
	r, err = CheckSystem(context.Background(), scripts, props, Options{Solver: smt.Solver{}})
	require.NoError(t, err)
	require.Equal(t, "advance=counterexample", statuses(r)["inv deep_users_non_negative"])
	require.Len(t, strings.Split(r.Invariants[0].Preserved[3].Vars.Strs["id"], ":"), 2)
}

func TestSystemRejects(t *testing.T) {
	scripts := loadSystem(t, "deposit")
	cases := []struct{ spec, want string }{
		{"prop a: success", "a system takes 'inv' and 'step' declarations; 'prop' is for one script (use prove)"},
		{"inv a: before(@world, USD/2) <= 0", "an invariant is about one ledger state: use bal(@world, USD/2), not before()"},
		{"step a: bal(@world, USD/2) <= 0", "bal() is for invariants (inv); about a run, use before() or after()"},
		{"inv a: bal(@nobody, USD/2) <= 0", "account @nobody is not referenced by the script"},
		{"inv a: forall @x in @users:*: @x != @users:nobody", "account @users:nobody is not referenced by the script"},
		{"inv a: success => bal(@world, USD/2) <= 0", "success and fails need a run"},
		{"inv a: bal(@world, USD/2) <= $n", "an invariant is about one ledger state, which has no variables: it cannot name $n"},
		{"step a: success => $n > 0", "this step is about every script: to name $n, scope it to one script with 'step a on <script>: ...'"},
		{"step a on nope: success", `no script is named "nope" (scripts: deposit)`},
		{"step a on deposit: $n > 0", "$n is not a number variable of the script (known: none)"},
	}
	for _, c := range cases {
		t.Run(c.spec, func(t *testing.T) {
			props, errs := prop.ParseFile(c.spec)
			require.Empty(t, errs)
			_, err := CheckSystem(context.Background(), scripts, props, Options{Solver: smt.Solver{}})
			require.ErrorContains(t, err, c.want)
		})
	}
}

// arbitrary are var values no candidate list holds: the proofs must cover
// them through the candidate of their class.
var arbitrary = []string{"zed", "users:zed", "users:yan", "users:a:b", "users:zed:card", "treasury", "world", "fees", "a:b:c:d", "not an account", "users:", ":x"}

// expandOver expands a declared formula over the accounts of one concrete
// run, so that a forall is checked on every account that exists in it.
func expandOver(t *testing.T, f prop.Expr, p *encode.Problem, accounts map[string]struct{}) prop.Expr {
	t.Helper()
	bound := prop.BindVars(f, func(name string) bool {
		_, ok := p.StrVar(name)
		return ok
	})
	expanded, _, errs := prop.Expand(bound, sortedSet(accounts))
	require.Empty(t, errs)
	return expanded
}

// randomWalk runs random sequences of the scripts on the vm from the
// all-zero ledger, and requires every proved invariant to hold in every
// state reached, and every valid step property on every run: the guard
// against an unsound proof. The number vars take random values, negative
// ones included; the account and string vars take their candidate values and
// arbitrary ones, and each forall is checked on every account of the run.
func randomWalk(t *testing.T, ctx context.Context, scripts []Script, r *SystemReport) {
	t.Helper()
	rng := rand.New(rand.NewSource(1))
	for walk := 0; walk < 50; walk++ {
		state := map[encode.Key]*big.Int{}
		accounts := map[string]struct{}{}
		for _, a := range r.Accounts {
			accounts[a] = struct{}{}
		}
		for step := 0; step < 40; step++ {
			i := rng.Intn(len(scripts))
			p := r.Problems[i]
			_, vars := randomInputs(rng, nil, p)
			for _, v := range p.StrVars {
				if rng.Intn(2) == 0 {
					value := arbitrary[rng.Intn(len(arbitrary))]
					if v.Type != typecheck.TypeAccount || funds.ValidateAccount(value) {
						vars.Strs[v.Name] = value
					}
				}
			}
			out, err := encode.Replay(ctx, scripts[i].Instrs, encode.VMVars(scripts[i].Vars, vars), state, nil, nil)
			require.NoError(t, err)
			for k := range out.After {
				accounts[k.Account] = struct{}{}
			}
			for _, st := range r.Steps {
				for _, res := range st.Results {
					if res.Script == scripts[i].Name && res.Status == Valid {
						require.True(t, holds(expandOver(t, st.Property.Formula, p, accounts), state, vars, out),
							"step %s fails on %s at walk %d step %d, vars %v", st.Property.Name, scripts[i].Name, walk, step, vars)
					}
				}
			}
			next := map[encode.Key]*big.Int{}
			for k, v := range state {
				next[k] = v
			}
			if out.Success {
				for k, v := range out.After {
					next[k] = v
				}
			}
			state = next
			for _, inv := range r.Invariants {
				if r.InvariantsProved() {
					require.True(t, prop.Eval(expandOver(t, inv.Property.Formula, p, accounts), stateLookup(beforeState(state)), true),
						"inv %s is violated after %s at walk %d step %d, vars %v: %v", inv.Property.Name, scripts[i].Name, walk, step, vars, state)
				}
			}
		}
	}
}

func TestCheckForall(t *testing.T) {
	requireZ3(t)
	script := loadScript(t, "testdata/cases/simple-send.num")
	props, errs := prop.ParseFile(`
prop only_src_sends: forall @x in accounts: @x != @src => sent(@x, USD/2) == 0
prop nobody_ends_negative: forall @x in accounts: success => after(@x, USD/2) >= 0
`)
	require.Empty(t, errs)
	r, err := Check(context.Background(), script, props, Options{Solver: smt.Solver{}})
	require.NoError(t, err)
	require.Equal(t, Valid, r.Results[0].Status)
	require.Equal(t, "forall @x in accounts: @x != @src => sent(@x, USD/2) == 0", prop.Dump(r.Results[0].DeclaredFormula()))
	// @dest may start far below zero
	require.Equal(t, Counterexample, r.Results[1].Status)
}

func TestSystemExitCodePrecedence(t *testing.T) {
	res := func(s Status) ScriptResult { return ScriptResult{Result: Result{Status: s}} }
	inv := func(base bool, statuses ...Status) InvariantReport {
		r := InvariantReport{BaseHolds: base}
		for _, s := range statuses {
			r.Preserved = append(r.Preserved, res(s))
		}
		return r
	}
	step := func(statuses ...Status) StepReport {
		var r StepReport
		for _, s := range statuses {
			r.Results = append(r.Results, res(s))
		}
		return r
	}
	cases := []struct {
		r    SystemReport
		want int
	}{
		{SystemReport{Invariants: []InvariantReport{inv(true, Valid)}}, 0},
		{SystemReport{Invariants: []InvariantReport{inv(false, Unknown)}}, 1},
		{SystemReport{Invariants: []InvariantReport{inv(true, Unknown, Counterexample)}}, 1},
		{SystemReport{Invariants: []InvariantReport{inv(true, Counterexample, Unknown)}}, 1},
		{SystemReport{Invariants: []InvariantReport{inv(true, Unknown)}, Steps: []StepReport{step(Counterexample)}}, 1},
		{SystemReport{Invariants: []InvariantReport{inv(true, Counterexample)}, Steps: []StepReport{step(Unknown)}}, 1},
		{SystemReport{Steps: []StepReport{step(Valid, Unknown)}}, 2},
		{SystemReport{Invariants: []InvariantReport{inv(false)}, Steps: []StepReport{step(SolverError)}}, 3},
	}
	for i, c := range cases {
		require.Equal(t, c.want, c.r.ExitCode(), "case %d", i)
	}
}
