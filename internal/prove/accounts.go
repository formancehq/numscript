package prove

import (
	"math/big"

	"github.com/formancehq/numscript/internal/prove/encode"
	"github.com/formancehq/numscript/internal/prove/prop"
	"github.com/formancehq/numscript/internal/prove/smt"
	"github.com/formancehq/numscript/internal/typecheck"
)

// A property may name an account variable of the script wherever an account
// goes. In the model the variable is one of its candidate values, so an atom
// over it is the atom of whichever candidate holds.

type choice struct {
	account string
	when    smt.Term
}

// choices lists the accounts an account of a formula can be: itself, or the
// candidates of the account variable it names.
func choices(p *encode.Problem, account string) []choice {
	name, ok := prop.IsVarAccount(account)
	if !ok {
		return []choice{{account, smt.Bool(true)}}
	}
	v, ok := p.StrVar(name)
	if !ok {
		panic("prove: $" + name + " is not an account variable of the script")
	}
	out := make([]choice, len(v.Candidates))
	for i, c := range v.Candidates {
		out[i] = choice{c, p.Choice(name, i)}
	}
	return out
}

// atomInstances lists the atoms an atom stands for: one per candidate of
// each account variable it names.
func atomInstances(p *encode.Problem, a prop.Atom) []prop.Atom {
	if a.Kind == prop.Var {
		return []prop.Atom{a}
	}
	var out []prop.Atom
	for _, c := range choices(p, a.Account) {
		inst := a
		inst.Account = c.account
		if a.Kind != prop.Moved {
			out = append(out, inst)
			continue
		}
		for _, c2 := range choices(p, a.Account2) {
			inst.Account2 = c2.account
			out = append(out, inst)
		}
	}
	return out
}

// overAccounts lowers an atom that may name account variables, given how to
// lower one that names none: an ite chain over the candidates. Exactly one
// candidate holds, so the last needs no guard.
func overAccounts(p *encode.Problem, concrete func(prop.Atom) smt.Term) func(prop.Atom) smt.Term {
	var resolve func(a prop.Atom) smt.Term
	chain := func(cs []choice, at func(account string) smt.Term) smt.Term {
		t := at(cs[len(cs)-1].account)
		for i := len(cs) - 2; i >= 0; i-- {
			t = smt.Ite(cs[i].when, at(cs[i].account), t)
		}
		return t
	}
	resolve = func(a prop.Atom) smt.Term {
		if a.Kind == prop.Var {
			return concrete(a)
		}
		if _, ok := prop.IsVarAccount(a.Account); ok {
			return chain(choices(p, a.Account), func(account string) smt.Term {
				inst := a
				inst.Account = account
				return resolve(inst)
			})
		}
		if _, ok := prop.IsVarAccount(a.Account2); ok && a.Kind == prop.Moved {
			return chain(choices(p, a.Account2), func(account string) smt.Term {
				inst := a
				inst.Account2 = account
				return resolve(inst)
			})
		}
		return concrete(a)
	}
	return resolve
}

// sameAccount lowers the comparison of two accounts, either of which may be
// an account variable.
func sameAccount(p *encode.Problem) func(l, r string) smt.Term {
	return func(l, r string) smt.Term {
		if l == r {
			return smt.Bool(true)
		}
		var same []smt.Term
		for _, a := range choices(p, l) {
			for _, b := range choices(p, r) {
				if a.account == b.account {
					same = append(same, smt.And(a.when, b.when))
				}
			}
		}
		return smt.Or(same...)
	}
}

// lower builds the Bool term of a run property on a script's model.
func lower(p *encode.Problem, e prop.Expr) smt.Term {
	return prop.LowerWith(e, resolver(p), sameAccount(p), p.Success)
}

// holds evaluates a run property on one concrete run.
func holds(e prop.Expr, before map[encode.Key]*big.Int, vars encode.VarValues, out encode.Outcome) bool {
	return prop.Eval(prop.BindAccounts(e, vars.Strs), lookup(before, vars, out), out.Success)
}

// knownVars lists the variables of a script a property may name: the number
// ones as integers, the account ones as accounts.
func knownVars(p *encode.Problem, known *prop.Known) {
	known.Vars = map[string]struct{}{}
	known.AccountVars = map[string]struct{}{}
	if p == nil {
		return
	}
	for _, v := range p.VarNames() {
		known.Vars[v] = struct{}{}
	}
	for _, v := range p.StrVars {
		if v.Type == typecheck.TypeAccount {
			known.AccountVars[v.Name] = struct{}{}
		}
	}
}

// spelled collects the account names and the forall patterns the properties
// spell out. They shape the candidate values of account and string vars.
func spelled(props []prop.Property) (accounts []string, patterns [][]string) {
	seen := map[string]bool{}
	for _, pr := range props {
		names, pats := prop.Names(pr.Formula)
		for _, n := range names {
			if !seen[n] {
				seen[n] = true
				accounts = append(accounts, n)
			}
		}
		for _, pat := range pats {
			patterns = append(patterns, pat.Segments)
		}
	}
	return accounts, patterns
}

func isAccountVar(known prop.Known) func(string) bool {
	return func(name string) bool {
		_, ok := known.AccountVars[name]
		return ok
	}
}
