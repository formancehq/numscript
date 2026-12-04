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
	return analysis.CompleteVariableAt(strings.Replace(src, marker, "", 1), pos)
}

func names(res *analysis.CompletionResult) []string {
	var out []string
	for _, item := range res.Items {
		out = append(out, item.Name)
	}
	return out
}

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
	require.Equal(t, []string{"src", "dest", "mon"}, names(res))
	require.True(t, res.Items[0].MatchesExpectedType)
	require.True(t, res.Items[1].MatchesExpectedType)
	require.False(t, res.Items[2].MatchesExpectedType)
	require.Equal(t, "monetary", res.Items[2].Type)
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
	require.Equal(t, []string{"mon", "src"}, names(res))
	require.True(t, res.Items[0].MatchesExpectedType)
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
	require.Equal(t, []string{"alice", "alicia"}, names(res))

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
	require.Equal(t, []string{"id", "mon"}, names(res))
	require.True(t, res.Items[0].MatchesExpectedType)
	require.True(t, res.Items[1].MatchesExpectedType)
}

func TestCompleteVariableInVarOrigin(t *testing.T) {
	res := complete(t, `vars {
	account $acc
	asset $asset
	monetary $bal = balance($<|>, USD)
	account $later
}`)

	require.NotNil(t, res)
	// $later is declared after the cursor: not in scope
	require.Equal(t, []string{"acc", "asset", "bal"}, names(res))
	require.Equal(t, "acc", res.Items[0].Name)
	require.True(t, res.Items[0].MatchesExpectedType)
}

func TestCompleteVariableNotInDeclarationName(t *testing.T) {
	// we are naming a new variable here, not referencing one
	res := complete(t, `vars {
	account $acc
	account $<|>
}`)

	require.Nil(t, res)
}

func TestCompleteVariableNotAfterDollar(t *testing.T) {
	res := complete(t, `vars {
	account $acc
}

send [COIN 100] (
	source = <|>
	destination = @world
)`)

	require.Nil(t, res)
}

func TestCompleteVariableOnlyThePlaceholderAtCursorCounts(t *testing.T) {
	// the user literally wrote the placeholder somewhere else: that one must
	// not be mistaken for the cursor
	res := complete(t, `vars {
	monetary $mon
	account $acc
}

send $__numscript_complete__ (
	source = $<|>
	destination = @world
)`)

	require.NotNil(t, res)
	require.Equal(t, "acc", res.Items[0].Name)
	require.True(t, res.Items[0].MatchesExpectedType)
}

func TestCompleteVariableNoVarsBlock(t *testing.T) {
	res := complete(t, `send [COIN 100] (
	source = $<|>
	destination = @world
)`)

	require.NotNil(t, res)
	require.Empty(t, res.Items)
}

func TestCompleteVariableOutOfBounds(t *testing.T) {
	require.Nil(t, analysis.CompleteVariableAt("send", parser.Position{Line: 3, Character: 0}))
	require.Nil(t, analysis.CompleteVariableAt("send", parser.Position{Line: 0, Character: 10}))
}
