package ir

import (
	"testing"

	"github.com/stretchr/testify/require"
)

func TestOptimizeNoPasses(t *testing.T) {
	in := []Instr{LoadStr{Dest: 0, Value: "USD"}}
	require.Equal(t, in, optimize(in, nil))
}

func TestOptimizeRepeatsInOrderUntilStable(t *testing.T) {
	// The second pass exposes a rewrite for the first on the next sweep.
	in := []Instr{LabelMarker{Label: "first"}, LabelMarker{Label: "second"}}
	var calls []Label
	remove := func(label Label) Peephole {
		return func(code []Instr) []Instr {
			calls = append(calls, label)
			if len(code) > 0 && code[0] == (LabelMarker{Label: label}) {
				return code[1:]
			}
			return nil
		}
	}
	out := optimize(in, []Peephole{remove("second"), remove("first")})
	require.Equal(t, []Instr{}, out)
	require.Equal(t, []Label{"second", "first", "second", "first", "second", "first"}, calls)
}

func TestOptimizeBoundsSweeps(t *testing.T) {
	calls := 0
	alwaysChanges := func(code []Instr) []Instr {
		calls++
		return []Instr{LabelMarker{Label: "unused"}}
	}
	require.Len(t, optimize(nil, []Peephole{alwaysChanges}), 1)
	require.Equal(t, maxOptimizeSweeps, calls)
}
