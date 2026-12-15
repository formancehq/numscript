// Package prove checks properties of an IR program for every initial balance:
// the program is encoded into SMT, each property's negation is asserted, and
// a model (if any) is replayed on the real VM before being reported as a
// counterexample.
package prove

import (
	"context"
	"fmt"
	"math/big"
	"sort"
	"strings"
	"time"

	"github.com/formancehq/numscript/internal/ir"
	"github.com/formancehq/numscript/internal/prove/encode"
	"github.com/formancehq/numscript/internal/prove/prop"
	"github.com/formancehq/numscript/internal/prove/smt"
)

type Options struct {
	Solver smt.Solver
	// MaxAlternatives bounds the candidate values of an account or string
	// variable (0 for encode.DefaultMaxAlternatives). Above it a script is
	// unsupported, never checked on fewer values.
	MaxAlternatives int
}

// PropertyError is a property that does not parse or typecheck.
type PropertyError struct {
	Property prop.Property
	Errors   []prop.Error
}

func (e PropertyError) Error() string {
	msgs := make([]string, len(e.Errors))
	for i, err := range e.Errors {
		msgs[i] = err.Error()
	}
	return fmt.Sprintf("property %q: %s", e.Property.Name, strings.Join(msgs, "; "))
}

// Check encodes the script once and checks every property against it. A
// property holds when it is true for every initial balance and every value
// of the script's variables.
func Check(ctx context.Context, s Script, props []prop.Property, opts Options) (*Report, error) {
	names, patterns := spelled(props)
	p, err := encode.EncodeWith(s.Instrs, encode.Options{Vars: s.Vars, Accounts: names, Patterns: patterns, MaxAlternatives: opts.MaxAlternatives})
	if err != nil {
		return nil, err
	}
	known := prop.Known{Accounts: map[string]struct{}{}, Assets: map[string]struct{}{}}
	knownVars(p, &known)
	universe := p.Accounts
	for _, a := range p.Accounts {
		known.Accounts[a] = struct{}{}
	}
	if len(p.StrVars) != 0 {
		// a variable can be any account, so a property may name any; and the
		// accounts it names are instances of a forall like the touched ones
		known.Accounts = nil
		universe = sortedUnion(p.Accounts, names)
	}
	for _, a := range p.Assets {
		known.Assets[a] = struct{}{}
	}

	var extraKeys []encode.Key
	var extraMoves []encode.MoveKey
	declared := make([]prop.Expr, len(props))
	expandedProps := make([]prop.Property, len(props))
	for i, pr := range props {
		if pr.Kind != prop.KindProp {
			return nil, PropertyError{Property: pr, Errors: []prop.Error{{Range: pr.Range, Msg: pr.Kind.String() + " is about every script: check it with prove-system"}}}
		}
		bound := prop.BindVars(pr.Formula, isAccountVar(known))
		if errs := prop.CheckComparedAccounts(bound, known); len(errs) != 0 {
			return nil, PropertyError{Property: pr, Errors: errs}
		}
		expanded, generics, errs := prop.Expand(bound, universe)
		if len(errs) != 0 {
			return nil, PropertyError{Property: pr, Errors: errs}
		}
		for _, g := range generics {
			if known.Accounts != nil {
				known.Accounts[g] = struct{}{}
			}
		}
		if errs := prop.CheckKind(pr, expanded); len(errs) != 0 {
			return nil, PropertyError{Property: pr, Errors: errs}
		}
		if errs := prop.Typecheck(expanded, known); len(errs) != 0 {
			return nil, PropertyError{Property: pr, Errors: errs}
		}
		declared[i] = pr.Formula
		pr.Formula = expanded
		expandedProps[i] = pr
		for _, atom := range prop.Atoms(pr.Formula) {
			for _, a := range atomInstances(p, atom) {
				switch a.Kind {
				case prop.Var:
				case prop.Moved:
					extraMoves = append(extraMoves, encode.MoveKey{From: a.Account, To: a.Account2, Asset: a.Asset})
				default:
					extraKeys = append(extraKeys, encode.Key{Account: a.Account, Asset: a.Asset})
				}
			}
		}
	}
	p.AddKeys(extraKeys, extraMoves)

	report := &Report{Problem: p}
	for i, pr := range expandedProps {
		res := checkOne(ctx, s.Instrs, p, pr, opts.Solver)
		res.Declared = declared[i]
		report.Results = append(report.Results, res)
	}
	return report, nil
}

// premise is what a property assumes: A for A => B, and for a conjunction of
// implications (an expanded forall) the disjunction of their premises. It is
// nil when the property assumes nothing.
func premise(e prop.Expr) []prop.Expr {
	b, ok := e.(*prop.Binary)
	if !ok {
		return nil
	}
	switch b.Op {
	case prop.Implies:
		return []prop.Expr{b.L}
	case prop.And:
		l, r := premise(b.L), premise(b.R)
		if l == nil || r == nil {
			return nil
		}
		return append(l, r...)
	}
	return nil
}

// vacuous says whether a valid property holds only because no run satisfies
// its premise.
func vacuous(ctx context.Context, p *encode.Problem, pr prop.Property, solver smt.Solver) bool {
	ps := premise(pr.Formula)
	if ps == nil {
		return false
	}
	terms := make([]smt.Term, len(ps))
	for i, e := range ps {
		terms[i] = lower(p, e)
	}
	res, err := solver.CheckSat(ctx, p.Text()+"(assert "+smt.Print(smt.Or(terms...))+")\n", nil)
	return err == nil && res.Status == smt.Unsat
}

func resolver(p *encode.Problem) func(prop.Atom) smt.Term {
	return overAccounts(p, func(a prop.Atom) smt.Term {
		k := encode.Key{Account: a.Account, Asset: a.Asset}
		switch a.Kind {
		case prop.Var:
			t, ok := p.Var(a.Var)
			if !ok {
				panic("resolver: $" + a.Var + " is not a variable of the script")
			}
			return t
		case prop.Before:
			return p.Before[k]
		case prop.After:
			return p.After[k]
		case prop.Sent:
			return p.Sent[k]
		case prop.Received:
			return p.Received[k]
		case prop.Moved:
			return p.Moved[encode.MoveKey{From: a.Account, To: a.Account2, Asset: a.Asset}]
		}
		panic("unknown atom kind")
	})
}

// Problem returns the SMT-LIB2 text of a property's problem: the model, the
// property, and the assertion of its negation.
func Problem(p *encode.Problem, pr prop.Property) string {
	property := lower(p, pr.Formula)
	var sb strings.Builder
	sb.WriteString(p.Text())
	sb.WriteString("\n; property ")
	sb.WriteString(pr.Name)
	sb.WriteString(": ")
	sb.WriteString(prop.Dump(pr.Formula))
	sb.WriteString("\n(define-fun property () Bool ")
	sb.WriteString(smt.Print(property))
	sb.WriteString(")\n(assert (not property))\n")
	return sb.String()
}

func checkOne(ctx context.Context, instrs []ir.Instr, p *encode.Problem, pr prop.Property, solver smt.Solver) (result Result) {
	start := time.Now()
	result = Result{Property: pr, SMT: Problem(p, pr), Problem: p}
	defer func() { result.Duration = time.Since(start) }()

	res, err := solver.CheckSat(ctx, result.SMT, append(p.InputNames(), p.OutputNames()...))
	if err != nil {
		result.Status, result.Err = SolverError, err
		return result
	}
	switch res.Status {
	case smt.Unsat:
		result.Status = Valid
		result.Vacuous = vacuous(ctx, p, pr, solver)
		return result
	case smt.Unknown:
		result.Status = Unknown
		return result
	}

	before, vars, model, err := p.OutcomeFromValues(res.Values)
	if err != nil {
		result.Status, result.Err = SolverError, err
		return result
	}
	result.Before, result.Vars, result.Model = before, vars, model
	replay, err := encode.Replay(ctx, instrs, p.VMVars(vars), before, p.Keys, p.MoveKeys)
	if err != nil {
		result.Status, result.Err = ToolBug, err
		return result
	}
	result.Replay = replay
	result.Diffs = encode.Compare(model, replay)
	result.Replayed = holds(pr.Formula, before, vars, replay)
	if len(result.Diffs) != 0 || result.Replayed {
		result.Status = ToolBug
		return result
	}
	result.Status = Counterexample
	return result
}

// lookup evaluates run atoms on concrete initial balances, var values and a
// run outcome (missing values are 0). The atoms name no account variable:
// prop.BindAccounts replaces them first.
func lookup(before map[encode.Key]*big.Int, vars encode.VarValues, out encode.Outcome) func(prop.Atom) *big.Int {
	orZero := func(v *big.Int) *big.Int {
		if v == nil {
			return new(big.Int)
		}
		return v
	}
	return func(a prop.Atom) *big.Int {
		k := encode.Key{Account: a.Account, Asset: a.Asset}
		switch a.Kind {
		case prop.Var:
			return orZero(vars.Ints[a.Var])
		case prop.Before:
			return orZero(before[k])
		case prop.After:
			if v, ok := out.After[k]; ok {
				return v
			}
			return orZero(before[k])
		case prop.Sent:
			return orZero(out.Sent[k])
		case prop.Received:
			return orZero(out.Received[k])
		case prop.Moved:
			return orZero(out.Moved[encode.MoveKey{From: a.Account, To: a.Account2, Asset: a.Asset}])
		}
		panic("unknown atom kind")
	}
}

// AtomValues lists every atom of the property with its value on the
// counterexample, in source order of first appearance.
func (r Result) AtomValues() []AtomValue {
	look := lookup(r.Before, r.Vars, r.Replay)
	atoms := prop.Atoms(prop.BindAccounts(r.Property.Formula, r.Vars.Strs))
	out := make([]AtomValue, len(atoms))
	for i, a := range atoms {
		out[i] = AtomValue{Atom: a, Value: look(a)}
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].Atom.String() < out[j].Atom.String() })
	return out
}

type AtomValue struct {
	Atom  prop.Atom
	Value *big.Int
}

func sortedUnion(a, b []string) []string {
	set := map[string]struct{}{}
	for _, x := range a {
		set[x] = struct{}{}
	}
	for _, x := range b {
		set[x] = struct{}{}
	}
	return sortedSet(set)
}
