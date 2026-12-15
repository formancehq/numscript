package encode

import (
	"context"
	"encoding/json"
	"errors"
	"maps"
	"math/big"
	"math/rand"
	"path/filepath"
	"sort"
	"strconv"
	"testing"

	"github.com/formancehq/numscript/internal/compiler"
	"github.com/formancehq/numscript/internal/funds"
	"github.com/formancehq/numscript/internal/gen"
	"github.com/formancehq/numscript/internal/interpreter"
	"github.com/formancehq/numscript/internal/parser"
	"github.com/formancehq/numscript/internal/specs_format"
	"github.com/formancehq/numscript/internal/typecheck"
	"github.com/formancehq/numscript/internal/vm"
	"github.com/stretchr/testify/require"
)

const scriptsFolder = "../../interpreter/testdata/script-tests"

type coverage struct {
	encoded int
	cases   int
	skipped map[string]int
}

func (c *coverage) skip(reason string) {
	if c.skipped == nil {
		c.skipped = map[string]int{}
	}
	c.skipped[reason]++
}

func (c *coverage) log(t *testing.T, what string) {
	t.Helper()
	reasons := make([]string, 0, len(c.skipped))
	for r := range c.skipped {
		reasons = append(reasons, r)
	}
	sort.Strings(reasons)
	t.Logf("%s: %d encoded, %d cases checked", what, c.encoded, c.cases)
	for _, r := range reasons {
		t.Logf("  skipped %d: %s", c.skipped[r], r)
	}
}

func beforeOf(rows interpreter.Balances) (map[Key]*big.Int, bool) {
	out := map[Key]*big.Int{}
	for _, row := range rows {
		if row.Color != "" || row.Scope != "" {
			return nil, false
		}
		amount := row.Amount
		if amount == nil {
			amount = new(big.Int)
		}
		out[Key{row.Account, row.Asset}] = amount
	}
	return out, true
}

// varInputs gives the model the vars' values and the VM the payload the
// compiler's own VarsEncoder builds from the same raw values, so a slot the
// encoder reads differently from the VM shows as a disagreement.
func varInputs(t *testing.T, enc compiler.VarsEncoder, raw map[string]string) (VarValues, *vm.Vars, bool) {
	t.Helper()
	payload, err := enc.Encode(raw)
	if err != nil {
		return VarValues{}, nil, false
	}
	vals := VarValues{Ints: map[string]*big.Int{}, Strs: map[string]string{}}
	for _, l := range enc.Layout() {
		switch l.Type {
		case typecheck.TypeNumber:
			n, ok := funds.ParseNumber(raw[l.Name])
			require.True(t, ok, "$%s = %q", l.Name, raw[l.Name])
			vals.Ints[l.Name] = n
		case typecheck.TypeAccount, typecheck.TypeString:
			vals.Strs[l.Name] = raw[l.Name]
		}
	}
	return vals, &payload, true
}

// withValues asks the encoder to also check the given raw values of the
// account and string vars, so that a test can run the payload it was given.
func withValues(layout []compiler.VarLayout, raws ...map[string]string) Options {
	opts := Options{Vars: layout, Candidates: map[string][]string{}}
	for _, raw := range raws {
		for _, l := range layout {
			v, ok := raw[l.Name]
			if !ok || (l.Type != typecheck.TypeAccount && l.Type != typecheck.TypeString) {
				continue
			}
			if l.Type == typecheck.TypeAccount && !funds.ValidateAccount(v) {
				continue
			}
			opts.Candidates[l.Name] = append(opts.Candidates[l.Name], v)
		}
	}
	return opts
}

// Every spec script the encoder accepts must agree with the VM on every test
// case's balances.
func TestSpecCorpusAgreesWithVM(t *testing.T) {
	rawSpecs, err := specs_format.ReadSpecsFiles([]string{scriptsFolder})
	require.NoError(t, err)

	var cov coverage
	for _, rawSpec := range rawSpecs {
		rel, err := filepath.Rel(scriptsFolder, rawSpec.NumscriptPath)
		require.NoError(t, err)

		var specs specs_format.Specs
		require.NoError(t, json.Unmarshal(rawSpec.SpecsFileContent, &specs))

		parsed := parser.Parse(rawSpec.NumscriptContent)
		require.Empty(t, parsed.Errors, rel)
		flags := map[string]struct{}{}
		for _, f := range specs.FeatureFlags {
			flags[f] = struct{}{}
		}
		instrs, varsEnc, err := compiler.CompileToIR(parsed.Value, flags)
		if err != nil {
			cov.skip("compile: " + err.Error())
			continue
		}
		raws := []map[string]string{specs.Vars}
		for _, tc := range specs.TestCases {
			raws = append(raws, tc.Vars)
		}
		p, err := EncodeWith(instrs, withValues(varsEnc.Layout(), raws...))
		var unsupported UnsupportedError
		if errors.As(err, &unsupported) {
			cov.skip(unsupported.Reason)
			continue
		}
		require.NoError(t, err, rel)
		cov.encoded++

		for _, tc := range specs.TestCases {
			before, ok := beforeOf(specs_format.MergeBalances(specs.Balances, tc.Balances))
			if !ok {
				cov.skip("colored or scoped balances")
				continue
			}
			raw := maps.Clone(specs.Vars)
			if raw == nil {
				raw = map[string]string{}
			}
			maps.Copy(raw, tc.Vars)
			vals, payload, ok := varInputs(t, varsEnc, raw)
			if !ok {
				cov.skip("invalid vars payload")
				continue
			}
			t.Run(rel+"/"+tc.It, func(t *testing.T) {
				model := p.OutcomeFromBalances(before, vals)
				replay, err := Replay(context.Background(), instrs, payload, before, p.Keys, p.MoveKeys)
				require.NoError(t, err)
				require.Empty(t, Compare(model, replay))
			})
			cov.cases++
		}
	}
	cov.log(t, "spec corpus")
	require.Greater(t, cov.encoded, 40)
}

// Generated scripts lean on vars and metadata; the ones that encode must
// agree with the VM on the generated vars and on random number var values,
// negative ones included.
func TestGeneratedScriptsAgreeWithVM(t *testing.T) {
	var cov coverage
	for seed := int64(0); seed < 200; seed++ {
		g := gen.Generate(rand.New(rand.NewSource(seed)))
		parsed := parser.Parse(g.Script)
		if len(parsed.Errors) != 0 {
			cov.skip("parse error")
			continue
		}
		flags := map[string]struct{}{}
		for _, f := range g.Flags {
			flags[f] = struct{}{}
		}
		instrs, varsEnc, err := compiler.CompileToIR(parsed.Value, flags)
		if err != nil {
			cov.skip("compile error")
			continue
		}
		p, err := EncodeWith(instrs, withValues(varsEnc.Layout(), g.Vars))
		var unsupported UnsupportedError
		if errors.As(err, &unsupported) {
			cov.skip(unsupported.Reason)
			continue
		}
		require.NoError(t, err, "seed %d", seed)
		cov.encoded++

		before := map[Key]*big.Int{}
		for k, v := range g.Balances {
			before[Key{k.Account, k.Asset}] = v
		}
		rng := rand.New(rand.NewSource(seed))
		for trial := 0; trial < 5; trial++ {
			raw := maps.Clone(g.Vars)
			if trial > 0 {
				for _, l := range varsEnc.Layout() {
					if l.Type == typecheck.TypeNumber {
						raw[l.Name] = strconv.Itoa(rng.Intn(601) - 200)
					}
					// every candidate is a value to check: @world, the other
					// accounts of the script, the fresh ones
					if sv, ok := p.StrVar(l.Name); ok {
						raw[l.Name] = sv.Candidates[rng.Intn(len(sv.Candidates))]
					}
				}
			}
			vals, payload, ok := varInputs(t, varsEnc, raw)
			require.True(t, ok, "seed %d: invalid vars %v", seed, raw)
			model := p.OutcomeFromBalances(before, vals)
			replay, err := Replay(context.Background(), instrs, payload, before, p.Keys, p.MoveKeys)
			require.NoError(t, err, "seed %d", seed)
			require.Empty(t, Compare(model, replay), "seed %d, vars %v:\n%s", seed, raw, g.Script)
			cov.cases++
		}
	}
	cov.log(t, "generated scripts")
}

// Generated scripts all declare account vars, which the encoder rejects, so
// number vars get their own differential check: scripts where a var drives
// an amount, a cap, an overdraft bound, a save and an arithmetic expression,
// run on random balances and random var values, negative ones included.
func TestNumberVarsAgreeWithVM(t *testing.T) {
	scripts := []string{
		`vars { number $n }
send [USD/2 $n] (source = @src destination = @dest)`,
		`vars { number $cap number $n }
send [USD/2 $n] (
  source = { max [USD/2 $cap] from @a  @b }
  destination = @dest
)`,
		`vars { number $od number $n }
send [USD/2 $n] (
  source = @src allowing overdraft up to [USD/2 $od]
  destination = { max [USD/2 $n] to @x  remaining kept }
)`,
		`vars { number $keep number $n }
save [USD/2 $keep] from @src
send [USD/2 $n] (source = @src destination = @dest)`,
		`vars { number $a number $b }
send [USD/2 $a + $b - 10] (
  source = { @src  @world }
  destination = { 1/3 to @x  remaining to @y }
)`,
		`vars { number $n }
send [USD/2 *] (
  source = { max [USD/2 $n] from @src }
  destination = @dest
)`,
	}
	rng := rand.New(rand.NewSource(7))
	for i, src := range scripts {
		parsed := parser.Parse(src)
		require.Empty(t, parsed.Errors, "script %d", i)
		instrs, varsEnc, err := compiler.CompileToIR(parsed.Value, nil)
		require.NoError(t, err, "script %d", i)
		p, err := Encode(instrs, varsEnc.Layout(), nil, nil)
		require.NoError(t, err, "script %d", i)
		require.NotEmpty(t, p.VarDecls)
		for trial := 0; trial < 200; trial++ {
			before := map[Key]*big.Int{}
			for _, k := range p.Keys {
				before[k] = big.NewInt(int64(rng.Intn(601) - 200))
			}
			raw := map[string]string{}
			for _, l := range varsEnc.Layout() {
				raw[l.Name] = strconv.Itoa(rng.Intn(601) - 200)
			}
			vals, payload, ok := varInputs(t, varsEnc, raw)
			require.True(t, ok)
			model := p.OutcomeFromBalances(before, vals)
			replay, err := Replay(context.Background(), instrs, payload, before, p.Keys, p.MoveKeys)
			require.NoError(t, err)
			require.Empty(t, Compare(model, replay), "script %d, balances %v, vars %v:\n%s", i, before, raw, src)
		}
	}
}

func TestVarRejections(t *testing.T) {
	interp := map[string]struct{}{"experimental-account-interpolation": {}}
	cases := []struct {
		src, want string
		flags     map[string]struct{}
	}{
		{src: `vars { asset $a }
send [$a 1] (source = @src destination = @d)`, want: "asset variable $a is not supported: write the asset literally, with a `number $n` for the amount: `[USD/2 $n]`"},
		{src: `vars { monetary $m }
send $m (source = @src destination = @d)`, want: "monetary variable $m is not supported: declare `number $m` and write the monetary as `[USD/2 $m]`"},
		{src: `vars { portion $p }
send [USD/2 1] (source = @src destination = { $p to @a  remaining to @b })`, want: "portion variable $p is not supported"},
		{src: `vars { string $a string $b }
send [USD/2 1] (source = @src destination = @users:$a:$b)`, flags: interp,
			want: "an account name built from more than one variable ($a and $b) is not supported"},
		{src: `vars { string $a string $b }
send [USD/2 1] (source = @users:$a destination = @users:$b:hold)`, flags: interp,
			want: "the account names @users:$a and @users:$b:hold can be the same account for some values of $a and $b, which is not supported"},
		{src: `vars { number $n }
send [USD/2 1] (source = @src destination = @users:$n)`, flags: interp,
			want: "the value of string register $r15 is not a constant"},
	}
	for _, c := range cases {
		parsed := parser.Parse(c.src)
		require.Empty(t, parsed.Errors, c.src)
		instrs, varsEnc, err := compiler.CompileToIR(parsed.Value, c.flags)
		require.NoError(t, err, c.src)
		_, err = Encode(instrs, varsEnc.Layout(), nil, nil)
		var unsupported UnsupportedError
		require.ErrorAs(t, err, &unsupported, c.src)
		require.Equal(t, c.want, unsupported.Reason)
	}
}
