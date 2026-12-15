package prove

import (
	"context"
	"math/big"
	"math/rand"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/formancehq/numscript/internal/ansi"
	"github.com/formancehq/numscript/internal/compiler"
	"github.com/formancehq/numscript/internal/funds"
	"github.com/formancehq/numscript/internal/ir"
	"github.com/formancehq/numscript/internal/parser"
	"github.com/formancehq/numscript/internal/prove/encode"
	"github.com/formancehq/numscript/internal/prove/prop"
	"github.com/formancehq/numscript/internal/prove/smt"
	"github.com/formancehq/numscript/internal/typecheck"
	"github.com/stretchr/testify/require"
)

func requireZ3(t *testing.T) {
	t.Helper()
	if err := (smt.Solver{}).Available(); err != nil {
		if os.Getenv("NUMSCRIPT_REQUIRE_Z3") != "" {
			t.Fatal(err)
		}
		t.Skip(err)
	}
}

func loadScript(t *testing.T, path string) Script {
	t.Helper()
	content, err := os.ReadFile(path)
	require.NoError(t, err)
	name := strings.TrimSuffix(filepath.Base(path), filepath.Ext(path))
	if strings.HasSuffix(path, ".ir") {
		instrs, errs := ir.Parse(string(content))
		require.Empty(t, errs)
		return Script{Name: name, Instrs: instrs, Vars: encode.IRVars(instrs)}
	}
	parsed := parser.Parse(string(content))
	require.Empty(t, parsed.Errors)
	instrs, varsEnc, err := compiler.CompileToIR(parsed.Value, nil)
	require.NoError(t, err)
	return Script{Name: name, Instrs: instrs, Vars: varsEnc.Layout()}
}

// randomInputs draws initial balances for keys and values for the number
// vars in [-200, 400], one in four from {0, 50, 100, 150}, and a candidate
// value for each account and string var.
func randomInputs(rng *rand.Rand, keys []encode.Key, p *encode.Problem) (map[encode.Key]*big.Int, encode.VarValues) {
	draw := func() *big.Int {
		if rng.Intn(4) == 0 {
			return big.NewInt([]int64{0, 50, 100, 150}[rng.Intn(4)])
		}
		return big.NewInt(int64(rng.Intn(601)) - 200)
	}
	before := map[encode.Key]*big.Int{}
	for _, k := range keys {
		before[k] = draw()
	}
	values := encode.VarValues{Ints: map[string]*big.Int{}, Strs: map[string]string{}}
	for _, v := range p.VarNames() {
		values.Ints[v] = draw()
	}
	for _, v := range p.StrVars {
		values.Strs[v.Name] = v.Candidates[rng.Intn(len(v.Candidates))]
	}
	return before, values
}

// crossCheck runs the script on random initial balances and var values and
// requires the property to hold on each: the only guard against an unsound
// "valid". Account and string vars take their candidate values and arbitrary
// ones, and a forall is checked on every account of the run.
func crossCheck(t *testing.T, instrs []ir.Instr, p *encode.Problem, res Result, seed int64) {
	t.Helper()
	rng := rand.New(rand.NewSource(seed))
	for trial := 0; trial < 64; trial++ {
		before, vars := randomInputs(rng, p.Keys, p)
		accounts := map[string]struct{}{}
		for _, k := range p.Keys {
			if !prop.IsGenericAccount(k.Account) {
				accounts[k.Account] = struct{}{}
			}
		}
		for _, v := range p.StrVars {
			if rng.Intn(2) == 0 {
				value := arbitrary[rng.Intn(len(arbitrary))]
				if v.Type != typecheck.TypeAccount || funds.ValidateAccount(value) {
					vars.Strs[v.Name] = value
				}
			}
			if v.Type == typecheck.TypeAccount {
				accounts[vars.Strs[v.Name]] = struct{}{}
			}
		}
		replay, err := encode.Replay(context.Background(), instrs, p.VMVars(vars), before, p.Keys, p.MoveKeys)
		require.NoError(t, err)
		for k := range replay.After {
			accounts[k.Account] = struct{}{}
		}
		for k := range accounts {
			key := encode.Key{Account: k, Asset: "USD/2"}
			if before[key] == nil && rng.Intn(2) == 0 {
				before[key] = big.NewInt(int64(rng.Intn(301)) - 100)
			}
		}
		replay, err = encode.Replay(context.Background(), instrs, p.VMVars(vars), before, p.Keys, p.MoveKeys)
		require.NoError(t, err)
		require.True(t, holds(expandOver(t, res.DeclaredFormula(), p, accounts), before, vars, replay),
			"property %q is false on the vm for balances %v, vars %v", res.Property.Name, before, vars)
	}
}

func TestCases(t *testing.T) {
	requireZ3(t)
	propsFiles, err := filepath.Glob("testdata/cases/*.props")
	require.NoError(t, err)
	examples, err := filepath.Glob("examples/*.props")
	require.NoError(t, err)
	require.NotEmpty(t, examples)
	propsFiles = append(propsFiles, examples...)
	require.NotEmpty(t, propsFiles)

	for _, propsPath := range propsFiles {
		scriptPath := strings.TrimSuffix(propsPath, ".props")
		t.Run(filepath.Base(scriptPath), func(t *testing.T) {
			script := loadScript(t, scriptPath)

			propsSrc, err := os.ReadFile(propsPath)
			require.NoError(t, err)
			props, errs := prop.ParseFile(string(propsSrc))
			require.Empty(t, errs)

			expectedSrc, err := os.ReadFile(scriptPath + ".expected")
			require.NoError(t, err)
			expected := map[string]string{}
			var unsupported string
			for _, line := range strings.Split(strings.TrimSpace(string(expectedSrc)), "\n") {
				name, status, ok := strings.Cut(line, ": ")
				require.True(t, ok, "malformed expected line %q", line)
				if name == "unsupported" {
					unsupported = status
					continue
				}
				expected[name] = status
			}

			report, err := Check(context.Background(), script, props, Options{Solver: smt.Solver{Timeout: 10 * time.Second}})
			if unsupported != "" {
				var unsupportedErr encode.UnsupportedError
				require.ErrorAs(t, err, &unsupportedErr)
				require.Equal(t, unsupported, unsupportedErr.Reason)
				return
			}
			require.NoError(t, err)
			require.Len(t, report.Results, len(expected))

			for i, res := range report.Results {
				want, ok := expected[res.Property.Name]
				require.True(t, ok, "no expectation for property %q", res.Property.Name)
				got := res.Status.String()
				if res.Vacuous {
					got = "vacuous"
				}
				require.Equal(t, want, got, "property %q: %v %v", res.Property.Name, res.Err, res.Diffs)
				if res.Status == Valid {
					crossCheck(t, script.Instrs, report.Problem, res, int64(i))
				}
			}
		})
	}
}

func TestPropertyErrors(t *testing.T) {
	requireZ3(t)
	script := loadScript(t, "testdata/cases/simple-send.num")
	for _, src := range []string{
		"after(@nobody, USD/2) == 0",
		// the comparisons fold before the atoms are checked
		"@src != @nobody",
		"forall @x in accounts: @x != @nobody",
	} {
		pr, errs := prop.ParseInline(src)
		require.Empty(t, errs)
		_, err := Check(context.Background(), script, []prop.Property{pr}, Options{})
		var propErr PropertyError
		require.ErrorAs(t, err, &propErr, src)
		require.Len(t, propErr.Errors, 1, src)
		require.Equal(t, "account @nobody is not referenced by the script (known: @dest, @src)", propErr.Errors[0].Msg, src)
	}
}

func TestReportOutput(t *testing.T) {
	requireZ3(t)
	script := loadScript(t, "testdata/cases/simple-send.num")
	src, err := os.ReadFile("testdata/cases/simple-send.num.props")
	require.NoError(t, err)
	props, errs := prop.ParseFile(string(src))
	require.Empty(t, errs)
	report, err := Check(context.Background(), script, props, Options{Solver: smt.Solver{Timeout: 10 * time.Second}})
	require.NoError(t, err)
	require.Equal(t, 1, report.ExitCode())

	out := report.Pretty()
	require.NotContains(t, out, "vacuous")
	require.Contains(t, out, "src_never_negative: after(@src, USD/2) >= 0")
	require.Contains(t, out, "initial balances:")
	require.Contains(t, out, "missing funds")
	require.Contains(t, out, "6 valid, 1 counterexample")

	js, err := report.JSON("simple-send.num")
	require.NoError(t, err)
	require.Contains(t, string(js), `"status": "counterexample"`)
	require.Contains(t, string(js), `"outcome": "fails"`)
}

// A var ranges over every integer: the only way the overdraft send fails is
// a negative amount, and the report shows its value.
func TestNegativeVarCounterexample(t *testing.T) {
	requireZ3(t)
	script := loadScript(t, "testdata/cases/number-var-negative.num")
	pr, errs := prop.ParseInline("always_succeeds: success")
	require.Empty(t, errs)
	report, err := Check(context.Background(), script, []prop.Property{pr}, Options{Solver: smt.Solver{}})
	require.NoError(t, err)
	res := report.Results[0]
	require.Equal(t, Counterexample, res.Status)
	require.Negative(t, res.Vars.Ints["amount"].Sign())
	require.Equal(t, encode.NegativeAmount, res.Replay.FailKind)

	out := report.Pretty()
	require.Contains(t, out, "  variables:\n    $amount = "+res.Vars.Ints["amount"].String()+"\n")
	js, err := report.JSON("number-var-negative.num")
	require.NoError(t, err)
	require.Contains(t, string(js), `"vars": {`+"\n"+`          "amount": `+res.Vars.Ints["amount"].String())
}

func TestVarPropertyErrors(t *testing.T) {
	script := loadScript(t, "testdata/cases/number-var.num")
	pr, errs := prop.ParseInline("$m >= 0")
	require.Empty(t, errs)
	_, err := Check(context.Background(), script, []prop.Property{pr}, Options{})
	var propErr PropertyError
	require.ErrorAs(t, err, &propErr)
	require.Equal(t, "$m is not a number variable of the script (known: $n)", propErr.Errors[0].Msg)

	_, err = Check(context.Background(), loadScript(t, "testdata/cases/simple-send.num"), []prop.Property{pr}, Options{})
	require.ErrorAs(t, err, &propErr)
	require.Equal(t, "$m is not a number variable of the script (known: none)", propErr.Errors[0].Msg)
}

// A refutation outranks an unknown, in either order; a tool or solver
// problem outranks both.
func TestExitCodePrecedence(t *testing.T) {
	report := func(statuses ...Status) *Report {
		r := &Report{}
		for _, s := range statuses {
			r.Results = append(r.Results, Result{Status: s})
		}
		return r
	}
	require.Equal(t, 0, report(Valid, Valid).ExitCode())
	require.Equal(t, 1, report(Counterexample, Unknown).ExitCode())
	require.Equal(t, 1, report(Unknown, Counterexample).ExitCode())
	require.Equal(t, 2, report(Valid, Unknown).ExitCode())
	require.Equal(t, 3, report(Counterexample, SolverError, Unknown).ExitCode())
	require.Equal(t, 3, report(ToolBug, Counterexample).ExitCode())
}

// A valid property whose premise no run satisfies is reported as vacuous.
func TestReportVacuous(t *testing.T) {
	requireZ3(t)
	script := loadScript(t, "testdata/cases/vacuous.num")
	src, err := os.ReadFile("testdata/cases/vacuous.num.props")
	require.NoError(t, err)
	props, errs := prop.ParseFile(string(src))
	require.Empty(t, errs)
	report, err := Check(context.Background(), script, props, Options{Solver: smt.Solver{}})
	require.NoError(t, err)
	require.Equal(t, 0, report.ExitCode())

	out := report.Pretty()
	require.Contains(t, out, ansi.ColorYellow("!")+" anything        vacuous")
	require.Contains(t, out, "anything: success => received(@dest, USD/2) == 1000000\n  valid only because no run satisfies its premise")
	require.Contains(t, out, "2 valid (1 vacuous)")

	js, err := report.JSON("vacuous.num")
	require.NoError(t, err)
	require.Contains(t, string(js), `"vacuous": true`)
}
