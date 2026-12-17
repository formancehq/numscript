package analysis_test

import (
	"strings"
	"testing"

	"github.com/formancehq/numscript/internal/analysis"
	"github.com/formancehq/numscript/internal/parser"
	"github.com/stretchr/testify/require"
)

// complete removes the "<|>" cursor marker from src, and asks for the
// completions at its position
func complete(t *testing.T, src string) *analysis.CompletionResult {
	t.Helper()
	const marker = "<|>"
	require.Equal(t, 1, strings.Count(src, marker), "expected exactly one cursor marker")
	pos := *parser.PositionOf(src, marker)
	return analysis.CompleteAt(strings.Replace(src, marker, "", 1), pos)
}

func labels(res *analysis.CompletionResult) []string {
	var out []string
	for _, item := range res.Items {
		out = append(out, item.InsertText)
	}
	return out
}

// the labels of the items marked as having the expected type
func matching(res *analysis.CompletionResult) []string {
	var out []string
	for _, item := range res.Items {
		if item.MatchesExpectedType {
			out = append(out, item.InsertText)
		}
	}
	return out
}

// --- After a '$': variables only

func TestCompleteVariableExpectedTypeFirst(t *testing.T) {
	res := complete(t, `vars {
	monetary $mon
	account $src
	account $dest
}

send $mon (
	source = $<|>
	destination = $dest
)`)

	require.NotNil(t, res)
	require.Equal(t, "", res.Prefix)
	// the two accounts first, in declaration order, then the rest
	require.Equal(t, []string{"$src", "$dest", "$mon"}, labels(res))
	require.Equal(t, []string{"$src", "$dest"}, matching(res))
	require.Equal(t, "monetary", res.Items[2].Detail)
	require.Equal(t, "$src", res.Items[0].FilterText)
}

func TestCompleteVariableWithoutTrailingCode(t *testing.T) {
	// the usual case while typing: the rest of the statement is not written
	// yet, so the copy still has parse errors. The checker runs anyway.
	res := complete(t, `vars {
	monetary $mon
	account $src
}

send $<|>`)

	require.NotNil(t, res)
	require.Equal(t, []string{"$mon", "$src"}, labels(res))
	require.Equal(t, []string{"$mon"}, matching(res))
}

func TestCompleteVariableTypedPrefix(t *testing.T) {
	res := complete(t, `vars {
	account $alice
	account $bob
	account $alicia
}

send [COIN 100] (
	source = $ali<|>
	destination = @world
)`)

	require.NotNil(t, res)
	require.Equal(t, "ali", res.Prefix)
	require.Equal(t, []string{"$alice", "$alicia"}, labels(res))

	// the range to replace starts at the '$'
	require.Equal(t, parser.Range{
		Start: parser.Position{Line: 7, Character: 10},
		End:   parser.Position{Line: 7, Character: 14},
	}, res.Range)
}

func TestCompleteVariableInAccountInterpolation(t *testing.T) {
	res := complete(t, `vars {
	string $id
	monetary $mon
}

send $mon (
	source = @users:$<|>
	destination = @world
)`)

	require.NotNil(t, res)
	// any type is accepted inside an account literal
	require.Equal(t, []string{"$id", "$mon"}, matching(res))
}

func TestCompleteVariableInVarOrigin(t *testing.T) {
	res := complete(t, `vars {
	asset $asset
	account $acc
	monetary $bal = balance($<|>, USD)
	account $later
}`)

	require.NotNil(t, res)
	// $bal itself and $later are not in scope yet
	require.Equal(t, []string{"$acc", "$asset"}, labels(res))
	require.Equal(t, []string{"$acc"}, matching(res))
}

func TestCompleteVariableNotInDeclarationName(t *testing.T) {
	// we are naming a new variable here, not referencing one
	res := complete(t, `vars {
	account $acc
	account $<|>
}`)

	require.Nil(t, res)
}

func TestCompleteOnlyThePlaceholderAtCursorCounts(t *testing.T) {
	// the user literally wrote the placeholder somewhere else: that one must
	// not be mistaken for the cursor
	res := complete(t, `vars {
	monetary $mon
	account $acc
}

send $numscript_complete__ (
	source = $<|>
	destination = @world
)`)

	require.NotNil(t, res)
	require.Equal(t, []string{"$acc"}, matching(res))
}

func TestCompleteVariableNoVarsBlock(t *testing.T) {
	res := complete(t, `send [COIN 100] (
	source = $<|>
	destination = @world
)`)

	require.NotNil(t, res)
	require.Empty(t, res.Items)
}

// --- Without a '$': variables and functions in expressions

func TestCompleteExpressionWithTypedName(t *testing.T) {
	res := complete(t, `vars {
	monetary $amount
	account $alice
}

send $amount (
	source = a<|>
	destination = @world
)`)

	require.NotNil(t, res)
	require.Equal(t, "a", res.Prefix)
	// no builtin starts with "a"; the account comes first
	require.Equal(t, []string{"$alice", "$amount"}, labels(res))
	require.Equal(t, []string{"$alice"}, matching(res))

	// the filter text is what the user typed, without '$'...
	require.Equal(t, "alice", res.Items[0].FilterText)
	// ...and the range covers only the typed word
	require.Equal(t, parser.Range{
		Start: parser.Position{Line: 6, Character: 10},
		End:   parser.Position{Line: 6, Character: 11},
	}, res.Range)
}

func TestCompleteEmptyVarOrigin(t *testing.T) {
	// e.g. explicitly asking for completions (ctrl+space) after `=`
	res := complete(t, `vars {
	account $acc
	monetary $mon
	monetary $bal = <|>
}`)

	require.NotNil(t, res)
	require.Equal(t, []string{
		// expected: monetary
		"$mon",
		"balance",
		"meta", // returns any
		"overdraft",
		// the rest
		"$acc",
		"get_amount",
		"get_asset",
		"scoped",
	}, labels(res))
	require.Equal(t, []string{"$mon", "balance", "meta", "overdraft"}, matching(res))

	balance := res.Items[1]
	require.Equal(t, analysis.CompletionFunction, balance.Kind)
	require.Equal(t, "balance(account, asset) -> monetary", balance.Detail)
	require.Equal(t, "fetch account balance", balance.Docs)
	require.True(t, balance.WithParens)
}

func TestCompleteFunctionArgument(t *testing.T) {
	res := complete(t, `vars {
	asset $coin
	account $acc
	monetary $bal = balance(<|>)
}`)

	require.NotNil(t, res)
	// the first parameter of balance is an account (meta returns any)
	require.Equal(t, []string{"$acc", "meta", "scoped"}, matching(res))
}

func TestCompleteFunctionPrefixKeepsExistingParens(t *testing.T) {
	res := complete(t, `vars {
	monetary $bal = bal<|>(@acc, USD)
}`)

	require.NotNil(t, res)
	require.Equal(t, []string{"balance"}, labels(res))
	require.False(t, res.Items[0].WithParens)
}

func TestCompleteMidScriptFunction(t *testing.T) {
	res := complete(t, `send [COIN 100] (
	source = @world
	destination = sc<|>
)`)

	require.NotNil(t, res)
	require.Equal(t, []string{"scoped"}, labels(res))
	require.Equal(t, []string{"scoped"}, matching(res))
}

func TestCompleteHidesFunctionsNotAllowedByVersion(t *testing.T) {
	// overdraft() needs interpreter 0.0.15, get_asset() and get_amount() 0.0.16,
	// scoped() 0.0.25: none of them is available
	res := complete(t, `// @version interpreter 0.0.14
vars {
	monetary $m = <|>
}`)

	require.NotNil(t, res)
	require.Equal(t, []string{"balance", "meta"}, labels(res))
}

// --- Statements

func TestCompleteStatement(t *testing.T) {
	res := complete(t, `send [COIN 100] (
	source = @world
	destination = @bob
)

se<|>`)

	require.NotNil(t, res)
	require.Equal(t, []string{"send", "set_account_meta", "set_tx_meta"}, labels(res))
	require.Equal(t, analysis.CompletionKeyword, res.Items[0].Kind)
	require.Equal(t, "set_account_meta(account, string, any)", res.Items[1].Detail)
	require.True(t, res.Items[1].WithParens)
}

func TestCompleteEmptyProgram(t *testing.T) {
	res := complete(t, `<|>`)

	require.NotNil(t, res)
	require.Equal(t, []string{"send", "save", "set_account_meta", "set_tx_meta"}, labels(res))
}

// --- Where there is nothing to complete

func TestCompleteNothingOutsideExpressions(t *testing.T) {
	cases := map[string]string{
		"account name": `send [COIN 100] (
	source = @us<|>
	destination = @world
)`,
		"account name segment": `send [COIN 100] (
	source = @users:al<|>
	destination = @world
)`,
		"asset":   `send [US<|>`,
		"number":  `send [COIN 10<|>`,
		"string":  `set_tx_meta("ke<|>", 1)`,
		"comment": `// hello wor<|>`,
		"keyword position": `send [COIN 100] (
	sou<|>
)`,
		"variable type": `vars {
	acc<|>
}`,
		"middle of a word": `set_tx_<|>meta("k", 1)`,
	}

	for name, src := range cases {
		t.Run(name, func(t *testing.T) {
			res := complete(t, src)
			require.Nil(t, res, "got %v", res)
		})
	}
}

func TestCompleteOutOfBounds(t *testing.T) {
	require.Nil(t, analysis.CompleteAt("send", parser.Position{Line: 3, Character: 0}))
	require.Nil(t, analysis.CompleteAt("send", parser.Position{Line: 0, Character: 10}))
}
