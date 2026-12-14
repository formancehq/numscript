package encode

import (
	"fmt"
	"strings"

	"github.com/formancehq/numscript/internal/funds"
	"github.com/formancehq/numscript/internal/ir"
	"github.com/formancehq/numscript/internal/prove/smt"
)

// A string that depends on script variables is a guarded string: a finite
// list of alternatives, each a concrete string under a choice of candidate
// values for the variables it was built from. The choices of two
// alternatives of one string always disagree on some variable, so at most
// one alternative holds in a model, and the solver picks it by picking the
// variables' values. A constant is one alternative under the empty choice.

// choice says that string variable v (an index into encoder.strVars) takes
// its candidate number c.
type choice struct{ v, c int }

// assign is a conjunction of choices, sorted by variable.
type assign []choice

// and conjoins two assignments. It fails when they give one variable two
// values: the conjunction is unsatisfiable.
func (a assign) and(b assign) (assign, bool) {
	if len(a) == 0 {
		return b, true
	}
	if len(b) == 0 {
		return a, true
	}
	out := make(assign, 0, len(a)+len(b))
	i, j := 0, 0
	for i < len(a) && j < len(b) {
		switch {
		case a[i].v < b[j].v:
			out = append(out, a[i])
			i++
		case a[i].v > b[j].v:
			out = append(out, b[j])
			j++
		default:
			if a[i].c != b[j].c {
				return nil, false
			}
			out = append(out, a[i])
			i++
			j++
		}
	}
	out = append(out, a[i:]...)
	out = append(out, b[j:]...)
	return out, true
}

// implies says whether a makes every choice of b.
func (a assign) implies(b assign) bool {
	i := 0
	for _, c := range b {
		for i < len(a) && a[i].v < c.v {
			i++
		}
		if i == len(a) || a[i] != c {
			return false
		}
	}
	return true
}

func (a assign) key() string {
	var sb strings.Builder
	for _, c := range a {
		fmt.Fprintf(&sb, "%d=%d,", c.v, c.c)
	}
	return sb.String()
}

type strAlt struct {
	when assign
	s    string
}

// strVal is a str register: a guarded string, or a string the model does not
// track (known is false), such as the text of a symbolic number.
type strVal struct {
	known bool
	alts  []strAlt
}

func constStr(s string) strVal {
	return strVal{known: true, alts: []strAlt{{s: s}}}
}

// constant is the value of a string that depends on no variable.
func (v strVal) constant() (string, bool) {
	if v.known && len(v.alts) == 1 && len(v.alts[0].when) == 0 {
		return v.alts[0].s, true
	}
	return "", false
}

func (v strVal) equal(w strVal) bool {
	if v.known != w.known || len(v.alts) != len(w.alts) {
		return false
	}
	for i := range v.alts {
		if v.alts[i].s != w.alts[i].s || v.alts[i].when.key() != w.alts[i].when.key() {
			return false
		}
	}
	return true
}

// guard is the Bool term of an assignment.
func (e *encoder) guard(a assign) smt.Term {
	ts := make([]smt.Term, len(a))
	for i, c := range a {
		ts[i] = smt.Eq(e.strVars[c.v].sym(), smt.Int64(int64(c.c)))
	}
	return smt.And(ts...)
}

// excluded says whether an assignment cannot hold on the current path: an
// earlier assert_valid_account or a branch on a str_eq ruled it out.
func (s *state) excludes(a assign) bool {
	for _, ex := range s.excluded {
		if a.implies(ex) {
			return true
		}
	}
	return false
}

func (s *state) exclude(a assign) {
	if !s.excludes(a) {
		s.excluded = append(s.excluded, a)
	}
}

// live lists the alternatives of a tracked string that the current path
// has not ruled out.
func (e *encoder) live(pos int, r ir.Reg) ([]strAlt, error) {
	v, err := e.reg(pos, r)
	if err != nil {
		return nil, err
	}
	if !v.s.known {
		return nil, e.unsupported(pos, fmt.Sprintf("the value of string register $r%d is not a constant", r))
	}
	if len(e.cur.excluded) == 0 {
		return v.s.alts, nil
	}
	out := make([]strAlt, 0, len(v.s.alts))
	for _, a := range v.s.alts {
		if !e.cur.excludes(a.when) {
			out = append(out, a)
		}
	}
	return out, nil
}

// acct is one account an operand can name, with the condition under which
// it does. whens lists the assignments behind the condition, so that two
// operands that cannot hold together are recognised without the solver.
type acct struct {
	name  string
	whens []assign
	g     smt.Term
}

func compatible(a, b acct) bool {
	for _, x := range a.whens {
		for _, y := range b.whens {
			if _, ok := x.and(y); ok {
				return true
			}
		}
	}
	return false
}

// operand resolves an account operand to its alternatives, grouped by
// name. A name that depends on a variable must be a valid account name:
// the VM only fails on an invalid one at assert_valid_account, which rules
// the alternative out before this point.
func (e *encoder) operand(pos int, r ir.Reg) ([]acct, error) {
	alts, err := e.live(pos, r)
	if err != nil {
		return nil, err
	}
	var out []acct
	index := map[string]int{}
	for _, a := range alts {
		if len(a.when) != 0 && !funds.ValidateAccount(a.s) {
			return nil, e.unsupported(pos, fmt.Sprintf("string register $r%d can hold %q, which is not an account name: assert_valid_account must check it first", r, a.s))
		}
		i, ok := index[a.s]
		if !ok {
			i = len(out)
			index[a.s] = i
			out = append(out, acct{name: a.s})
		}
		out[i].whens = append(out[i].whens, a.when)
	}
	if len(out) == 0 {
		return nil, fmt.Errorf("encode: instruction %d: string register $r%d has no possible value on a live path", pos, r)
	}
	for i := range out {
		gs := make([]smt.Term, len(out[i].whens))
		for j, w := range out[i].whens {
			gs[j] = e.guard(w)
		}
		out[i].g = smt.Or(gs...)
	}
	return out, nil
}

// readBalance is the running balance of the account an operand names: an ite
// chain over its alternatives. Exactly one of them holds on a live path, so
// the last one needs no guard.
func (e *encoder) readBalance(accts []acct, asset string) smt.Term {
	t := e.balanceOf(e.cur, Key{accts[len(accts)-1].name, asset})
	for i := len(accts) - 2; i >= 0; i-- {
		t = smt.Ite(accts[i].g, e.balanceOf(e.cur, Key{accts[i].name, asset}), t)
	}
	return t
}

func (e *encoder) addString(pos int, in ir.BinaryOp) error {
	l, err := e.reg(pos, in.Left)
	if err != nil {
		return err
	}
	r, err := e.reg(pos, in.Right)
	if err != nil {
		return err
	}
	if !l.s.known || !r.s.known {
		e.cur.regs[in.Dest] = regVal{}
		return nil
	}
	var alts []strAlt
	for _, x := range l.s.alts {
		for _, y := range r.s.alts {
			when, ok := x.when.and(y.when)
			if !ok {
				continue
			}
			alts = append(alts, strAlt{when: when, s: x.s + y.s})
			if len(alts) > e.maxAlts {
				return e.unsupported(pos, fmt.Sprintf("string register $r%d has more than %d alternatives (raise --max-alternatives)", in.Dest, e.maxAlts))
			}
		}
	}
	e.cur.regs[in.Dest] = regVal{s: strVal{known: true, alts: alts}}
	return nil
}

func (e *encoder) strEq(pos int, in ir.BinaryOp) error {
	l, err := e.live(pos, in.Left)
	if err != nil {
		return err
	}
	r, err := e.live(pos, in.Right)
	if err != nil {
		return err
	}
	// A value that is not an account name stands for every such value, so
	// comparing it would wrongly make them all equal.
	for _, side := range [][]strAlt{l, r} {
		for _, a := range side {
			if len(a.when) != 0 && !funds.ValidateAccount(a.s) {
				return e.unsupported(pos, fmt.Sprintf("a string that can be %q, which is not an account name, is compared: assert_valid_account must check it first", a.s))
			}
		}
	}
	// Each side holds exactly one alternative, so the strings are equal
	// exactly when an equal pair holds.
	var whens []assign
	var gs []smt.Term
	for _, x := range l {
		for _, y := range r {
			if x.s != y.s {
				continue
			}
			when, ok := x.when.and(y.when)
			if !ok {
				continue
			}
			whens = append(whens, when)
			gs = append(gs, e.guard(when))
		}
	}
	e.cur.regs[in.Dest] = regVal{t: smt.Or(gs...), eqWhen: whens, isStrEq: true}
	return nil
}

// assertValidAccount fails on the alternatives that are not account names,
// and rules them out of what follows.
func (e *encoder) assertValidAccount(pos int, in ir.AssertValidAccount) error {
	alts, err := e.live(pos, in.Account)
	if err != nil {
		return err
	}
	var invalid []assign
	var gs []smt.Term
	for _, a := range alts {
		if !funds.ValidateAccount(a.s) {
			invalid = append(invalid, a.when)
			gs = append(gs, e.guard(a.when))
		}
	}
	e.fail(pos, InvalidAccount, smt.Or(gs...))
	if e.cur.dead {
		return nil
	}
	for _, a := range invalid {
		e.cur.exclude(a)
	}
	return nil
}

// narrow records, on the two sides of a branch on a str_eq, which candidates
// of the compared variable each side leaves possible. It applies when the
// comparison depends on one variable only; otherwise the reach guards alone
// carry the information, which is always sound.
func (e *encoder) narrow(taken, fallthrough_ *state, v regVal, takenWhenTrue bool) {
	if !v.isStrEq || len(v.eqWhen) == 0 {
		return
	}
	variable := -1
	in := map[int]bool{}
	for _, w := range v.eqWhen {
		if len(w) != 1 || (variable >= 0 && w[0].v != variable) {
			return
		}
		variable = w[0].v
		in[w[0].c] = true
	}
	eq, ne := taken, fallthrough_
	if !takenWhenTrue {
		eq, ne = fallthrough_, taken
	}
	for c := range e.strVars[variable].cands {
		a := assign{{variable, c}}
		if in[c] {
			if ne != nil {
				ne.exclude(a)
			}
		} else if eq != nil {
			eq.exclude(a)
		}
	}
}
