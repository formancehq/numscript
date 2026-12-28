package typecheck_test

import (
	"testing"

	"github.com/formancehq/numscript/internal/parser"
	"github.com/formancehq/numscript/internal/typecheck"

	"github.com/stretchr/testify/require"
)

func check(t *testing.T, src string) typecheck.Result {
	t.Helper()
	parsed := parser.Parse(src)
	require.Empty(t, parsed.Errors)
	return typecheck.Check(parsed.Value)
}

func kinds(res typecheck.Result) []typecheck.ErrorKind {
	out := make([]typecheck.ErrorKind, len(res.Errors))
	for i, e := range res.Errors {
		out[i] = e.Kind
	}
	return out
}

func TestValidProgram(t *testing.T) {
	res := check(t, `
		vars { account $acc = @src }
		send [USD/2 10] (source = $acc destination = @dest)
	`)
	require.Empty(t, res.Errors)
	require.Equal(t, typecheck.TypeAccount, res.VarTypes["acc"])
}

func TestInvalidType(t *testing.T) {
	res := check(t, `vars { invalid $x }`)
	require.Equal(t, []typecheck.ErrorKind{typecheck.InvalidType{Name: "invalid"}}, kinds(res))
}

func TestDuplicateVariable(t *testing.T) {
	res := check(t, `vars { account $x account $x }`)
	require.Equal(t, []typecheck.ErrorKind{typecheck.DuplicateVariable{Name: "x"}}, kinds(res))
}

func TestUnboundVariable(t *testing.T) {
	res := check(t, `send [C 10] (source = $nope destination = @d)`)
	require.Equal(t, []typecheck.ErrorKind{typecheck.UnboundVariable{Name: "nope", Type: typecheck.TypeAccount}}, kinds(res))
}

func TestVariableCannotReferToItself(t *testing.T) {
	want := []typecheck.ErrorKind{typecheck.UnboundVariable{Name: "a", Type: typecheck.TypeAccount}}
	require.Equal(t, want, kinds(check(t, `
		vars {
			account $a = $a
		}
	`)))
	require.Equal(t, want, kinds(check(t, `
		vars {
			account $a = meta($a, "k")
		}
	`)))
}

func TestTypeMismatch(t *testing.T) {
	// a string var used where an account is expected
	res := check(t, `vars { string $s } send [C 10] (source = $s destination = @d)`)
	require.Equal(t, []typecheck.ErrorKind{
		typecheck.TypeMismatch{Expected: typecheck.TypeAccount, Got: typecheck.TypeString},
	}, kinds(res))
}

func TestUnknownFunction(t *testing.T) {
	res := check(t, `vars { number $n = nope() }`)
	require.Equal(t, []typecheck.ErrorKind{typecheck.UnknownFunction{Name: "nope"}}, kinds(res))
}

func TestFunctionInTheWrongContext(t *testing.T) {
	for _, tc := range []struct{ script, name, context string }{
		{`balance(@a, USD)`, "balance", "value"},
		{`meta(@a, "k")`, "meta", "value"},
		{`set_tx_meta("k", set_tx_meta("a", "b"))`, "set_tx_meta", "statement"},
		{`vars {
			account $a = set_tx_meta("a", "b")
		}`, "set_tx_meta", "statement"},
		{`send set_tx_meta("a", "b") (
			source = @world
			destination = @b
		)`, "set_tx_meta", "statement"},
		{`send [USD 1] (
			source = @world
			destination = set_tx_meta("a", "b")
		)`, "set_tx_meta", "statement"},
	} {
		require.Equal(t, []typecheck.ErrorKind{
			typecheck.UnknownFunction{Name: tc.name, WrongContext: tc.context},
		}, kinds(check(t, tc.script)), tc.script)
	}
}

func TestBadArity(t *testing.T) {
	res := check(t, `vars { monetary $m = balance(@a) }`)
	require.Equal(t, []typecheck.ErrorKind{typecheck.BadArity{Expected: 2, Actual: 1}}, kinds(res))
}

func TestExprTypes(t *testing.T) {
	res := check(t, `send [USD/2 10] (source = @a destination = @b)`)
	// the monetary literal is typed
	send := res // just assert no errors + monetary present via a scan
	require.Empty(t, send.Errors)
	found := false
	for _, ty := range res.ExprTypes {
		if ty == typecheck.TypeMonetary {
			found = true
		}
	}
	require.True(t, found, "expected a monetary-typed expr")
}

func TestInfixInvalidLeftStillChecksRight(t *testing.T) {
	res := check(t, `set_tx_meta("k", "text" + $missing)`)
	require.Equal(t, []typecheck.ErrorKind{
		typecheck.TypeMismatch{Expected: typecheck.TypeNumber + "|" + typecheck.TypeMonetary, Got: typecheck.TypeString},
		typecheck.UnboundVariable{Name: "missing", Type: typecheck.TypeAny},
	}, kinds(res))
}

func TestBadArityStillChecksSurplusArgs(t *testing.T) {
	res := check(t, `vars { monetary $m = balance(@a, USD/2, $missing) }`)
	require.Equal(t, []typecheck.ErrorKind{
		typecheck.BadArity{Expected: 2, Actual: 3},
		typecheck.UnboundVariable{Name: "missing", Type: typecheck.TypeAny},
	}, kinds(res))
}
