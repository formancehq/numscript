package prop

import (
	"fmt"
	"sort"
	"strings"

	"github.com/formancehq/numscript/internal/parser"
)

// Pattern is the domain of a forall: every account (`accounts`), or the
// accounts whose ':'-separated segments match Segments, where a "*" segment
// matches exactly one segment.
type Pattern struct {
	All      bool
	Segments []string
}

func ParsePattern(text string) Pattern {
	return Pattern{Segments: strings.Split(text, ":")}
}

func (p Pattern) String() string {
	if p.All {
		return "accounts"
	}
	return "@" + strings.Join(p.Segments, ":")
}

func (p Pattern) hasWildcard() bool {
	if p.All {
		return true
	}
	for _, s := range p.Segments {
		if s == "*" {
			return true
		}
	}
	return false
}

// Matches says whether a concrete account (a bare name) is in the domain.
func (p Pattern) Matches(account string) bool {
	if p.All {
		return true
	}
	segs := strings.Split(account, ":")
	if len(segs) != len(p.Segments) {
		return false
	}
	for i, s := range p.Segments {
		if s != "*" && s != segs[i] {
			return false
		}
	}
	return true
}

// GenericAccount names the account that stands for every matching account
// the scripts never name. No real account can have this name (it contains
// '*' or '<'), so it is distinct from every known account. It is "" for a
// pattern without a wildcard, whose domain is the one account it spells.
func (p Pattern) GenericAccount() string {
	if p.All {
		return "<any>"
	}
	if !p.hasWildcard() {
		return ""
	}
	return strings.Join(p.Segments, ":")
}

// IsGenericAccount says whether an account name is a generic account.
func IsGenericAccount(account string) bool {
	return strings.ContainsAny(account, "*<")
}

// Expand eliminates the quantifier of a formula over a finite universe of
// accounts, the accounts the scripts name.
//
// `forall @x in P: body` becomes the conjunction of body[x := a] for each
// universe account a matching P, plus body[x := g] for the generic account g
// of P. Every account outside the universe is untouched by every run, so
// they all behave like g; and because the forall is at the top of the
// formula, refuting the expansion refutes the forall (g is its witness) and
// the expansion holding means the forall holds. As a hypothesis (an
// invariant assumed on a state) the expansion is a set of instances of the
// forall, so assuming it is sound.
//
// A forall below the top of the formula would flip polarity under not, =>
// or <=> and is rejected. Account comparisons are folded to constants.
// Expand also returns the generic accounts it introduced.
func Expand(e Expr, universe []string) (Expr, []string, []Error) {
	var errs []Error
	checkNoForall(e, true, &errs)
	if len(errs) != 0 {
		return nil, nil, errs
	}
	f, ok := e.(*Forall)
	if !ok {
		return subst(e, "", ""), nil, nil
	}

	accounts := append([]string(nil), universe...)
	sort.Strings(accounts)
	var instances []string
	for _, a := range accounts {
		if f.Pattern.Matches(a) {
			instances = append(instances, a)
		}
	}
	var generics []string
	if g := f.Pattern.GenericAccount(); g != "" {
		instances = append(instances, g)
		generics = append(generics, g)
	}
	if len(instances) == 0 {
		return nil, nil, []Error{{Range: f.Range, Msg: fmt.Sprintf("%s matches no account the scripts name", f.Pattern)}}
	}

	var out Expr
	for _, a := range instances {
		inst := subst(f.Body, f.Var, a)
		if out == nil {
			out = inst
			continue
		}
		out = &Binary{Range: f.Range, Op: And, L: out, R: inst}
	}
	return out, generics, nil
}

func checkNoForall(e Expr, top bool, errs *[]Error) {
	switch e := e.(type) {
	case *Forall:
		if !top {
			*errs = append(*errs, Error{Range: e.Range, Msg: "forall is only allowed at the top of a formula, once"})
			return
		}
		checkNoForall(e.Body, false, errs)
	case *Unary:
		checkNoForall(e.X, false, errs)
	case *Binary:
		checkNoForall(e.L, false, errs)
		checkNoForall(e.R, false, errs)
	case *MinMax:
		for _, a := range e.Args {
			checkNoForall(a, false, errs)
		}
	}
}

// subst replaces the bound account v by a, and folds account comparisons.
// With v == "" it only folds.
func subst(e Expr, v, a string) Expr {
	return rename(e, func(n string) string {
		if v != "" && n == v {
			return a
		}
		return n
	})
}

// BindAccounts replaces each account variable by its value (a bare account
// name), which lets the account comparisons fold: the formula on one
// concrete run.
func BindAccounts(e Expr, values map[string]string) Expr {
	return rename(e, func(n string) string {
		if v, ok := IsVarAccount(n); ok {
			if value, ok := values[v]; ok {
				return value
			}
		}
		return n
	})
}

// BindVars resolves what the parser cannot know: `$a == $b` between two
// account variables compares accounts, not integers.
func BindVars(e Expr, isAccount func(name string) bool) Expr {
	switch e := e.(type) {
	case *Unary:
		return &Unary{Range: e.Range, Op: e.Op, X: BindVars(e.X, isAccount)}
	case *Binary:
		if e.Op == Eq || e.Op == Ne {
			l, lok := e.L.(*AtomExpr)
			r, rok := e.R.(*AtomExpr)
			if lok && rok && l.Atom.Kind == Var && r.Atom.Kind == Var && isAccount(l.Atom.Var) && isAccount(r.Atom.Var) {
				return &AccountCmp{Range: e.Range, L: "$" + l.Atom.Var, R: "$" + r.Atom.Var, Eq: e.Op == Eq}
			}
		}
		return &Binary{Range: e.Range, Op: e.Op, L: BindVars(e.L, isAccount), R: BindVars(e.R, isAccount)}
	case *MinMax:
		args := make([]Expr, len(e.Args))
		for i, x := range e.Args {
			args[i] = BindVars(x, isAccount)
		}
		return &MinMax{Range: e.Range, IsMax: e.IsMax, Args: args}
	case *Forall:
		return &Forall{Range: e.Range, Var: e.Var, Pattern: e.Pattern, Body: BindVars(e.Body, isAccount)}
	}
	return e
}

// Names lists what a formula spells out: its account names (the bound
// account of a forall and account variables excluded) and the pattern of its
// forall, if any.
func Names(e Expr) (accounts []string, patterns []Pattern) {
	set := map[string]struct{}{}
	var walk func(e Expr, bound string)
	walk = func(e Expr, bound string) {
		add := func(n string) {
			if _, isVar := IsVarAccount(n); !isVar && n != bound && n != "" {
				set[n] = struct{}{}
			}
		}
		switch e := e.(type) {
		case *AtomExpr:
			if e.Atom.Kind != Var {
				add(e.Atom.Account)
				add(e.Atom.Account2)
			}
		case *Delta:
			add(e.Account)
		case *AccountCmp:
			add(e.L)
			add(e.R)
		case *Unary:
			walk(e.X, bound)
		case *Binary:
			walk(e.L, bound)
			walk(e.R, bound)
		case *MinMax:
			for _, a := range e.Args {
				walk(a, bound)
			}
		case *Forall:
			if e.Pattern.hasWildcard() {
				if !e.Pattern.All {
					patterns = append(patterns, e.Pattern)
				}
			} else {
				add(e.Pattern.String()[1:])
			}
			walk(e.Body, e.Var)
		}
	}
	walk(e, "")
	for n := range set {
		accounts = append(accounts, n)
	}
	sort.Strings(accounts)
	return accounts, patterns
}

// rename maps every account of a formula and folds the comparisons of two
// account names.
func rename(e Expr, name func(string) string) Expr {
	switch e := e.(type) {
	case *AtomExpr:
		atom := e.Atom
		atom.Account = name(atom.Account)
		if atom.Kind == Moved {
			atom.Account2 = name(atom.Account2)
		}
		return &AtomExpr{Range: e.Range, Atom: atom}
	case *Delta:
		return &Delta{Range: e.Range, Account: name(e.Account), Asset: e.Asset}
	case *AccountCmp:
		l, r := name(e.L), name(e.R)
		_, lvar := IsVarAccount(l)
		_, rvar := IsVarAccount(r)
		if (lvar || rvar) && l != r {
			return &AccountCmp{Range: e.Range, L: l, R: r, Eq: e.Eq}
		}
		return &BoolLit{Range: e.Range, Value: (l == r) == e.Eq}
	case *Unary:
		return &Unary{Range: e.Range, Op: e.Op, X: rename(e.X, name)}
	case *Binary:
		return &Binary{Range: e.Range, Op: e.Op, L: rename(e.L, name), R: rename(e.R, name)}
	case *MinMax:
		args := make([]Expr, len(e.Args))
		for i, x := range e.Args {
			args[i] = rename(x, name)
		}
		return &MinMax{Range: e.Range, IsMax: e.IsMax, Args: args}
	}
	return e
}

// CheckKind reports atoms the property's kind does not allow, on an expanded
// formula: an invariant talks about one state (bal only), a run property
// about one run (no bal), and only a property about one script (a prop, or a
// step scoped to a script) may name its variables.
func CheckKind(pr Property, e Expr) []Error {
	kind := pr.Kind
	var errs []Error
	varAllowed := func(rng parser.Range, v string) bool {
		switch {
		case kind == KindInv:
			errs = append(errs, Error{Range: rng, Msg: fmt.Sprintf("an invariant is about one ledger state, which has no variables: it cannot name $%s", v)})
			return false
		case kind == KindStep && pr.Script == "":
			errs = append(errs, Error{Range: rng, Msg: fmt.Sprintf("this step is about every script: to name $%s, scope it to one script with 'step %s on <script>: ...'", v, pr.Name)})
			return false
		}
		return true
	}
	var walk func(Expr)
	walk = func(e Expr) {
		switch e := e.(type) {
		case *AtomExpr:
			if e.Atom.Kind == Var {
				varAllowed(e.Range, e.Atom.Var)
				return
			}
			for _, account := range []string{e.Atom.Account, e.Atom.Account2} {
				if v, ok := IsVarAccount(account); ok && !varAllowed(e.Range, v) {
					return
				}
			}
			if kind == KindInv && e.Atom.Kind != Bal {
				errs = append(errs, Error{Range: e.Range, Msg: fmt.Sprintf("an invariant is about one ledger state: use bal(@%s, %s), not %s()", e.Atom.Account, e.Atom.Asset, e.Atom.Kind)})
			}
			if kind != KindInv && e.Atom.Kind == Bal {
				errs = append(errs, Error{Range: e.Range, Msg: "bal() is for invariants (inv); about a run, use before() or after()"})
			}
		case *AccountCmp:
			for _, account := range []string{e.L, e.R} {
				if v, ok := IsVarAccount(account); ok && !varAllowed(e.Range, v) {
					return
				}
			}
		case *Delta:
			if v, ok := IsVarAccount(e.Account); ok && !varAllowed(e.Range, v) {
				return
			}
			if kind == KindInv {
				errs = append(errs, Error{Range: e.Range, Msg: "an invariant is about one ledger state: delta() needs a run"})
			}
		case *Success, *Fails:
			if kind == KindInv {
				errs = append(errs, Error{Range: e.GetRange(), Msg: "an invariant is about one ledger state: success and fails need a run"})
			}
		case *Unary:
			walk(e.X)
		case *Binary:
			walk(e.L)
			walk(e.R)
		case *MinMax:
			for _, a := range e.Args {
				walk(a)
			}
		}
	}
	walk(e)
	return errs
}
