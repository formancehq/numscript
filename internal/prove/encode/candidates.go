package encode

import (
	"fmt"
	"slices"
	"strings"

	"github.com/formancehq/numscript/internal/funds"
	"github.com/formancehq/numscript/internal/ir"
	"github.com/formancehq/numscript/internal/typecheck"
)

// Candidate values of the string variables.
//
// A run depends on the value of an `account` or `string` var only through
// the account names built from it: whether each is a valid name, which
// named account it equals (an account a script or a property spells out),
// which forall patterns it matches, and which of them are equal to each
// other. Two assignments of the vars that agree on all of that give the same
// run up to a renaming of the accounts nobody names, and a property cannot
// tell such accounts apart. So it is enough to check one assignment per
// class, and the candidates below hold one. prove.md, "Account and string
// vars", has the argument; the shapes that would break it are rejected by
// scanStrings.

// tmpl is how a var builds an account name: `pre:$v:post`, in segments. The
// identity template (both empty) is the var used as the name itself.
type tmpl struct{ pre, post []string }

func (t tmpl) identity() bool { return len(t.pre) == 0 && len(t.post) == 0 }

func (t tmpl) key() string {
	return strings.Join(t.pre, ":") + "\x00" + strings.Join(t.post, ":")
}

func (t tmpl) apply(x []string) []string {
	out := make([]string, 0, len(t.pre)+len(x)+len(t.post))
	out = append(out, t.pre...)
	out = append(out, x...)
	return append(out, t.post...)
}

func (t tmpl) String() string {
	parts := append(append(append([]string{}, t.pre...), "$"), t.post...)
	return "@" + strings.Join(parts, ":")
}

// part is a piece of a string under construction: a literal, a var (an index
// into encoder.strVars), or something the model does not track.
type part struct {
	lit     string
	v       int
	unknown bool
}

type form []part

func (f form) key() string {
	var sb strings.Builder
	for _, p := range f {
		switch {
		case p.unknown:
			sb.WriteString("\x01?")
		case p.v >= 0:
			fmt.Fprintf(&sb, "\x01%d", p.v)
		default:
			sb.WriteString("\x02" + p.lit)
		}
	}
	return sb.String()
}

func concat(a, b form) form {
	out := append(form{}, a...)
	for _, p := range b {
		if n := len(out); n > 0 && out[n-1].v < 0 && !out[n-1].unknown && p.v < 0 && !p.unknown {
			out[n-1].lit += p.lit
			continue
		}
		out = append(out, p)
	}
	return out
}

const maxForms = 64

// stringUses is what scanStrings finds: the constant names that reach an
// account operand or a string comparison, and per string var the templates
// through which it does.
type stringUses struct {
	names map[string]struct{}
	tmpls [][]tmpl // per var, deduplicated
}

// scanStrings follows strings through the program without regard to control
// flow: a register holds every form any of its assignments can give it. That
// over-approximates the forms that reach an operand, which is the safe side:
// a form that never occurs only adds candidates.
func (e *encoder) scanStrings() (*stringUses, error) {
	uses := &stringUses{names: map[string]struct{}{}, tmpls: make([][]tmpl, len(e.strVars))}
	seenTmpl := make([]map[string]bool, len(e.strVars))
	for i := range seenTmpl {
		seenTmpl[i] = map[string]bool{}
	}
	regs := map[ir.Reg][]form{}
	seen := map[ir.Reg]map[string]bool{}
	add := func(pos int, r ir.Reg, fs ...form) error {
		if seen[r] == nil {
			seen[r] = map[string]bool{}
		}
		for _, f := range fs {
			if k := f.key(); !seen[r][k] {
				seen[r][k] = true
				regs[r] = append(regs[r], f)
			}
		}
		if len(regs[r]) > maxForms {
			return e.unsupported(pos, fmt.Sprintf("string register $r%d is built in more than %d ways", r, maxForms))
		}
		return nil
	}
	use := func(pos int, r ir.Reg) error {
		for _, f := range regs[r] {
			var vars []int
			unknown := false
			for _, p := range f {
				if p.unknown {
					unknown = true
				} else if p.v >= 0 {
					vars = append(vars, p.v)
				}
			}
			switch {
			case len(vars) == 0 && unknown:
			case len(vars) == 0:
				name := ""
				if len(f) == 1 {
					name = f[0].lit
				}
				uses.names[name] = struct{}{}
			case unknown:
				return e.unsupported(pos, fmt.Sprintf("an account name mixes $%s with a string the prover does not track", e.strVars[vars[0]].name))
			case len(vars) > 1:
				return e.unsupported(pos, fmt.Sprintf("an account name built from more than one variable ($%s and $%s) is not supported", e.strVars[vars[0]].name, e.strVars[vars[1]].name))
			default:
				t, err := e.templateOf(pos, f, vars[0])
				if err != nil {
					return err
				}
				if k := t.key(); !seenTmpl[vars[0]][k] {
					seenTmpl[vars[0]][k] = true
					uses.tmpls[vars[0]] = append(uses.tmpls[vars[0]], t)
				}
			}
		}
		return nil
	}

	for pos, in := range e.instrs {
		var err error
		switch in := in.(type) {
		case ir.LoadStr:
			err = add(pos, in.Dest, form{{lit: in.Value, v: -1}})
		case ir.LoadVar:
			if _, isInt := in.Typ.(ir.VarInt); !isInt {
				if v, ok := e.strSlots[in.Index]; ok {
					err = add(pos, in.Dest, form{{v: v}})
				}
			}
		case ir.UnaryOp:
			switch in.Op.(type) {
			case ir.OpStrCopy:
				err = add(pos, in.Dest, regs[in.Arg]...)
			case ir.OpIntToString, ir.OpPortionToString:
				err = add(pos, in.Dest, form{{v: -1, unknown: true}})
			}
		case ir.BinaryOp:
			switch in.Op.(type) {
			case ir.OpAddString:
				for _, l := range regs[in.Left] {
					for _, r := range regs[in.Right] {
						if err = add(pos, in.Dest, concat(l, r)); err != nil {
							return nil, err
						}
					}
				}
			case ir.OpMonetaryToString:
				err = add(pos, in.Dest, form{{v: -1, unknown: true}})
			case ir.OpStrEq:
				if err = use(pos, in.Left); err == nil {
					err = use(pos, in.Right)
				}
				if err == nil {
					err = e.checkComparison(pos, regs[in.Left], regs[in.Right])
				}
			}
		case ir.AssertValidAccount:
			err = use(pos, in.Account)
		case ir.PullAccount:
			err = use(pos, in.Account)
		case ir.SendToAccount:
			if in.Account != nil {
				err = use(pos, *in.Account)
			}
		case ir.Save:
			err = use(pos, in.Account)
		case ir.FetchBalance:
			err = use(pos, in.Account)
		}
		if err != nil {
			return nil, err
		}
	}
	return uses, e.checkTemplates(uses)
}

// checkComparison rejects a comparison of a var-built string with a constant
// that is not an account name: the candidates only make a var equal to
// account names.
func (e *encoder) checkComparison(pos int, l, r []form) error {
	hasVar := func(fs []form) bool {
		for _, f := range fs {
			for _, p := range f {
				if p.v >= 0 && !p.unknown {
					return true
				}
			}
		}
		return false
	}
	badConst := func(fs []form) (string, bool) {
		for _, f := range fs {
			if len(f) == 0 {
				return "", true
			}
			if len(f) == 1 && f[0].v < 0 && !f[0].unknown && !funds.ValidateAccount(f[0].lit) {
				return f[0].lit, true
			}
		}
		return "", false
	}
	for _, sides := range [][2][]form{{l, r}, {r, l}} {
		if c, bad := badConst(sides[1]); bad && hasVar(sides[0]) {
			return e.unsupported(pos, fmt.Sprintf("a variable is compared with %q, which is not an account name", c))
		}
	}
	return nil
}

// templateOf splits a form with one var into `pre:$v:post`. The var must
// fill whole segments: then the name is valid exactly when the var's value
// is a valid list of segments, whatever the template.
func (e *encoder) templateOf(pos int, f form, v int) (tmpl, error) {
	var pre, post string
	before := true
	for _, p := range f {
		switch {
		case p.v >= 0:
			before = false
		case before:
			pre += p.lit
		default:
			post += p.lit
		}
	}
	name := e.strVars[v].name
	bad := func() (tmpl, error) {
		return tmpl{}, e.unsupported(pos, fmt.Sprintf("in the account name %q, $%s must stand for whole ':'-separated segments between valid ones", "@"+pre+"$"+name+post, name))
	}
	var t tmpl
	if pre != "" {
		if !strings.HasSuffix(pre, ":") || !funds.ValidateAccount(strings.TrimSuffix(pre, ":")) {
			return bad()
		}
		t.pre = strings.Split(strings.TrimSuffix(pre, ":"), ":")
	}
	if post != "" {
		if !strings.HasPrefix(post, ":") || !funds.ValidateAccount(strings.TrimPrefix(post, ":")) {
			return bad()
		}
		t.post = strings.Split(strings.TrimPrefix(post, ":"), ":")
	}
	return t, nil
}

func isPrefix(a, b []string) bool {
	if len(a) > len(b) {
		a, b = b, a
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

func isSuffix(a, b []string) bool {
	if len(a) > len(b) {
		a, b = b, a
	}
	for i := range a {
		if a[len(a)-1-i] != b[len(b)-1-i] {
			return false
		}
	}
	return true
}

// checkTemplates rejects the shapes the candidates do not cover. Two
// different interpolations must never build the same name: then names of
// different vars are equal only when the vars are (same template) or when an
// account var holds the whole name, and both cases have a candidate.
func (e *encoder) checkTemplates(uses *stringUses) error {
	type owned struct {
		t tmpl
		v int
	}
	var all []owned
	for v, ts := range uses.tmpls {
		identity, interp := false, false
		for _, t := range ts {
			if t.identity() {
				identity = true
			} else {
				interp = true
				all = append(all, owned{t, v})
			}
		}
		if identity && interp {
			return UnsupportedError{Index: -1, Reason: fmt.Sprintf("$%s is used both as an account name and inside one", e.strVars[v].name)}
		}
	}
	for i, a := range all {
		for _, b := range all[i+1:] {
			if a.t.key() == b.t.key() || !isPrefix(a.t.pre, b.t.pre) || !isSuffix(a.t.post, b.t.post) {
				continue
			}
			if a.v == b.v && len(a.t.pre)+len(a.t.post) != len(b.t.pre)+len(b.t.post) {
				continue // one var, different lengths: never the same name
			}
			return UnsupportedError{Index: -1, Reason: fmt.Sprintf("the account names %s and %s can be the same account for some values of $%s and $%s, which is not supported",
				strings.Replace(a.t.String(), "$", "$"+e.strVars[a.v].name, 1), strings.Replace(b.t.String(), "$", "$"+e.strVars[b.v].name, 1), e.strVars[a.v].name, e.strVars[b.v].name)}
		}
	}
	return nil
}

// LiteralAccounts lists the constant account names of a program: the ones
// that reach an account operand or a string comparison.
func LiteralAccounts(instrs []ir.Instr) []string {
	e := &encoder{instrs: instrs, strSlots: map[uint16]int{}}
	uses, err := e.scanStrings()
	if err != nil {
		return nil
	}
	return sortedStrings(uses.names)
}

const freshMark = "\x00"

type candBuilder struct {
	named    map[string]struct{}
	patterns [][]string
	taken    map[string]struct{} // segments that are not free to use as fresh
	fresh    map[string]struct{}
	next     int
}

func (b *candBuilder) freshSeg() string {
	for {
		s := fmt.Sprintf("fresh%d", b.next)
		b.next++
		if _, ok := b.taken[s]; !ok {
			b.fresh[s] = struct{}{}
			return s
		}
	}
}

func matches(pattern, segs []string) bool {
	if len(pattern) != len(segs) {
		return false
	}
	for i, p := range pattern {
		if p != "*" && p != segs[i] {
			return false
		}
	}
	return true
}

const maxShapes = 1 << 14

// shapes lists the values of a var that no named account explains, one per
// class: the var's value seen through every template of ts either is a
// spelled-out value (literal: every segment is a pattern literal) or has a
// fresh segment, and then only the patterns each template's name matches
// tell two values apart. A fresh shape is instantiated `copies` times with
// different fresh segments, so that as many vars can hold different values
// of one class.
func (b *candBuilder) shapes(ts []tmpl, copies int) ([]string, error) {
	longest := 0
	for _, p := range b.patterns {
		longest = max(longest, len(p))
	}
	var literal []string
	var freshShapes [][]string
	seen := map[string]bool{}
	for n := 1; n <= longest+1; n++ {
		lits := make([][]string, n)
		total := 1
		for i := range lits {
			set := map[string]struct{}{}
			for _, t := range ts {
				for _, p := range b.patterns {
					if len(p) == len(t.pre)+n+len(t.post) && p[len(t.pre)+i] != "*" {
						set[p[len(t.pre)+i]] = struct{}{}
					}
				}
			}
			lits[i] = append(sortedStrings(set), freshMark)
			total *= len(lits[i])
			if total > maxShapes {
				return nil, UnsupportedError{Index: -1, Reason: "the forall patterns give too many classes of account names for the script's variables"}
			}
		}
		x := make([]string, n)
		var walk func(i int)
		walk = func(i int) {
			if i < n {
				for _, s := range lits[i] {
					x[i] = s
					walk(i + 1)
				}
				return
			}
			hasFresh := false
			for _, s := range x {
				hasFresh = hasFresh || s == freshMark
			}
			var class strings.Builder
			for _, t := range ts {
				name := t.apply(x)
				if !hasFresh {
					if _, ok := b.named[strings.Join(name, ":")]; ok {
						return // a named account: it has its own candidate
					}
				}
				for _, p := range b.patterns {
					if matches(p, name) {
						class.WriteByte('1')
					} else {
						class.WriteByte('0')
					}
				}
				class.WriteByte('|')
			}
			if !hasFresh {
				literal = append(literal, strings.Join(x, ":"))
				return
			}
			if !seen[class.String()] {
				seen[class.String()] = true
				freshShapes = append(freshShapes, append([]string(nil), x...))
			}
		}
		walk(0)
	}
	out := literal
	for _, shape := range freshShapes {
		for range copies {
			segs := make([]string, len(shape))
			for i, s := range shape {
				if s == freshMark {
					s = b.freshSeg()
				}
				segs[i] = s
			}
			out = append(out, strings.Join(segs, ":"))
		}
	}
	return out, nil
}

// buildCandidates gives every string var its candidate values.
func (e *encoder) buildCandidates(uses *stringUses, opts Options) error {
	b := &candBuilder{named: map[string]struct{}{"world": {}}, taken: map[string]struct{}{}, fresh: map[string]struct{}{}}
	for n := range uses.names {
		if funds.ValidateAccount(n) {
			b.named[n] = struct{}{}
		}
	}
	for _, n := range opts.Accounts {
		if funds.ValidateAccount(n) {
			b.named[n] = struct{}{}
		}
	}
	for _, p := range opts.Patterns {
		b.patterns = append(b.patterns, p)
		for _, s := range p {
			b.taken[s] = struct{}{}
		}
	}
	for n := range b.named {
		for _, s := range strings.Split(n, ":") {
			b.taken[s] = struct{}{}
		}
	}

	// every interpolation template, and the vars by how they are used
	var interp []tmpl
	seen := map[string]bool{}
	var interpVars, accountLike []int
	for v, ts := range uses.tmpls {
		isInterp := false
		for _, t := range ts {
			if t.identity() {
				continue
			}
			isInterp = true
			for _, s := range append(append([]string{}, t.pre...), t.post...) {
				b.taken[s] = struct{}{}
			}
			if !seen[t.key()] {
				seen[t.key()] = true
				interp = append(interp, t)
			}
		}
		switch {
		case isInterp:
			interpVars = append(interpVars, v)
		case len(ts) != 0 || e.strVars[v].typ == typecheck.TypeAccount:
			accountLike = append(accountLike, v)
		}
	}
	named := sortedStrings(b.named)

	// the values of an interpolated var: the ones that spell a named account
	// through some template, then one per class of the others
	var pool []string
	inPool := map[string]bool{}
	addPool := func(s string) {
		if !inPool[s] {
			inPool[s] = true
			pool = append(pool, s)
		}
	}
	if len(interpVars) != 0 {
		for _, t := range interp {
			for _, n := range named {
				segs := strings.Split(n, ":")
				mid := len(segs) - len(t.pre) - len(t.post)
				if mid >= 1 && isPrefix(t.pre, segs[:len(t.pre)]) && isSuffix(t.post, segs[len(segs)-len(t.post):]) {
					addPool(strings.Join(segs[len(t.pre):len(t.pre)+mid], ":"))
				}
			}
		}
		shapes, err := b.shapes(interp, len(interpVars))
		if err != nil {
			return err
		}
		for _, s := range shapes {
			addPool(s)
		}
	}

	// the values of a var that is an account name: the named accounts, one
	// per class of the others, and every name an interpolation can build, so
	// that the var can be that very account
	var accounts []string
	if len(accountLike) != 0 {
		inAccounts := map[string]bool{}
		addAccount := func(s string) {
			if !inAccounts[s] {
				inAccounts[s] = true
				accounts = append(accounts, s)
			}
		}
		for _, n := range named {
			addAccount(n)
		}
		shapes, err := b.shapes([]tmpl{{}}, len(accountLike))
		if err != nil {
			return err
		}
		for _, s := range shapes {
			addAccount(s)
		}
		for _, x := range pool {
			for _, t := range interp {
				addAccount(strings.Join(t.apply(strings.Split(x, ":")), ":"))
			}
		}
	}

	interpSet := map[int]bool{}
	for _, v := range interpVars {
		interpSet[v] = true
	}
	accountSet := map[int]bool{}
	for _, v := range accountLike {
		accountSet[v] = true
	}
	for v, sv := range e.strVars {
		switch {
		case interpSet[v]:
			sv.cands = append([]string(nil), pool...)
		case accountSet[v]:
			sv.cands = append([]string(nil), accounts...)
		}
		if sv.typ != typecheck.TypeAccount {
			// any string: one value that is not a list of segments stands
			// for all of them, since only assert_valid_account inspects it
			sv.cands = append(sv.cands, "")
		}
		for _, extra := range opts.Candidates[sv.name] {
			if !slices.Contains(sv.cands, extra) {
				sv.cands = append(sv.cands, extra)
			}
		}
		if len(sv.cands) > e.maxAlts {
			return UnsupportedError{Index: -1, Reason: fmt.Sprintf("$%s has %d candidate values, more than %d (raise --max-alternatives)", sv.name, len(sv.cands), e.maxAlts)}
		}
	}
	e.freshSegs = b.fresh
	return nil
}
