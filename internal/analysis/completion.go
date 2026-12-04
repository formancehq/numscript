package analysis

import (
	"slices"
	"strings"

	"github.com/formancehq/numscript/internal/parser"
)

// Variable completion, using the "fake identifier" technique (the one
// IntelliJ and rust-analyzer use).
//
// While the user is typing, the document under the cursor is usually not
// valid numscript: `source = $` does not even lex, so there is no AST node
// to attach a completion to. Instead of making the parser and the checker
// understand half-typed code, we:
//
//  1. make a copy of the source, with a placeholder inserted at the cursor,
//     so `source = $` becomes `source = $__numscript_complete__`;
//  2. check the copy: the placeholder is now an ordinary variable, which
//     is not declared, so the checker reports an UnboundVariable diagnostic
//     for it. That diagnostic already carries the type the checker expected
//     in that position (`account` here);
//  3. read the declared variables out of the copy's result, put the ones of
//     the expected type first, and throw the copy away.
//
// The placeholder is never seen by the user: neither the copy nor its
// diagnostics are stored or published.

// CompletionPlaceholder is the text inserted at the cursor. It has to lex as
// the tail of a variable name (`$` [a-z_]+ [a-z0-9_]*), so that both `$` and
// a partially typed `$na` turn into a single VARIABLE_NAME token.
const CompletionPlaceholder = "__numscript_complete__"

type VariableCompletion struct {
	// Name of the variable, without the leading '$'
	Name string

	// The type the variable was declared with
	Type string

	// Whether Type is the type the checker expected at the cursor.
	// Mismatching variables are still returned (after the matching ones),
	// because the expected type is only a hint: for instance in `$x + $|`
	// the checker hints `number` even though `monetary` is allowed too.
	MatchesExpectedType bool
}

type CompletionResult struct {
	// The range of the partially typed variable, from the '$' to the cursor.
	// A completion should replace this range.
	Range parser.Range

	// The text already typed after the '$'. Only variables starting with it
	// are returned.
	Prefix string

	Items []VariableCompletion
}

// CompleteVariableAt returns the variables that can be written at position,
// or nil if the cursor is not at the end of a (possibly empty) `$name`.
func CompleteVariableAt(source string, position parser.Position) *CompletionResult {
	modified, ok := insertAt(source, position, CompletionPlaceholder)
	if !ok {
		return nil
	}

	checkResult := CheckSource(modified)

	// Find the diagnostic of *our* placeholder. Matching on the name alone is
	// not enough: the user could have written `$__numscript_complete__`
	// somewhere else in the file. Ours is the one that ends exactly where we
	// inserted it.
	placeholderEnd := parser.Position{
		Line:      position.Line,
		Character: position.Character + len(CompletionPlaceholder),
	}
	var unbound *UnboundVariable
	var unboundRange parser.Range
	for _, d := range checkResult.Diagnostics {
		kind, isUnbound := d.Kind.(UnboundVariable)
		if !isUnbound || d.Range.End != placeholderEnd || !strings.HasSuffix(kind.Name, CompletionPlaceholder) {
			continue
		}
		unbound = &kind
		unboundRange = d.Range
		break
	}

	// The cursor is not right after a `$...`: not a place where a variable
	// is being typed (or not one the checker looks at, like the name in a
	// `vars` declaration).
	if unbound == nil {
		return nil
	}

	// `$na__numscript_complete__` -> the user already typed "na"
	prefix := strings.TrimSuffix(unbound.Name, CompletionPlaceholder)

	result := &CompletionResult{
		Range: parser.Range{
			Start: unboundRange.Start,
			End:   position,
		},
		Prefix: prefix,
	}

	if checkResult.Program.Vars == nil {
		return result
	}

	var matching, others []VariableCompletion
	for _, decl := range checkResult.Program.Vars.Declarations {
		if decl.Name == nil || decl.Type == nil {
			continue
		}

		// Only the variables declared before the cursor: in a var origin like
		// `monetary $m = balance($|, USD)`, the variables declared after $m
		// are not in scope yet.
		if !position.GtEq(decl.Name.Range.End) {
			continue
		}

		if !strings.HasPrefix(decl.Name.Name, prefix) {
			continue
		}

		item := VariableCompletion{
			Name: decl.Name.Name,
			Type: decl.Type.Name,
		}

		expected := unbound.Type
		if expected == "" || expected == TypeAny || item.Type == expected {
			item.MatchesExpectedType = true
			matching = append(matching, item)
		} else {
			others = append(others, item)
		}
	}

	result.Items = slices.Concat(matching, others)
	return result
}

// insertAt inserts text at the given position. Characters are counted in
// runes, as the parser does (ANTLR columns are code points).
func insertAt(source string, position parser.Position, text string) (string, bool) {
	lines := strings.SplitAfter(source, "\n")
	if position.Line < 0 || position.Line >= len(lines) {
		return "", false
	}

	line := []rune(lines[position.Line])
	lineLength := len([]rune(strings.TrimSuffix(lines[position.Line], "\n")))
	if position.Character < 0 || position.Character > lineLength {
		return "", false
	}

	lines[position.Line] = string(line[:position.Character]) + text + string(line[position.Character:])
	return strings.Join(lines, ""), true
}
