// Package wasmbinding is the host-testable core of the Numscript WebAssembly
// binding. It is deliberately free of syscall/js so its JSON/shape logic can be
// unit-tested with the normal Go toolchain; the js/wasm shim in ../../cmd/wasm
// is a thin wrapper that calls these functions and marshals the result across
// the JS boundary.
//
// Every exported function takes and returns plain bytes/strings and never
// panics: a panic in any of them is recovered and turned into an error
// envelope, so a malformed input can never take down the long-lived Go runtime
// that backs an editor.
package wasmbinding

import (
	"context"
	"encoding/json"
	"fmt"
	"math/big"
	"strings"
	"unicode/utf16"

	"github.com/formancehq/numscript"
	"github.com/formancehq/numscript/internal/analysis"
	"github.com/formancehq/numscript/internal/parser"
)

// ---- Static analysis (check) --------------------------------------------------

type position struct {
	Line      int `json:"line"`
	Character int `json:"character"`
}

type rng struct {
	Start position `json:"start"`
	End   position `json:"end"`
}

type diagnostic struct {
	Range    rng    `json:"range"`
	Severity byte   `json:"severity"` // LSP-aligned: 1=Error 2=Warning 3=Info 4=Hint
	Message  string `json:"message"`
	Id       int32  `json:"id"`
}

type checkEnvelope struct {
	Diagnostics []diagnostic `json:"diagnostics"`
}

// Check runs the full static-analysis pass (parse + type checking) over the
// given source and returns a JSON envelope of diagnostics. Ranges are 0-based
// {line, character}, with characters counted in UTF-16 code units (see
// toEditorRange); the TS binding converts them to 1-based Monaco markers. Severities are the LSP-aligned values returned by
// the analysis package verbatim.
func Check(source string) (out []byte) {
	defer func() {
		if r := recover(); r != nil {
			// Surface the internal failure as a single error diagnostic rather
			// than silently swallowing it, so the editor still shows something.
			out = mustMarshal(checkEnvelope{Diagnostics: []diagnostic{{
				Severity: byte(analysis.ErrorSeverity),
				Message:  fmt.Sprintf("internal error: %v", r),
			}}})
		}
	}()

	result := analysis.CheckSource(source)
	lines := strings.Split(source, "\n")

	diagnostics := make([]diagnostic, 0, len(result.Diagnostics))
	for _, d := range result.Diagnostics {
		diagnostics = append(diagnostics, diagnostic{
			Range:    toEditorRange(lines, d.Range),
			Severity: d.Kind.Severity(),
			Message:  d.Kind.Message(),
			Id:       d.Id,
		})
	}

	return mustMarshal(checkEnvelope{Diagnostics: diagnostics})
}

// ---- Execution (run) ----------------------------------------------------------

// runInput mirrors the playground's existing request payload so the UI call
// site barely changes. balances/metadata use the nested-object shape the
// playground already produces (not the CLI's array shape).
type runInput struct {
	Script       string                            `json:"script"`
	Variables    map[string]string                 `json:"variables"`
	Balances     map[string]map[string]json.Number `json:"balances"`
	Metadata     map[string]map[string]string      `json:"metadata"`
	FeatureFlags []string                          `json:"featureFlags"`
}

// runValue is the success payload. Fields carry numscript's own JSON tags, and
// the slices/maps are guaranteed non-nil so the JSON never contains `null`
// where the UI expects an array/object.
type runValue struct {
	Postings     []numscript.Posting           `json:"postings"`
	TxMeta       map[string]string             `json:"txMeta"`
	AccountsMeta numscript.SetAccountsMetadata `json:"accountsMeta"`
}

type runEnvelope struct {
	Ok    bool      `json:"ok"`
	Value *runValue `json:"value,omitempty"`
	Error string    `json:"error,omitempty"`
	// Range is where the error points in the script, in the same 0-based form
	// as a check diagnostic, so a host can mark it without reading it back out
	// of the annotated source in Error. Absent when the error points nowhere
	// (e.g. a variable missing from the input).
	Range *rng `json:"range,omitempty"`
}

// Run parses and executes the given script against an in-memory store built
// entirely from the input (no network). It returns a JSON envelope:
//
//	{ "ok": true,  "value": { "postings", "txMeta", "accountsMeta" } }
//	{ "ok": false, "error": "<message>\n<annotated source>", "range"?: {...} }
func Run(inputJSON []byte) (out []byte) {
	defer func() {
		if r := recover(); r != nil {
			out = mustMarshal(runEnvelope{Ok: false, Error: fmt.Sprintf("internal error: %v", r)})
		}
	}()

	var input runInput
	if err := json.Unmarshal(inputJSON, &input); err != nil {
		return mustMarshal(runEnvelope{Ok: false, Error: fmt.Sprintf("invalid input: %v", err)})
	}

	balances, err := toBalances(input.Balances)
	if err != nil {
		return mustMarshal(runEnvelope{Ok: false, Error: err.Error()})
	}

	store := numscript.StaticStore{
		Balances: balances,
		Meta:     toAccountsMetadata(input.Metadata),
	}

	flags := make(map[string]struct{}, len(input.FeatureFlags))
	for _, flag := range input.FeatureFlags {
		flags[flag] = struct{}{}
	}

	vars := numscript.VariablesMap(input.Variables)
	if vars == nil {
		vars = numscript.VariablesMap{}
	}

	parsed := numscript.Parse(input.Script)
	result, iErr := parsed.RunWithFeatureFlags(context.Background(), vars, store, flags)
	if iErr != nil {
		// Reuse the CLI's annotated-source formatting: the error message
		// followed by the offending source span. Useful for runtime errors
		// (missing funds, etc.) that the static pass can't catch.
		r := iErr.GetRange()
		msg := iErr.Error() + "\n" + r.ShowOnSource(input.Script)
		return mustMarshal(runEnvelope{Ok: false, Error: msg, Range: errorRange(input.Script, r)})
	}

	value := &runValue{
		Postings:     result.Postings,
		TxMeta:       result.Metadata,
		AccountsMeta: result.AccountsMetadata,
	}
	if value.Postings == nil {
		value.Postings = []numscript.Posting{}
	}
	if value.TxMeta == nil {
		value.TxMeta = map[string]string{}
	}
	if value.AccountsMeta == nil {
		value.AccountsMeta = numscript.SetAccountsMetadata{}
	}

	return mustMarshal(runEnvelope{Ok: true, Value: value})
}

// errorRange converts a runtime error's range for the envelope. Errors that
// point at no token carry the zero Range, which would otherwise read as "the
// start of the script": those get no range at all.
func errorRange(script string, r parser.Range) *rng {
	if r == (parser.Range{}) {
		return nil
	}

	editorRange := toEditorRange(strings.Split(script, "\n"), r)

	return &editorRange
}

// toEditorRange converts a parser range, whose characters are Unicode code
// points, to the UTF-16 code units that editors count in (JavaScript strings,
// Monaco, and LSP's default position encoding). The two differ only past a
// character outside the Basic Multilingual Plane, such as an emoji, which is
// one code point but two UTF-16 units: without this, every such character
// earlier on the line moves the range one column to the left.
func toEditorRange(lines []string, r parser.Range) rng {
	return rng{
		Start: toEditorPosition(lines, r.Start),
		End:   toEditorPosition(lines, r.End),
	}
}

func toEditorPosition(lines []string, p parser.Position) position {
	if p.Line < 0 || p.Line >= len(lines) {
		return position{Line: p.Line, Character: p.Character}
	}

	units := 0
	runes := 0
	for _, r := range lines[p.Line] {
		if runes == p.Character {
			break
		}
		units += utf16.RuneLen(r)
		runes++
	}

	// A position past the end of the line (e.g. an error at end of input)
	// keeps its overshoot as is.
	return position{Line: p.Line, Character: units + p.Character - runes}
}

// toBalances flattens the nested {account: {asset: amount}} object into the
// interpreter's row shape, preserving integer precision via big.Int (the
// amounts arrive as json.Number, never float64).
func toBalances(nested map[string]map[string]json.Number) (numscript.Balances, error) {
	balances := numscript.Balances{}
	for account, assets := range nested {
		for asset, amount := range assets {
			n, ok := parseIntAmount(amount.String())
			if !ok {
				return nil, fmt.Errorf("invalid balance amount for %s %s: %q", account, asset, amount.String())
			}
			balances = append(balances, numscript.BalanceRow{
				Account: account,
				Asset:   asset,
				Amount:  n,
			})
		}
	}
	return balances, nil
}

// parseIntAmount parses an integer balance amount. A JS number can reach us in
// scientific notation (e.g. "1e+21"), so the string is parsed as an exact
// rational and accepted only when it has no fractional part.
func parseIntAmount(s string) (*big.Int, bool) {
	if n, ok := new(big.Int).SetString(s, 10); ok {
		return n, true
	}

	r, ok := new(big.Rat).SetString(s)
	if !ok || !r.IsInt() {
		return nil, false
	}
	return new(big.Int).Set(r.Num()), true
}

// toAccountsMetadata flattens the nested {account: {key: value}} object into the
// interpreter's row shape.
func toAccountsMetadata(nested map[string]map[string]string) numscript.AccountsMetadata {
	meta := numscript.AccountsMetadata{}
	for account, kv := range nested {
		for key, value := range kv {
			meta = append(meta, numscript.AccountMetadataRow{
				Account: account,
				Key:     key,
				Value:   value,
			})
		}
	}
	return meta
}

// ---- Needed variables ---------------------------------------------------------

type neededVarsEnvelope struct {
	Ok        bool              `json:"ok"`
	Variables map[string]string `json:"variables,omitzero"`
	Error     string            `json:"error,omitempty"`
}

// NeededVariables returns the variables a script declares but does not define
// inline (name -> type), so a host can pre-populate an inputs editor.
func NeededVariables(source string) (out []byte) {
	defer func() {
		if r := recover(); r != nil {
			out = mustMarshal(neededVarsEnvelope{Ok: false, Error: fmt.Sprintf("internal error: %v", r)})
		}
	}()

	vars := numscript.Parse(source).GetNeededVariables()
	if vars == nil {
		vars = map[string]string{}
	}
	return mustMarshal(neededVarsEnvelope{Ok: true, Variables: vars})
}

// ---- Version ------------------------------------------------------------------

// Version reports the binding's own ABI version. It is independent of the
// numscript library version and lets a host detect an incompatible wasm asset.
const Version = "1"

// ---- helpers ------------------------------------------------------------------

// mustMarshal marshals values whose shape is fully controlled here, so an error
// is a programmer mistake, not a runtime condition. If it somehow fails we still
// return a valid JSON error envelope rather than panicking.
func mustMarshal(v any) []byte {
	b, err := json.Marshal(v)
	if err != nil {
		return fmt.Appendf(nil, `{"ok":false,"error":%q}`, "failed to encode result: "+err.Error())
	}
	return b
}
