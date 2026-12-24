package compiler_test

import (
	"context"
	"maps"
	"math/big"
	"testing"

	"github.com/formancehq/numscript/internal/compiler"
	"github.com/formancehq/numscript/internal/funds"
	"github.com/formancehq/numscript/internal/ir"
	"github.com/formancehq/numscript/internal/parser"
	"github.com/formancehq/numscript/internal/specs_format"
	"github.com/formancehq/numscript/internal/vm"
	"github.com/stretchr/testify/require"
)

func TestPeepholeCorpus(t *testing.T) {
	forEachScriptSpec(t, func(t *testing.T, specs specs_format.Specs, src string) {
		for _, tc := range specs.TestCases {
			if tc.Skip {
				continue
			}
			t.Run(tc.It, func(t *testing.T) {
				vars := map[string]string{}
				maps.Copy(vars, specs.Vars)
				maps.Copy(vars, tc.Vars)
				balances := specs_format.MergeBalances(specs.Balances, tc.Balances)
				store := scriptStore(balances, specs.Meta, tc.Meta)
				checkPeepholes(t, src, specs.FeatureFlags, vars, store)
			})
		}
	})
}

func checkPeepholes(t *testing.T, src string, flags []string, values map[string]string, store e2eStore) {
	t.Helper()
	parsed := parser.Parse(src)
	require.Empty(t, parsed.Errors)
	enabled := map[string]struct{}{}
	for _, flag := range flags {
		enabled[flag] = struct{}{}
	}
	encoder, code, err := compiler.LowerForTest(parsed.Value, enabled)
	require.NoError(t, err)
	vars, err := encoder.Encode(values)
	require.NoError(t, err)

	// Run the reference first so an in-place rewrite cannot change both sides.
	want := runPeepholeCase(t, code, &vars, store)
	before := ir.Dump(code)
	optimized := ir.Optimize(code)
	require.Equal(t, before, ir.Dump(code), "optimizer modified its input")
	got := runPeepholeCase(t, optimized, &vars, store)
	require.Equal(t, want, got, "original IR\n%s\noptimized IR\n%s", before, ir.Dump(optimized))
}

// Include the typed error (and its payload) and the ordered store reads even
// on failure. Two programs can produce the same postings but fail differently
// when a store lookup returns an error.
type observation struct {
	result funds.ExecutionResult
	err    vm.ExecutionError
	reads  []any
}

func runPeepholeCase(t *testing.T, code []ir.Instr, vars *vm.Vars, store e2eStore) observation {
	t.Helper()
	require.NoError(t, ir.Typecheck(code))
	program, err := ir.Assemble(code)
	require.NoError(t, err)
	_, err = vm.VerifyWithVars(program, vars)
	require.NoError(t, err)

	trace := &tracingStore{e2eStore: store}
	result, execErr := vm.Exec(t.Context(), vm.NewVm(program), vars, trace)
	require.NotErrorAs(t, execErr, new(vm.InternalError))
	return observation{result, execErr, trace.reads}
}

type tracingStore struct {
	e2eStore
	reads []any // funds.PairKey or e2eMetaKey in call order
}

func (s *tracingStore) GetBalance(ctx context.Context, account, scope, asset, color string) (*big.Int, error) {
	s.reads = append(s.reads, funds.PairKey{Account: account, Scope: scope, Asset: asset, Color: color})
	balance, err := s.e2eStore.GetBalance(ctx, account, scope, asset, color)
	return new(big.Int).Set(balance), err
}

func (s *tracingStore) GetMetadata(ctx context.Context, account, scope, key string) (string, bool, error) {
	s.reads = append(s.reads, e2eMetaKey{account: account, scope: scope, key: key})
	return s.e2eStore.GetMetadata(ctx, account, scope, key)
}
