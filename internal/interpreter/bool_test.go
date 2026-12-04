package interpreter_test

import (
	"context"
	"math/big"
	"testing"

	"github.com/formancehq/numscript/internal/flags"
	"github.com/formancehq/numscript/internal/interpreter"
	"github.com/formancehq/numscript/internal/parser"
	"github.com/stretchr/testify/require"
)

func runBool(t *testing.T, src string, vars map[string]string, store interpreter.StaticStore, featureFlags map[string]struct{}) interpreter.InterpreterError {
	t.Helper()
	parsed := parser.Parse(src)
	require.Empty(t, parsed.Errors)
	_, err := interpreter.RunProgram(context.Background(), parsed.Value, vars, store, featureFlags)
	return err
}

var boolFlag = map[string]struct{}{flags.ExperimentalBool: {}}

func TestBoolRequiresFlag(t *testing.T) {
	testCases := map[string]string{
		"bool var":  `vars { bool $b }`,
		"==":        `vars { number $n } set_tx_meta("k", $n == 1)`,
		"!=":        `vars { number $n } set_tx_meta("k", $n != 1)`,
		"! operand": `vars { number $n } set_tx_meta("k", !($n == 1))`,
	}
	for name, src := range testCases {
		t.Run(name, func(t *testing.T) {
			err := runBool(t, src, map[string]string{"b": "true", "n": "1"}, interpreter.StaticStore{}, nil)
			require.IsType(t, interpreter.ExperimentalFeature{}, err)
			require.Equal(t, flags.ExperimentalBool, err.(interpreter.ExperimentalFeature).FlagName)
		})
	}
}

func TestBoolInvalidVar(t *testing.T) {
	err := runBool(t, `vars { bool $b }`, map[string]string{"b": "yes"}, interpreter.StaticStore{}, boolFlag)
	require.Equal(t, interpreter.InvalidBoolLiteral{Source: "yes"}, err)
}

func TestBoolInvalidMeta(t *testing.T) {
	err := runBool(t, `vars { bool $b = meta(@acc, "k") }`, nil, interpreter.StaticStore{
		Meta: interpreter.AccountsMetadata{{Account: "acc", Key: "k", Value: "1"}},
	}, boolFlag)
	require.Equal(t, interpreter.InvalidBoolLiteral{Source: "1"}, err)
}

func TestEqOperandsMustHaveSameType(t *testing.T) {
	err := runBool(t, `vars { number $n string $s } set_tx_meta("k", $n == $s)`,
		map[string]string{"n": "1", "s": "1"}, interpreter.StaticStore{}, boolFlag)
	require.Equal(t, interpreter.TypeError{Expected: "number", Value: interpreter.String("1")}, removeRange(err))
}

func TestLogicOperandsMustBeBool(t *testing.T) {
	err := runBool(t, `vars { bool $b number $n } set_tx_meta("k", $b && $n)`,
		map[string]string{"b": "true", "n": "1"}, interpreter.StaticStore{}, boolFlag)
	require.Equal(t, interpreter.TypeError{Expected: "bool", Value: interpreter.MonetaryInt(*big.NewInt(1))}, removeRange(err))
}
