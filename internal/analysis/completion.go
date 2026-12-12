package analysis

import (
	"fmt"
	"slices"
	"strings"
	"unicode"

	"github.com/formancehq/numscript/internal/parser"
)

// Completion, using the "fake identifier" technique (the one IntelliJ and
// rust-analyzer use).
//
// While the user is typing, the document under the cursor is usually not
// valid numscript: `source = $` does not even lex, and `source = bal` does
// not parse (a bare identifier is not an expression), so there is no AST
// node to attach a completion to. Instead of making the parser and the
// checker understand half-typed code, we:
//
//  1. make a copy of the source, with a placeholder inserted at the cursor,
//     so that what is being typed becomes a well-formed node:
//
//     source = $      ->  source = $numscript_complete__      (a variable)
//     source = bal    ->  source = balnumscript_complete__()  (a function call)
//
//  2. check the copy. The checker visits the placeholder node like any other
//     expression, and records the type it expected there (`account` here,
//     see CheckResult.expectedTypes). Being undeclared/unknown, the node also
//     produces an error, but nobody sees it;
//
//  3. find the placeholder node in the copy, and suggest what fits in its
//     position: variables and functions for an expression, statement
//     functions and keywords for a statement, ranked by the expected type.
//     Then throw the copy away.
//
// If the placeholder does not end up as such a node (it is inside a string,
// a comment, an account name, a keyword position...), there is nothing to
// complete there and we return nil. That is what keeps completion from
// triggering in places where it makes no sense, without having to list them.

// CompletionPlaceholder is the text inserted at the cursor. It lexes both as
// an IDENTIFIER ([a-z]+ [a-z_]*) and as the tail of a VARIABLE_NAME
// (`$` [a-z_]+ [a-z0-9_]*), so that `$`, `$na`, “ and `bal` followed by it
// are each a single token.
const CompletionPlaceholder = "numscript_complete__"

type CompletionItemKind int

const (
	CompletionVariable CompletionItemKind = iota
	CompletionFunction
	CompletionKeyword
)

type CompletionItem struct {
	Kind CompletionItemKind

	// The text to write in place of CompletionResult.Range, e.g. "$acc",
	// "balance" or "send". Functions do not include their parens: see
	// WithParens.
	InsertText string

	// The text a client should match against what the user typed: same
	// shape as the typed text ("$acc" after a '$', "acc" otherwise).
	FilterText string

	// A short description: the variable's type, the function's signature
	Detail string

	Docs string

	// Whether this item has the type the checker expected at the cursor.
	// Mismatching items are still returned (after the matching ones),
	// because the expected type is only a hint: for instance in `-$|`
	// the checker hints `number` even though `monetary` is allowed too.
	MatchesExpectedType bool

	// For functions: whether "(...)" should be written after the name,
	// i.e. there are no parens after the cursor already.
	WithParens bool
}

type CompletionResult struct {
	// The range of what is being typed (`$na`, or `bal`), up to the cursor.
	// A completion should replace this range.
	Range parser.Range

	// The name typed so far, without the '$'. Only items starting with it
	// are returned.
	Prefix string

	Items []CompletionItem
}

// CompleteAt returns what can be written at position, or nil if the cursor is
// not where an expression or a statement is being typed.
func CompleteAt(source string, position parser.Position) *CompletionResult {
	lines := strings.SplitAfter(source, "\n")
	if position.Line < 0 || position.Line >= len(lines) {
		return nil
	}
	line := []rune(strings.TrimSuffix(lines[position.Line], "\n"))
	if position.Character < 0 || position.Character > len(line) {
		return nil
	}

	// Look back from the cursor for the word being typed
	wordStart := position.Character
	for wordStart > 0 && isNameChar(line[wordStart-1]) {
		wordStart--
	}
	prefix := string(line[wordStart:position.Character])

	var charBefore rune
	if wordStart > 0 {
		charBefore = line[wordStart-1]
	}

	isVariable := charBefore == '$'

	if !isVariable {
		// Cheap early exits for the obvious non-expressions. Anything else
		// that is not an expression is caught later, because the placeholder
		// does not end up as a node.
		switch {
		case prefix != "" && !unicode.IsLower(rune(prefix[0])):
			// `_x` or `12`: not the start of a function name
			return nil
		case charBefore == '@' || charBefore == ':':
			// account names (`@users:alice`)
			return nil
		case unicode.IsLetter(charBefore) || unicode.IsDigit(charBefore):
			// the middle of another token, like the asset `USD`
			return nil
		}
	}

	// Build the copy, and the position where the placeholder ends in it
	placeholder := CompletionPlaceholder
	charAfter := ' '
	if position.Character < len(line) {
		charAfter = line[position.Character]
	}
	if isNameChar(charAfter) {
		// the cursor is in the middle of a word, like `set_tx_|meta`
		return nil
	}
	withParens := !isVariable && charAfter != '('
	if withParens {
		placeholder += "()"
	}
	eol := ""
	if strings.HasSuffix(lines[position.Line], "\n") {
		eol = "\n"
	}
	lines[position.Line] = string(line[:position.Character]) + placeholder + string(line[position.Character:]) + eol
	modified := strings.Join(lines, "")

	placeholderEnd := parser.Position{
		Line:      position.Line,
		Character: position.Character + len(CompletionPlaceholder),
	}

	checkResult := CheckSource(modified)

	result := &CompletionResult{
		Range: parser.Range{
			Start: parser.Position{Line: position.Line, Character: wordStart},
			End:   position,
		},
		Prefix: prefix,
	}

	// The parser recovers from errors, sometimes by building a node out of
	// a token it did not expect: in `send [COIN 100] ( sou| )` it reports
	// "expecting 'source'" on the placeholder token, and then turns it into a
	// function call statement. A parse error that starts on the placeholder
	// means it is not where the grammar allows an expression or a statement.
	// (While typing, there are usually parse errors *after* it, e.g. the rest
	// of the statement is missing: those are fine.)
	placeholderStart := result.Range.Start
	if isVariable {
		placeholderStart.Character--
	}
	for _, d := range checkResult.Diagnostics {
		if _, isParsing := d.Kind.(Parsing); isParsing &&
			d.Range.Start.GtEq(placeholderStart) && !d.Range.Start.GtEq(placeholderEnd) {
			return nil
		}
	}

	// Find the placeholder node. It must end exactly where we inserted the
	// placeholder: matching on the name alone is not enough, as the user could
	// have written `$numscript_complete__` somewhere else in the file.
	if isVariable {
		// include the '$' in the range to replace
		result.Range.Start.Character--

		expected, found := checkResult.findExpectedType(func(expr parser.ValueExpr) bool {
			v, ok := expr.(*parser.Variable)
			return ok && v.End == placeholderEnd && strings.HasSuffix(v.Name, CompletionPlaceholder)
		})
		if !found {
			// e.g. naming a new variable in `vars { account $| }`: the checker
			// never looks that name up, so it has no expected type
			return nil
		}
		result.Items = checkResult.completeExpression(position, prefix, expected, true)
		return result
	}

	callerRange := parser.Range{
		Start: result.Range.Start,
		End:   placeholderEnd,
	}
	isPlaceholderCall := func(fnCall *parser.FnCall) bool {
		return fnCall.Caller != nil && fnCall.Caller.Range == callerRange
	}

	// A function call statement, like `set_tx_meta(...)`
	for _, statement := range checkResult.Program.Statements {
		if fnCall, ok := statement.(*parser.FnCall); ok && isPlaceholderCall(fnCall) {
			result.Items = completeStatement(prefix, withParens)
			return result
		}
	}

	// A function call in an expression
	expected, found := checkResult.findExpectedType(func(expr parser.ValueExpr) bool {
		fnCall, ok := expr.(*parser.FnCall)
		return ok && isPlaceholderCall(fnCall)
	})
	if !found {
		return nil
	}
	items := checkResult.completeExpression(position, prefix, expected, false)
	for index := range items {
		if items[index].Kind == CompletionFunction {
			items[index].WithParens = withParens
		}
	}
	result.Items = items
	return result
}

func isNameChar(r rune) bool {
	return r == '_' || ('a' <= r && r <= 'z') || ('0' <= r && r <= '9')
}

// findExpectedType looks for an expression the checker visited, and returns
// the type it expected for it
func (res CheckResult) findExpectedType(predicate func(parser.ValueExpr) bool) (string, bool) {
	for expr, expected := range res.expectedTypes {
		if predicate(expr) {
			return expected, true
		}
	}
	return "", false
}

// completeExpression lists the variables and the functions that can be
// written at position, the ones of the expected type first
func (res CheckResult) completeExpression(position parser.Position, prefix string, expected string, afterDollar bool) []CompletionItem {
	matches := func(t string) bool {
		return expected == "" || expected == TypeAny || t == TypeAny || t == expected
	}

	var matching, others []CompletionItem
	push := func(item CompletionItem) {
		if item.MatchesExpectedType {
			matching = append(matching, item)
		} else {
			others = append(others, item)
		}
	}

	if res.Program.Vars != nil {
		for _, decl := range res.Program.Vars.Declarations {
			if decl.Name == nil || decl.Type == nil || !strings.HasPrefix(decl.Name.Name, prefix) {
				continue
			}

			// Only the variables declared before the cursor: in a var origin
			// like `monetary $m = balance($|, USD)`, $m itself and the
			// variables after it are not usable.
			if !position.GtEq(decl.End) {
				continue
			}

			filterText := decl.Name.Name
			if afterDollar {
				filterText = "$" + filterText
			}
			push(CompletionItem{
				Kind:                CompletionVariable,
				InsertText:          "$" + decl.Name.Name,
				FilterText:          filterText,
				Detail:              decl.Type.Name,
				MatchesExpectedType: matches(decl.Type.Name),
			})
		}
	}

	// After a '$' only variables make sense
	if !afterDollar {
		for _, name := range sortedBuiltinNames() {
			resolution, ok := Builtins[name].(VarOriginFnCallResolution)
			if !ok || !strings.HasPrefix(name, prefix) || !res.versionAllows(resolution.VersionConstraints) {
				continue
			}
			push(CompletionItem{
				Kind:                CompletionFunction,
				InsertText:          name,
				FilterText:          name,
				Detail:              fmt.Sprintf("%s(%s) -> %s", name, strings.Join(resolution.Params, ", "), resolution.Return),
				Docs:                resolution.Docs,
				MatchesExpectedType: matches(resolution.Return),
			})
		}
	}

	return slices.Concat(matching, others)
}

// statementKeywords are the statements that are not function calls
var statementKeywords = []string{"send", "save"}

// completeStatement lists the statement functions and keywords
func completeStatement(prefix string, withParens bool) []CompletionItem {
	var items []CompletionItem
	for _, keyword := range statementKeywords {
		if strings.HasPrefix(keyword, prefix) {
			items = append(items, CompletionItem{
				Kind:                CompletionKeyword,
				InsertText:          keyword,
				FilterText:          keyword,
				MatchesExpectedType: true,
			})
		}
	}

	for _, name := range sortedBuiltinNames() {
		resolution, ok := Builtins[name].(StatementFnCallResolution)
		if !ok || !strings.HasPrefix(name, prefix) {
			continue
		}
		items = append(items, CompletionItem{
			Kind:                CompletionFunction,
			InsertText:          name,
			FilterText:          name,
			Detail:              fmt.Sprintf("%s(%s)", name, strings.Join(resolution.Params, ", ")),
			Docs:                resolution.Docs,
			MatchesExpectedType: true,
			WithParens:          withParens,
		})
	}
	return items
}

// Builtins is a map: sort it, so that suggestions come in a stable order
func sortedBuiltinNames() []string {
	names := make([]string, 0, len(Builtins))
	for name := range Builtins {
		names = append(names, name)
	}
	slices.Sort(names)
	return names
}

// versionAllows tells whether a function with these constraints can be used
// in this program, without a version or feature flag diagnostic. It reuses
// the checker's own logic: run it on a scratch result and see if it complains.
func (res CheckResult) versionAllows(clauses []VersionClause) bool {
	probe := newCheckResult(res.Program)
	probe.requireVersion(parser.Range{}, clauses...)
	return len(probe.Diagnostics) == 0
}
