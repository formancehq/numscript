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

	UnboundVar struct {
		parser.Range
		Var string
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

	// InvalidScopedAccountPosition is reported when scoped() is reached from a
	// position that only wants a plain string/generic value (e.g. account
	// interpolation, or any other non-account context) — a defensive check that
	// should be unreachable given the compiler's other call sites already route
	// account-typed expressions through compileAccountExpr.
	InvalidScopedAccountPosition struct {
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

	// InvalidFeature is reported when a #![feature(..)] declaration names a flag
	// that doesn't exist.
	InvalidFeature struct {
		parser.Range
		Feature string
	}

	// UnsupportedNode is the compiler's defensive backstop for a switch over an
	// AST node, operator, or builtin name that's meant to be exhaustive (every
	// case the parser/typecheck can currently produce is handled) but isn't
	// enforced as such by the Go compiler — e.g. a switch on a string-typed
	// operator, or a fixed set of builtin names. Reaching it means the compiler
	// has drifted out of sync with the parser or typecheck, not something a
	// script can trigger, so the message carries a debug dump rather than
	// user-actionable text.
	UnsupportedNode struct {
		parser.Range
		Node any
	}

	// CapacityExceeded is reported when the program needs more of a bytecode
	// resource than the encoding can address: values live at once in one
	// register bank, instructions skipped by one forward jump, or distinct
	// constants in one pool. Resource names it; Limit is the most a program may
	// use. Range is the zero range: the bound applies to the program as a whole.
	CapacityExceeded struct {
		parser.Range
		Resource CapacityResource
		Limit    int
	}
)

// CapacityResource names the bytecode resource a capacity error ran out of.
type CapacityResource = ir.CapacityResource

const (
	ResourceStringRegisters  = ir.ResourceStringRegisters
	ResourceIntRegisters     = ir.ResourceIntRegisters
	ResourcePortionRegisters = ir.ResourcePortionRegisters
	ResourceBoolRegisters    = ir.ResourceBoolRegisters
	ResourceJumpOffset       = ir.ResourceJumpOffset
	ResourceStringConstants  = ir.ResourceStringConstants
	ResourceIntConstants     = ir.ResourceIntConstants
)

// capacityError lifts the assembler's capacity error into CapacityExceeded;
// any other error is returned unchanged.
func capacityError(err error) error {
	var c ir.CapacityError
	if !errors.As(err, &c) {
		return err
	}
	return CapacityExceeded{Resource: c.Resource, Limit: c.Limit}
}

func (UnboundVar) compileError()                     {}
func (TypeError) compileError()                      {}
func (InvalidUncappedSource) compileError()          {}
func (DuplicateRemaining) compileError()             {}
func (InvalidMetaPosition) compileError()            {}
func (CannotCastToString) compileError()             {}
func (CannotStoreScopedAccountInMeta) compileError() {}
func (InvalidScopedAccountPosition) compileError()   {}
func (FeatureNotImplemented) compileError()          {}
func (ExperimentalFeature) compileError()            {}
func (InvalidFeature) compileError()                 {}
func (UnsupportedNode) compileError()                {}
func (CapacityExceeded) compileError()               {}

func (e FeatureNotImplemented) Error() string {
	return "internal error: feature not implemented: " + e.Feature
}
func (e UnboundVar) Error() string {
	return fmt.Sprintf("the variable '$%s' was not declared", e.Var)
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
func (InvalidScopedAccountPosition) Error() string {
	return "a scoped account cannot be used here"
}
func (e ExperimentalFeature) Error() string {
	return fmt.Sprintf("this feature is experimental. You need the '%s' feature flag to enable it", e.FlagName)
}
func (e InvalidFeature) Error() string {
	return fmt.Sprintf("Invalid feature: %s", e.Feature)
}
func (e UnsupportedNode) Error() string {
	return fmt.Sprintf("internal error: unsupported node %#v", e.Node)
}

// CapacityExceeded keeps the assembler's message and unwraps to its sentinel
// (ir.ErrRegisterBankOverflow, ir.ErrJumpOverflow or
// ir.ErrConstantPoolOverflow, by resource).
func (e CapacityExceeded) Error() string { return e.capacity().Error() }
func (e CapacityExceeded) Unwrap() error { return e.capacity().Unwrap() }
func (e CapacityExceeded) capacity() ir.CapacityError {
	return ir.CapacityError{Resource: e.Resource, Limit: e.Limit}
}

var (
	_ CompilerError = (*UnboundVar)(nil)
	_ CompilerError = (*TypeError)(nil)
	_ CompilerError = (*InvalidUncappedSource)(nil)
	_ CompilerError = (*DuplicateRemaining)(nil)
	_ CompilerError = (*InvalidMetaPosition)(nil)
	_ CompilerError = (*CannotCastToString)(nil)
	_ CompilerError = (*CannotStoreScopedAccountInMeta)(nil)
	_ CompilerError = (*InvalidScopedAccountPosition)(nil)
	_ CompilerError = (*FeatureNotImplemented)(nil)
	_ CompilerError = (*ExperimentalFeature)(nil)
	_ CompilerError = (*InvalidFeature)(nil)
	_ CompilerError = (*UnsupportedNode)(nil)
	_ CompilerError = (*CapacityExceeded)(nil)
)
