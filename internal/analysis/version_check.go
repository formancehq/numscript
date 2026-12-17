package analysis

import (
	"slices"

	"github.com/formancehq/numscript/internal/flags"
	"github.com/formancehq/numscript/internal/parser"
)

// -- functionalities constraint
func (res *CheckResult) checkInfixVersion(expr parser.BinaryInfix) {
	_, isLeftANumberLit := expr.Left.(*parser.NumberLiteral)
	_, isRightANumberLit := expr.Right.(*parser.NumberLiteral)
	if isLeftANumberLit && isRightANumberLit {
		return
	}

	res.requireVersion(expr.Range,
		VersionClause{
			Version: parser.NewVersionInterpreter(0, 0, 15),
		},
	)
}

func (res *CheckResult) checkOneofVersion(rng parser.Range) {
	res.requireVersion(rng,
		VersionClause{
			Version:     parser.NewVersionInterpreter(0, 0, 15),
			FeatureFlag: flags.ExperimentalOneofFeatureFlag,
		},
	)
}

func (res *CheckResult) checkAccountInterpolationVersion(expr parser.AccountInterpLiteral) {
	isInterpolation := slices.ContainsFunc(expr.Parts, func(part parser.AccountNamePart) bool {
		_, isVar := part.(*parser.Variable)
		return isVar
	})

	if !isInterpolation {
		return
	}

	res.requireVersion(expr.Range, flaggedUntilStable(parser.NewVersionInterpreter(0, 0, 15), flags.ExperimentalAccountInterpolationFlag)...)
}

func (res *CheckResult) checkMidScriptFnCallVersion(rng parser.Range) {
	res.requireVersion(rng, flaggedUntilStable(parser.NewVersionInterpreter(0, 0, 15), flags.ExperimentalMidScriptFunctionCall)...)
}

func (res *CheckResult) checkColorVersion(color parser.ValueExpr) {
	if color == nil {
		return
	}

	res.requireVersion(color.GetRange(), flaggedUntilStable(parser.NewVersionInterpreter(0, 0, 17), flags.ExperimentalAssetColors)...)
}

// -- version check utilities

func flaggedUntilStable(since parser.VersionInterpreter, flag flags.FeatureFlag) []VersionClause {
	return []VersionClause{
		{Version: since, FeatureFlag: flag},
		{Version: parser.NewVersionInterpreter(1, 0, 0)},
	}
}

type VersionClause struct {
	Version     parser.VersionInterpreter
	FeatureFlag flags.FeatureFlag
}

// Clauses are alternatives: when none is satisfied, the first one's failure is reported.
// When another clause needs no feature flag, the reported failure also names its
// version, so the diagnostic can say that the feature is stable from there.
func (res *CheckResult) requireVersion(
	rng parser.Range,
	clauses ...VersionClause,
) {
	flags := res.Program.GetFlags()
	actualVersion := res.Program.GetVersion()
	if actualVersion == nil || len(clauses) == 0 {
		return
	}

	for _, clause := range clauses {
		if clauseFailure(actualVersion, flags, clause, nil) == nil {
			return
		}
	}

	res.pushDiagnostic(rng, clauseFailure(actualVersion, flags, clauses[0], stableSince(clauses[1:])))
}

// stableSince returns the version of the first clause that needs no feature flag, if any.
func stableSince(clauses []VersionClause) *parser.VersionInterpreter {
	idx := slices.IndexFunc(clauses, func(c VersionClause) bool { return c.FeatureFlag == "" })
	if idx == -1 {
		return nil
	}
	return &clauses[idx].Version
}

func clauseFailure(
	actualVersion parser.Version,
	flags map[string]struct{},
	clause VersionClause,
	stableSince *parser.VersionInterpreter,
) DiagnosticKind {
	interpreterActualVersion, ok := actualVersion.(parser.VersionInterpreter)
	if !ok || !interpreterActualVersion.GtEq(clause.Version) {
		return VersionMismatch{GotVersion: actualVersion, RequiredVersion: clause.Version, StableSince: stableSince}
	}

	if clause.FeatureFlag == "" {
		return nil
	}

	if _, flagEnabled := flags[clause.FeatureFlag]; !flagEnabled {
		return ExperimentalFeature{Name: clause.FeatureFlag, StableSince: stableSince}
	}
	return nil
}

func (res *CheckResult) checkBoolVersion(rng parser.Range) {
	res.requireVersion(rng,
		VersionClause{
			Version:     parser.NewVersionInterpreter(0, 0, 26),
			FeatureFlag: flags.ExperimentalBool,
		},
	)
}
