package encode

import (
	"context"
	"math/big"
	"math/rand"
	"strconv"
	"testing"

	"github.com/formancehq/numscript/internal/compiler"
	"github.com/formancehq/numscript/internal/parser"
	"github.com/formancehq/numscript/internal/typecheck"
	"github.com/stretchr/testify/require"
)

var interpolation = map[string]struct{}{"experimental-account-interpolation": {}}

func candidatesOf(t *testing.T, src string, opts Options) map[string][]string {
	t.Helper()
	parsed := parser.Parse(src)
	require.Empty(t, parsed.Errors, src)
	instrs, varsEnc, err := compiler.CompileToIR(parsed.Value, interpolation)
	require.NoError(t, err, src)
	opts.Vars = varsEnc.Layout()
	p, err := EncodeWith(instrs, opts)
	require.NoError(t, err, src)
	out := map[string][]string{}
	for _, v := range p.StrVars {
		out[v.Name] = v.Candidates
	}
	return out
}

// The candidates of a var hold one value per class of values: the named
// accounts, then one fresh name per combination of patterns, as many times
// as there are vars that may hold different ones.
func TestCandidates(t *testing.T) {
	plain := `vars { account $src account $dst }
send [USD/2 1] (source = $src destination = $dst)`

	// no pattern: every unnamed account is alike
	got := candidatesOf(t, plain, Options{})
	require.Equal(t, []string{"world", "fresh0", "fresh1"}, got["src"])
	require.Equal(t, got["src"], got["dst"])

	// named accounts come from the properties and from the other scripts
	got = candidatesOf(t, plain, Options{Accounts: []string{"fees", "fresh0"}})
	require.Equal(t, []string{"fees", "fresh0", "world", "fresh1", "fresh2"}, got["src"])

	// a pattern splits the unnamed accounts into those it matches and the
	// others; two patterns that can match one account give a third class
	got = candidatesOf(t, plain, Options{Patterns: [][]string{{"users", "*"}}})
	require.Equal(t, []string{"world", "fresh0", "fresh1", "users:fresh2", "users:fresh3"}, got["src"])
	got = candidatesOf(t, plain, Options{Patterns: [][]string{{"a", "*"}, {"*", "b"}}})
	require.Equal(t, []string{"world", "a:b", "fresh0", "fresh1", "a:fresh2", "a:fresh3", "fresh4:b", "fresh5:b"}, got["src"])

	// an interpolated var: the values that spell a named account, a fresh
	// segment, a fresh multi-segment value when a pattern can tell, and a
	// value that is not a list of segments
	interp := `vars { string $id }
send [USD/2 1] (source = @users:$id destination = @wallets:$id)`
	got = candidatesOf(t, interp, Options{})
	require.Equal(t, []string{"fresh0", ""}, got["id"])
	got = candidatesOf(t, interp, Options{Accounts: []string{"users:alice", "wallets:bob:main"}, Patterns: [][]string{{"users", "*"}}})
	require.Equal(t, []string{"alice", "bob:main", "fresh0", "fresh1:fresh2", ""}, got["id"])

	// an account var can be the very account an interpolation builds
	mixed := `vars { string $id account $dst }
send [USD/2 1] (source = @users:$id destination = $dst)`
	got = candidatesOf(t, mixed, Options{})
	require.Equal(t, []string{"fresh0", ""}, got["id"])
	require.Equal(t, []string{"world", "fresh1", "users:fresh0"}, got["dst"])

	// a string var that reaches no account name has one value
	got = candidatesOf(t, `vars { string $memo }
send [USD/2 1] (source = @src destination = @dst)
set_tx_meta("memo", $memo)`, Options{})
	require.Equal(t, []string{""}, got["memo"])
}

func TestMaxAlternatives(t *testing.T) {
	parsed := parser.Parse(`vars { account $src }
send [USD/2 1] (source = $src destination = @dst)`)
	require.Empty(t, parsed.Errors)
	instrs, varsEnc, err := compiler.CompileToIR(parsed.Value, nil)
	require.NoError(t, err)
	_, err = EncodeWith(instrs, Options{Vars: varsEnc.Layout(), MaxAlternatives: 2})
	var unsupported UnsupportedError
	require.ErrorAs(t, err, &unsupported)
	require.Equal(t, "$src has 3 candidate values, more than 2 (raise --max-alternatives)", unsupported.Reason)
}

// Scripts with account and string vars must agree with the VM for every
// candidate value of the vars: @world, the named accounts, the fresh ones,
// multi-segment and invalid ids, vars equal to each other and not.
func TestStringVarsAgreeWithVM(t *testing.T) {
	cases := []struct {
		src  string
		opts Options
	}{
		{src: `vars { account $src account $dst number $n }
send [USD/2 $n] (source = $src destination = $dst)`},
		{src: `vars { account $src account $dst }
send [USD/2 100] (
  source = { max [USD/2 30] from $src  @b  $dst }
  destination = { 1/3 to $dst  remaining to @fees }
)`, opts: Options{Accounts: []string{"other"}, Patterns: [][]string{{"users", "*"}}}},
		{src: `vars { account $a account $b account $c }
send [USD/2 50] (
  source = oneof { $a $b }
  destination = { max [USD/2 20] to $c  remaining kept }
)
send [USD/2 *] (source = $c destination = $a)`},
		{src: `vars { account $who number $keep }
save [USD/2 $keep] from $who
send [USD/2 40] (source = { $who @bank } destination = @shop)
send balance($who, USD/2) (source = $who allowing overdraft up to [USD/2 15] destination = @sink)`,
			opts: Options{Accounts: []string{"shop"}}},
		{src: `vars { string $id number $n }
send [USD/2 $n] (
  source = @users:$id:main allowing overdraft up to [USD/2 10]
  destination = @wallets:$id
)`, opts: Options{Accounts: []string{"users:alice:main", "wallets:alice", "wallets:bob:x"}, Patterns: [][]string{{"wallets", "*"}, {"users", "*", "main"}}}},
		{src: `vars { string $id account $dst string $other }
send [USD/2 25] (source = @users:$id destination = $dst)
send [USD/2 5] (source = $dst allowing unbounded overdraft destination = @users:$other)`,
			opts: Options{Accounts: []string{"users:alice"}, Patterns: [][]string{{"users", "*"}}}},
	}
	rng := rand.New(rand.NewSource(11))
	for i, c := range cases {
		parsed := parser.Parse(c.src)
		require.Empty(t, parsed.Errors, "script %d", i)
		instrs, varsEnc, err := compiler.CompileToIR(parsed.Value, map[string]struct{}{
			"experimental-account-interpolation": {}, "experimental-oneof": {}, "experimental-mid-script-function-call": {},
		})
		require.NoError(t, err, "script %d", i)
		c.opts.Vars = varsEnc.Layout()
		p, err := EncodeWith(instrs, c.opts)
		require.NoError(t, err, "script %d", i)
		require.NotEmpty(t, p.StrVars)

		failures := map[FailKind]int{}
		successes := 0
		for trial := 0; trial < 400; trial++ {
			before := map[Key]*big.Int{}
			for _, k := range p.Keys {
				before[k] = big.NewInt(int64(rng.Intn(301) - 60))
			}
			raw := map[string]string{}
			for _, l := range varsEnc.Layout() {
				if l.Type == typecheck.TypeNumber {
					raw[l.Name] = strconv.Itoa(rng.Intn(201) - 40)
					continue
				}
				sv, ok := p.StrVar(l.Name)
				require.True(t, ok)
				raw[l.Name] = sv.Candidates[rng.Intn(len(sv.Candidates))]
			}
			vals, payload, ok := varInputs(t, varsEnc, raw)
			require.True(t, ok, "script %d: the VM rejects the candidates %v", i, raw)
			model := p.OutcomeFromBalances(before, vals)
			replay, err := Replay(context.Background(), instrs, payload, before, p.Keys, p.MoveKeys)
			require.NoError(t, err, "script %d, vars %v", i, raw)
			require.Empty(t, Compare(model, replay), "script %d, balances %v, vars %v:\n%s", i, before, raw, c.src)
			if model.Success {
				successes++
			} else {
				failures[model.FailKind]++
			}
		}
		require.NotZero(t, successes, "script %d never succeeds: the draws are too narrow", i)
		t.Logf("script %d: %d successes, failures %v", i, successes, failures)
	}
}
