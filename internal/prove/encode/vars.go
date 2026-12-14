package encode

import (
	"fmt"
	"math/big"

	"github.com/formancehq/numscript/internal/compiler"
	"github.com/formancehq/numscript/internal/ir"
	"github.com/formancehq/numscript/internal/prove/smt"
	"github.com/formancehq/numscript/internal/typecheck"
	"github.com/formancehq/numscript/internal/vm"
)

// A script variable is a free input of the model, like an initial balance: the
// prover checks every value the VM accepts, with no assumption on it. A
// `number` var is an Int named var($n). The other types are not modeled yet.

// VarName is the SMT symbol of a number variable (name without the '$').
func VarName(name string) string { return "var($" + name + ")" }

// IRVars names the variables an IR program loads, for input that has no
// declarations: `int<i>` for slot i of the ints pool, a number, and `str<i>`
// for slot i of the strings pool.
func IRVars(instrs []ir.Instr) []compiler.VarLayout {
	seen := map[string]bool{}
	var out []compiler.VarLayout
	for _, in := range instrs {
		lv, ok := in.(ir.LoadVar)
		if !ok {
			continue
		}
		var l compiler.VarLayout
		if _, isInt := lv.Typ.(ir.VarInt); isInt {
			l = compiler.VarLayout{Name: fmt.Sprintf("int%d", lv.Index), Type: typecheck.TypeNumber, Ints: []uint16{lv.Index}}
		} else {
			l = compiler.VarLayout{Name: fmt.Sprintf("str%d", lv.Index), Type: typecheck.TypeString, Strs: []uint16{lv.Index}}
		}
		if seen[l.Name] {
			continue
		}
		seen[l.Name] = true
		out = append(out, l)
	}
	return out
}

// checkVars rejects the declarations the encoder does not model and indexes
// the number vars by their ints pool slot.
func (e *encoder) checkVars(vars []compiler.VarLayout) error {
	e.intVars = map[uint16]string{}
	for _, v := range vars {
		reason := ""
		switch v.Type {
		case typecheck.TypeNumber:
			if len(v.Ints) != 1 || len(v.Strs) != 0 {
				return fmt.Errorf("encode: number variable $%s does not fill exactly one ints slot", v.Name)
			}
			if prev, ok := e.intVars[v.Ints[0]]; ok {
				return fmt.Errorf("encode: variables $%s and $%s share ints slot %d", prev, v.Name, v.Ints[0])
			}
			e.intVars[v.Ints[0]] = v.Name
			e.vars = append(e.vars, v)
			continue
		case typecheck.TypeMonetary:
			reason = fmt.Sprintf("monetary variable $%s is not supported: declare `number $%s` and write the monetary as `[USD/2 $%s]`", v.Name, v.Name, v.Name)
		case typecheck.TypeAsset:
			reason = fmt.Sprintf("asset variable $%s is not supported: write the asset literally, with a `number $n` for the amount: `[USD/2 $n]`", v.Name)
		case typecheck.TypePortion:
			reason = fmt.Sprintf("portion variable $%s is not supported", v.Name)
		case typecheck.TypeAccount:
			reason = fmt.Sprintf("account variable $%s is not supported yet", v.Name)
		case typecheck.TypeString:
			reason = fmt.Sprintf("string variable $%s is not supported", v.Name)
		default:
			reason = fmt.Sprintf("variable $%s has type %s, which is not supported", v.Name, v.Type)
		}
		return UnsupportedError{Index: -1, Reason: reason}
	}
	return nil
}

// loadVar models load_var: a number var is its free input.
func (e *encoder) loadVar(pos int, in ir.LoadVar) error {
	if _, isInt := in.Typ.(ir.VarInt); !isInt {
		return e.unsupported(pos, "string variables are not supported")
	}
	name, ok := e.intVars[in.Index]
	if !ok {
		return fmt.Errorf("encode: instruction %d loads ints slot %d, which no number variable fills", pos, in.Index)
	}
	e.cur.regs[in.Dest] = regVal{t: smt.Symbol(VarName(name), smt.SortInt)}
	return nil
}

// VMVars builds the vm.Vars that give each number variable its value in
// values (missing ones are 0).
func VMVars(vars []compiler.VarLayout, values map[string]*big.Int) *vm.Vars {
	out := &vm.Vars{Version: vm.CurrentBytecodeVersion}
	for _, v := range vars {
		for _, i := range v.Ints {
			for len(out.IntsPool) <= int(i) {
				out.IntsPool = append(out.IntsPool, big.Int{})
			}
		}
		for _, i := range v.Strs {
			for len(out.StringsPool) <= int(i) {
				out.StringsPool = append(out.StringsPool, "")
			}
		}
		if v.Type == typecheck.TypeNumber && len(v.Ints) == 1 {
			if n := values[v.Name]; n != nil {
				out.IntsPool[v.Ints[0]].Set(n)
			}
		}
	}
	return out
}
