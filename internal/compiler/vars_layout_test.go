package compiler_test

import (
	"testing"

	"github.com/formancehq/numscript/internal/compiler"
	"github.com/formancehq/numscript/internal/parser"
	"github.com/formancehq/numscript/internal/typecheck"
	"github.com/stretchr/testify/require"
)

// Layout must name the slots Encode actually fills, for every var type.
func TestVarsLayoutMatchesEncode(t *testing.T) {
	src := `vars {
  number $n
  monetary $m
  portion $p
  account $acc
  asset $a
  string $s
  number $k
}
send [USD/2 1] (source = @world destination = @x)`
	parsed := parser.Parse(src)
	require.Empty(t, parsed.Errors)
	_, enc, err := compiler.CompileToIR(parsed.Value, nil)
	require.NoError(t, err)

	require.Equal(t, []compiler.VarLayout{
		{Name: "n", Type: typecheck.TypeNumber, Ints: []uint16{0}},
		{Name: "m", Type: typecheck.TypeMonetary, Ints: []uint16{1}, Strs: []uint16{0}},
		{Name: "p", Type: typecheck.TypePortion, Ints: []uint16{2, 3}},
		{Name: "acc", Type: typecheck.TypeAccount, Strs: []uint16{1}},
		{Name: "a", Type: typecheck.TypeAsset, Strs: []uint16{2}},
		{Name: "s", Type: typecheck.TypeString, Strs: []uint16{3}},
		{Name: "k", Type: typecheck.TypeNumber, Ints: []uint16{4}},
	}, enc.Layout())

	vars, err := enc.Encode(map[string]string{
		"n": "-7", "m": "EUR/2 42", "p": "1/3", "acc": "users:1", "a": "COIN", "s": "hello", "k": "9",
	})
	require.NoError(t, err)
	ints := make([]string, len(vars.IntsPool))
	for i := range vars.IntsPool {
		ints[i] = vars.IntsPool[i].String()
	}
	require.Equal(t, []string{"-7", "42", "1", "3", "9"}, ints)
	require.Equal(t, []string{"EUR/2", "users:1", "COIN", "hello"}, vars.StringsPool)
}
