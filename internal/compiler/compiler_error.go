package compiler

import (
	"errors"
	"fmt"

	"github.com/formancehq/numscript/internal/flags"
	"github.com/formancehq/numscript/internal/ir"
	"github.com/formancehq/numscript/internal/parser"
	"github.com/formancehq/numscript/internal/typecheck"
)

type (
	CompilerError interface {
		error
		parser.Ranged
		compileError()
	}

	TypeError struct {
		parser.Range
		Kind typecheck.ErrorKind
	}

	InvalidUncappedSource struct {
		parser.Range
	}

	DuplicateRemaining struct {
		parser.Range
	}

	// InvalidMetaPosition is reported when meta() appears anywhere other than as
	// a top-level variable origin (the only place it's supported).
	InvalidMetaPosition struct {
		parser.Range
	}

	// CannotCastToString is reported for an interpolation part whose type has no
	// string form (monetary, asset, portion).
	CannotCastToString struct {
		parser.Range
		Type typecheck.Type
	}

	// CannotStoreScopedAccountInMeta is reported when a scoped account (the
	// result of scoped()) is used as the *value* stored by set_tx_meta or
	// set_account_meta. Mirrors the interpreter's runtime error of the same name,
	// but caught at compile time since the compiler already knows an expression's
	// scopedness statically.
	CannotStoreScopedAccountInMeta struct {
		parser.Range
	}

	// FeatureNotImplemented is returned (never panicked) when the compiler meets a
	// construct it does not support yet — e.g. colors or scoped accounts — so the
	// host gets an error instead of a crash.
	FeatureNotImplemented struct {
		parser.Range
		Feature string
	}

	// ExperimentalFeature is reported when the script uses a construct gated
	// behind a feature flag that wasn't enabled. Mirrors the interpreter's
	// interpreter.ExperimentalFeature.
	ExperimentalFeature struct {
		parser.Range
		FlagName flags.FeatureFlag
	}

	// DeniedFeature is reported when the script uses a feature the host denied.
	DeniedFeature struct {
		parser.Range
		FlagName flags.FeatureFlag
	}

	// InvalidFeature is reported when a #![feature(..)] declaration names a flag
	// that doesn't exist.
	InvalidFeature struct {
		parser.Range
		Feature string
	}

	// InternalError is a defect in the compiler: a state that no script should
	// be able to reach. Hosts must not report it as a problem with the script.
	InternalError struct {
		parser.Range
		Err error
	}

	// CapacityExceeded is reported when the program needs more of a bytecode
	// resource than the encoding can address: values live at once in one
	// register bank, instructions skipped by one forward jump, or entries
	// in a constant or variable pool. Err is the assembler's error. Range is the zero
	// range: the bound applies to the program as a whole.
	CapacityExceeded struct {
		parser.Range
		Err error
	}
)

// fromIRError classifies an error from ir.Typecheck or ir.Assemble. The IR is
// generated, so anything other than a capacity bound is a compiler defect.
func fromIRError(err error) CompilerError {
	var capacity ir.CapacityError
	if errors.As(err, &capacity) {
		return CapacityExceeded{Err: err}
	}
	return InternalError{Err: err}
}

// newUnsupportedNodeError reports an AST node, operator or builtin name missing from a
// switch that is meant to be exhaustive.
func newUnsupportedNodeError(rng parser.Range, node any) InternalError {
	return InternalError{Range: rng, Err: fmt.Errorf("unsupported node %#v", node)}
}

func (TypeError) compileError()                      {}
func (InvalidUncappedSource) compileError()          {}
func (DuplicateRemaining) compileError()             {}
func (InvalidMetaPosition) compileError()            {}
func (CannotCastToString) compileError()             {}
func (CannotStoreScopedAccountInMeta) compileError() {}
func (FeatureNotImplemented) compileError()          {}
func (ExperimentalFeature) compileError()            {}
func (DeniedFeature) compileError()                  {}
func (InvalidFeature) compileError()                 {}
func (InternalError) compileError()                  {}
func (CapacityExceeded) compileError()               {}

func (e FeatureNotImplemented) Error() string {
	return "internal error: feature not implemented: " + e.Feature
}
func (InvalidUncappedSource) Error() string {
	return "cannot take all balance of an unbounded source"
}
func (DuplicateRemaining) Error() string {
	return "only one 'remaining' clause is allowed in an allotment expression"
}
func (e TypeError) Error() string { return e.Kind.Message() }
func (InvalidMetaPosition) Error() string {
	return "meta() is only allowed as a variable origin"
}
func (e CannotCastToString) Error() string {
	return "cannot cast a value of type " + string(e.Type) + " to string"
}
func (CannotStoreScopedAccountInMeta) Error() string {
	return "cannot store a scoped account as a metadata value"
}
func (e ExperimentalFeature) Error() string {
	return fmt.Sprintf("this feature is experimental. You need the '%s' feature flag to enable it", e.FlagName)
}
func (e DeniedFeature) Error() string {
	return fmt.Sprintf("the host has disabled the '%s' feature", e.FlagName)
}
func (e InvalidFeature) Error() string {
	return fmt.Sprintf("Invalid feature: %s", e.Feature)
}
func (e InternalError) Error() string { return "internal error: " + e.Err.Error() }
func (e InternalError) Unwrap() error { return e.Err }

func (e CapacityExceeded) Error() string { return e.Err.Error() }
func (e CapacityExceeded) Unwrap() error { return e.Err }

var (
	_ CompilerError = (*TypeError)(nil)
	_ CompilerError = (*InvalidUncappedSource)(nil)
	_ CompilerError = (*DuplicateRemaining)(nil)
	_ CompilerError = (*InvalidMetaPosition)(nil)
	_ CompilerError = (*CannotCastToString)(nil)
	_ CompilerError = (*CannotStoreScopedAccountInMeta)(nil)
	_ CompilerError = (*FeatureNotImplemented)(nil)
	_ CompilerError = (*ExperimentalFeature)(nil)
	_ CompilerError = (*DeniedFeature)(nil)
	_ CompilerError = (*InvalidFeature)(nil)
	_ CompilerError = (*InternalError)(nil)
	_ CompilerError = (*CapacityExceeded)(nil)
)
