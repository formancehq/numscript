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
// `number` var is an Int named var($n). An `account` or `string` var is an
// Int of the same name that indexes its candidate values (candidates.go).
// The other types are not modeled.

// VarName is the SMT symbol of a variable (name without the '$').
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

// strVar is an `account` or `string` variable: a free Int that indexes its
// candidate values.
type strVar struct {
	name  string
	typ   typecheck.Type
	slot  uint16
	cands []string
}

func (v *strVar) sym() smt.Term { return smt.Symbol(VarName(v.name), smt.SortInt) }

// checkVars rejects the declarations the encoder does not model and indexes
// the others by the pool slot they fill.
func (e *encoder) checkVars(vars []compiler.VarLayout) error {
	e.intVars = map[uint16]string{}
	e.strSlots = map[uint16]int{}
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
		case typecheck.TypeAccount, typecheck.TypeString:
			if len(v.Strs) != 1 || len(v.Ints) != 0 {
				return fmt.Errorf("encode: %s variable $%s does not fill exactly one strings slot", v.Type, v.Name)
			}
			if prev, ok := e.strSlots[v.Strs[0]]; ok {
				return fmt.Errorf("encode: variables $%s and $%s share strings slot %d", e.strVars[prev].name, v.Name, v.Strs[0])
			}
			e.strSlots[v.Strs[0]] = len(e.strVars)
			e.strVars = append(e.strVars, &strVar{name: v.Name, typ: v.Type, slot: v.Strs[0]})
			continue
		case typecheck.TypeMonetary:
			reason = fmt.Sprintf("monetary variable $%s is not supported: declare `number $%s` and write the monetary as `[USD/2 $%s]`", v.Name, v.Name, v.Name)
		case typecheck.TypeAsset:
			reason = fmt.Sprintf("asset variable $%s is not supported: write the asset literally, with a `number $n` for the amount: `[USD/2 $n]`", v.Name)
		case typecheck.TypePortion:
			reason = fmt.Sprintf("portion variable $%s is not supported", v.Name)
		default:
			reason = fmt.Sprintf("variable $%s has type %s, which is not supported", v.Name, v.Type)
		}
		return UnsupportedError{Index: -1, Reason: reason}
	}
	return nil
}

// loadVar models load_var: a number var is its free input, a string var the
// guarded string of its candidates.
func (e *encoder) loadVar(pos int, in ir.LoadVar) error {
	if _, isInt := in.Typ.(ir.VarInt); !isInt {
		v, ok := e.strSlots[in.Index]
		if !ok {
			return fmt.Errorf("encode: instruction %d loads strings slot %d, which no account or string variable fills", pos, in.Index)
		}
		alts := make([]strAlt, len(e.strVars[v].cands))
		for c, s := range e.strVars[v].cands {
			alts[c] = strAlt{when: assign{{v, c}}, s: s}
		}
		e.cur.regs[in.Dest] = regVal{s: strVal{known: true, alts: alts}}
		return nil
	}
	name, ok := e.intVars[in.Index]
	if !ok {
		return fmt.Errorf("encode: instruction %d loads ints slot %d, which no number variable fills", pos, in.Index)
	}
	e.cur.regs[in.Dest] = regVal{t: smt.Symbol(VarName(name), smt.SortInt)}
	return nil
}

// VarValues are concrete values of a script's variables, by name without
// the '$': Ints for number vars, Strs for account and string vars.
type VarValues struct {
	Ints map[string]*big.Int
	Strs map[string]string
}

// VMVars builds the vm.Vars that give each variable its value in values (a
// missing number is 0, a missing string is empty).
func VMVars(vars []compiler.VarLayout, values VarValues) *vm.Vars {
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
		switch {
		case v.Type == typecheck.TypeNumber && len(v.Ints) == 1:
			if n := values.Ints[v.Name]; n != nil {
				out.IntsPool[v.Ints[0]].Set(n)
			}
		case (v.Type == typecheck.TypeAccount || v.Type == typecheck.TypeString) && len(v.Strs) == 1:
			out.StringsPool[v.Strs[0]] = values.Strs[v.Name]
		}
	}
	return out
}
