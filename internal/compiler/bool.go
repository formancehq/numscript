package compiler

import (
	"github.com/formancehq/numscript/internal/flags"
	"github.com/formancehq/numscript/internal/ir"
	"github.com/formancehq/numscript/internal/parser"
	"github.com/formancehq/numscript/internal/typecheck"
)

// compileBoolInfix compiles ==, !=, && and ||. ok is false for any other operator.
func (st *state) compileBoolInfix(expr *parser.BinaryInfix) (reg ir.Reg, ok bool, err CompilerError) {
	switch expr.Operator {
	case parser.InfixOperatorEq, parser.InfixOperatorNotEq:
		if err := st.checkFeatureFlag(expr.Range, flags.ExperimentalBool); err != nil {
			return 0, true, err
		}
		eq, err := st.compileEq(expr.Left, expr.Right)
		if err != nil {
			return 0, true, err
		}
		if expr.Operator == parser.InfixOperatorEq {
			return eq, true, nil
		}
		return st.not(eq), true, nil

	case parser.InfixOperatorAnd, parser.InfixOperatorOr:
		if err := st.checkFeatureFlag(expr.Range, flags.ExperimentalBool); err != nil {
			return 0, true, err
		}
		reg, err := st.compileShortCircuit(expr.Operator == parser.InfixOperatorOr, expr.Left, expr.Right)
		return reg, true, err

	default:
		return 0, false, nil
	}
}

func (st *state) not(arg ir.Reg) ir.Reg {
	return st.PushWithDest(func(dest ir.Reg) ir.Instr {
		return ir.UnaryOp{Op: ir.OpNot{}, Arg: arg, Dest: dest}
	})
}

// compileShortCircuit compiles `left && right` (isOr false) or `left || right`
// (isOr true): right is only evaluated when left doesn't decide the result.
func (st *state) compileShortCircuit(isOr bool, left, right parser.ValueExpr) (ir.Reg, CompilerError) {
	leftReg, err := st.compileExpr(left)
	if err != nil {
		return 0, err
	}
	res := st.PushWithDest(func(dest ir.Reg) ir.Instr {
		return ir.UnaryOp{Op: ir.OpBoolCopy{}, Arg: leftReg, Dest: dest}
	})

	end := st.FreshLabel("bool_end")
	if isOr {
		st.Push(ir.JmpIfTrue{Cond: res, Target: end})
	} else {
		st.Push(ir.JmpIfFalse{Cond: res, Target: end})
	}

	rightReg, err := st.compileExpr(right)
	if err != nil {
		return 0, err
	}
	st.Push(ir.UnaryOp{Op: ir.OpBoolCopy{}, Arg: rightReg, Dest: res})
	st.Push(ir.LabelMarker{Label: end})
	return res, nil
}

// and is a non-short-circuiting conjunction of two already-computed bools.
func (st *state) and(left, right ir.Reg) ir.Reg {
	res := st.PushWithDest(func(dest ir.Reg) ir.Instr {
		return ir.UnaryOp{Op: ir.OpBoolCopy{}, Arg: left, Dest: dest}
	})
	end := st.FreshLabel("and_end")
	st.Push(ir.JmpIfFalse{Cond: res, Target: end})
	st.Push(ir.UnaryOp{Op: ir.OpBoolCopy{}, Arg: right, Dest: res})
	st.Push(ir.LabelMarker{Label: end})
	return res
}

// compileEq is structural equality; typecheck guarantees both sides share a type.
func (st *state) compileEq(left, right parser.ValueExpr) (ir.Reg, CompilerError) {
	switch t := st.exprTypes[left]; t {
	case typecheck.TypeMonetary:
		l, err := st.compileMonetaryExpr(left)
		if err != nil {
			return 0, err
		}
		r, err := st.compileMonetaryExpr(right)
		if err != nil {
			return 0, err
		}
		return st.and(
			st.binaryBool(ir.OpStrEq{}, l.Asset, r.Asset),
			st.binaryBool(ir.OpEqInt{}, l.Amount, r.Amount),
		), nil

	case typecheck.TypeAccount:
		l, err := st.compileAccountExpr(left)
		if err != nil {
			return 0, err
		}
		r, err := st.compileAccountExpr(right)
		if err != nil {
			return 0, err
		}
		nameEq := st.binaryBool(ir.OpStrEq{}, l.Name, r.Name)
		if l.Scope == nil && r.Scope == nil {
			return nameEq, nil
		}
		return st.and(nameEq, st.binaryBool(ir.OpStrEq{}, st.scopeOrEmpty(l), st.scopeOrEmpty(r))), nil
	}

	l, err := st.compileExpr(left)
	if err != nil {
		return 0, err
	}
	r, err := st.compileExpr(right)
	if err != nil {
		return 0, err
	}

	switch t := st.exprTypes[left]; t {
	case typecheck.TypeNumber:
		return st.binaryBool(ir.OpEqInt{}, l, r), nil
	case typecheck.TypePortion:
		return st.binaryBool(ir.OpEqPortion{}, l, r), nil
	case typecheck.TypeString, typecheck.TypeAsset:
		return st.binaryBool(ir.OpStrEq{}, l, r), nil
	case typecheck.TypeBool:
		// l == r  is  l ? r : !r
		res := st.PushWithDest(func(dest ir.Reg) ir.Instr {
			return ir.UnaryOp{Op: ir.OpBoolCopy{}, Arg: r, Dest: dest}
		})
		end := st.FreshLabel("bool_eq_end")
		st.Push(ir.JmpIfTrue{Cond: l, Target: end})
		st.Push(ir.UnaryOp{Op: ir.OpNot{}, Arg: r, Dest: res})
		st.Push(ir.LabelMarker{Label: end})
		return res, nil
	default:
		return 0, UnsupportedNode{Range: left.GetRange(), Node: t}
	}
}

func (st *state) binaryBool(op ir.BinKind, left, right ir.Reg) ir.Reg {
	return st.PushWithDest(func(dest ir.Reg) ir.Instr {
		return ir.BinaryOp{Op: op, Left: left, Right: right, Dest: dest}
	})
}

func (st *state) scopeOrEmpty(acc accountValue) ir.Reg {
	if acc.Scope != nil {
		return *acc.Scope
	}
	return st.PushWithDest(func(dest ir.Reg) ir.Instr {
		return ir.LoadStr{Value: "", Dest: dest}
	})
}

// boolToString renders a bool as its metadata form, "true" or "false".
func (st *state) boolToString(b ir.Reg) ir.Reg {
	res := st.PushWithDest(func(dest ir.Reg) ir.Instr {
		return ir.LoadStr{Value: "true", Dest: dest}
	})
	end := st.FreshLabel("bool_str_end")
	st.Push(ir.JmpIfTrue{Cond: b, Target: end})
	st.Push(ir.LoadStr{Value: "false", Dest: res})
	st.Push(ir.LabelMarker{Label: end})
	return res
}
