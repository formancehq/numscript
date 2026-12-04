package compiler

import (
	"fmt"
	"math/big"

	"github.com/formancehq/numscript/internal/funds"
	"github.com/formancehq/numscript/internal/typecheck"
	"github.com/formancehq/numscript/internal/vm"
)

type VarsEncoder struct {
	decls []varDecl
	nStr  int
	nInt  int
}

type varDecl struct {
	name string
	typ  typecheck.Type
}

// MissingVariable is returned by Encode when the payload has no value for a
// declared variable.
type MissingVariable struct {
	Name string
}

func (e MissingVariable) Error() string {
	return fmt.Sprintf("missing variable: $%s", e.Name)
}

// InvalidVariableValue is returned by Encode when a variable's raw value does
// not parse as its declared type.
type InvalidVariableValue struct {
	Name  string
	Type  typecheck.Type
	Raw   string
	Cause error
}

func (e InvalidVariableValue) Error() string {
	return fmt.Sprintf("variable $%s: %v", e.Name, e.Cause)
}

func (e InvalidVariableValue) Unwrap() error {
	return e.Cause
}

// TODO review AI blob
func (e VarsEncoder) Encode(vars map[string]string) (vm.Vars, error) {
	strs := make([]string, 0, e.nStr)
	ints := make([]big.Int, 0, e.nInt)

	for _, d := range e.decls {
		raw, ok := vars[d.name]
		if !ok {
			return vm.Vars{}, MissingVariable{Name: d.name}
		}

		var err error
		strs, ints, err = appendVar(strs, ints, d.typ, raw)
		if err != nil {
			return vm.Vars{}, InvalidVariableValue{Name: d.name, Type: d.typ, Raw: raw, Cause: err}
		}
	}

	return vm.Vars{StringsPool: strs, IntsPool: ints, Version: vm.CurrentBytecodeVersion}, nil
}

// TODO review AI blob
func appendVar(strs []string, ints []big.Int, typ typecheck.Type, raw string) ([]string, []big.Int, error) {
	switch typ {
	case typecheck.TypeNumber:
		n, ok := funds.ParseNumber(raw)
		if !ok {
			return strs, ints, fmt.Errorf("invalid number: %q", raw)
		}
		ints = append(ints, *n)

	case typecheck.TypeString:
		strs = append(strs, raw)

	case typecheck.TypeAccount:
		if !funds.ValidateAccount(raw) {
			return strs, ints, fmt.Errorf("invalid account: %q", raw)
		}
		strs = append(strs, raw)

	case typecheck.TypeAsset:
		if !funds.ValidateAsset(raw) {
			return strs, ints, fmt.Errorf("invalid asset: %q", raw)
		}
		strs = append(strs, raw)

	case typecheck.TypePortion:
		r, err := funds.ParsePortion(raw)
		if err != nil {
			return strs, ints, err
		}
		ints = append(ints, *r.Num(), *r.Denom())

	case typecheck.TypeBool:
		b, ok := funds.ParseBool(raw)
		if !ok {
			return strs, ints, fmt.Errorf("invalid bool: %q", raw)
		}
		var n big.Int
		if b {
			n.SetInt64(1)
		}
		ints = append(ints, n)

	case typecheck.TypeMonetary:
		asset, amount, err := funds.ParseMonetary(raw)
		if err != nil {
			return strs, ints, err
		}
		strs = append(strs, asset)
		ints = append(ints, *amount)

	default:
		panic("unexpected var type: " + typ)
	}

	return strs, ints, nil
}
