package prove

import (
	"context"
	"math/big"
	"math/rand"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/formancehq/numscript/internal/prove/encode"
	"github.com/formancehq/numscript/internal/prove/prop"
	"github.com/formancehq/numscript/internal/prove/smt"
	"github.com/stretchr/testify/require"
)

const walletDir = "testdata/system/wallet"

func loadSystem(t *testing.T, names ...string) []Script {
	t.Helper()
	var scripts []Script
	for _, n := range names {
		scripts = append(scripts, loadScript(t, filepath.Join(walletDir, n+".num")))
	}
	return scripts
}

func loadSpec(t *testing.T, name string) []prop.Property {
	t.Helper()
	content, err := os.ReadFile(filepath.Join(walletDir, name))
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
			require.Equal(t, "0", st.Results[0].Vars["n"].String())
		}
	}
	require.Contains(t, r.Pretty(), "  variables:\n    $n = 0\n")
	require.Equal(t, 1, r.ExitCode())
	randomWalk(t, ctx, scripts, r)
}

func TestSystemRejects(t *testing.T) {
	scripts := loadSystem(t, "deposit")
	cases := []struct{ spec, want string }{
		{"prop a: success", "a system takes 'inv' and 'step' declarations; 'prop' is for one script (use prove)"},
		{"inv a: before(@world, USD/2) <= 0", "an invariant is about one ledger state: use bal(@world, USD/2), not before()"},
		{"step a: bal(@world, USD/2) <= 0", "bal() is for invariants (inv); about a run, use before() or after()"},
		{"inv a: bal(@nobody, USD/2) <= 0", "account @nobody is not referenced by the script"},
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

// randomWalk runs random sequences of the scripts on the vm from the
// all-zero ledger, with random values for their number vars (negative ones
// included), and requires every proved invariant to hold in every state
// reached, and every valid step property on every run: the guard against an
// unsound proof.
func randomWalk(t *testing.T, ctx context.Context, scripts []Script, r *SystemReport) {
	t.Helper()
	rng := rand.New(rand.NewSource(1))
	for walk := 0; walk < 50; walk++ {
		state := map[encode.Key]*big.Int{}
		for step := 0; step < 40; step++ {
			i := rng.Intn(len(scripts))
			var names []string
			for _, v := range scripts[i].Vars {
				names = append(names, v.Name)
			}
			_, vars := randomInputs(rng, nil, names)
			out, err := encode.Replay(ctx, scripts[i].Instrs, encode.VMVars(scripts[i].Vars, vars), state, nil, nil)
			require.NoError(t, err)
			for _, st := range r.Steps {
				for _, res := range st.Results {
					if res.Script == scripts[i].Name && res.Status == Valid {
						require.True(t, prop.Eval(st.Expanded, lookup(state, vars, out), out.Success),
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
				if inv.Proved() {
					require.True(t, prop.Eval(inv.Expanded, stateLookup(beforeState(state)), true),
						"inv %s is violated after %s at walk %d step %d: %v", inv.Property.Name, scripts[i].Name, walk, step, state)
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
