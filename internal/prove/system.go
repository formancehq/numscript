package prove

import (
	"context"
	"fmt"
	"math/big"
	"sort"
	"strings"
	"time"

	"github.com/formancehq/numscript/internal/compiler"
	"github.com/formancehq/numscript/internal/ir"
	"github.com/formancehq/numscript/internal/prove/encode"
	"github.com/formancehq/numscript/internal/prove/prop"
	"github.com/formancehq/numscript/internal/prove/smt"
)

// A system is a closed set of scripts: the only transactions the ledger ever
// runs, starting from the ledger where every balance is 0. Under that
// assumption CheckSystem proves properties of every reachable ledger state.
//
// An invariant (`inv`) is a formula over one state, written with bal(). It is
// proved by induction:
//
//	base:  it holds when every balance is 0
//	step:  for every script, from every state satisfying all the invariants,
//	       it holds after the run
//
// The invariants are proved together: the step assumes all of them, so a set
// of invariants can be inductive when none of them is on its own. A failed
// run applies nothing, so only successful runs can break an invariant.
//
// A step property (`step`) is a run property checked for every script from
// every state satisfying the invariants. It is sound when every invariant is
// proved: then those states include every reachable one. A step scoped to
// one script (`step name on <script>:`) is checked for that script only, and
// may name its variables.
//
// Script variables are free inputs: every run of a script is checked for
// every value of its variables, as for every initial balance.
//
// A refuted induction step is not a bug report: the state it starts from
// satisfies the invariants but may not be reachable. Either the script does
// break the invariant, or the invariants are too weak to exclude that state.

// Script is a program to check: its IR and the layout of its variables
// (compiler.VarsEncoder.Layout, or encode.IRVars for IR input).
type Script struct {
	Name   string
	Instrs []ir.Instr
	Vars   []compiler.VarLayout
}

// ScriptResult is one check of one property against one script.
type ScriptResult struct {
	Script string
	Result
	// Outcome describes the model's run on a counterexample.
	Outcome string
}

type InvariantReport struct {
	Property prop.Property
	// Expanded is the quantifier-free formula, over bal().
	Expanded  prop.Expr
	BaseHolds bool
	// Preserved has one check per script, in script order.
	Preserved []ScriptResult
}

// ChecksPass says whether the invariant holds in the initial state and every
// script preserves it, assuming every invariant. It is proved only when the
// checks of every invariant pass (SystemReport.InvariantsProved).
func (r InvariantReport) ChecksPass() bool {
	if !r.BaseHolds {
		return false
	}
	for _, p := range r.Preserved {
		if p.Status != Valid {
			return false
		}
	}
	return true
}

type StepReport struct {
	Property prop.Property
	Expanded prop.Expr
	// Results has one check per script in script order, or the one check of
	// the script the step is scoped to.
	Results []ScriptResult
}

type SystemReport struct {
	Scripts []string
	// Problems are the scripts' models, in script order.
	Problems   []*encode.Problem
	Accounts   []string
	Assets     []string
	Invariants []InvariantReport
	Steps      []StepReport
}

// InvariantsProved says whether every invariant is proved, which is what
// makes the step properties sound.
func (r *SystemReport) InvariantsProved() bool {
	for _, inv := range r.Invariants {
		if !inv.ChecksPass() {
			return false
		}
	}
	return true
}

// ExitCode: 0 everything proved, 1 an invariant is not proved or a step
// property has a counterexample, 2 only unknowns otherwise, 3 a tool or
// solver problem.
func (r *SystemReport) ExitCode() int {
	code := 0
	raise := func(c int) {
		if c > code {
			code = c
		}
	}
	visit := func(res Result) {
		switch res.Status {
		case Counterexample:
			raise(1)
		case Unknown:
			raise(2)
		case ToolBug, SolverError:
			raise(3)
		}
	}
	for _, inv := range r.Invariants {
		if !inv.BaseHolds {
			raise(1)
		}
		for _, p := range inv.Preserved {
			visit(p.Result)
		}
	}
	for _, st := range r.Steps {
		for _, res := range st.Results {
			visit(res.Result)
		}
	}
	return code
}

type systemProp struct {
	prop.Property
	expanded prop.Expr
	// scoped is the model of the script a step is scoped to, nil otherwise.
	scoped *encode.Problem
}

func CheckSystem(ctx context.Context, scripts []Script, props []prop.Property, opts Options) (*SystemReport, error) {
	// The candidate values of a script's account and string vars depend on
	// every account the system spells out: the spec's and every script's.
	names, patterns := spelled(props)
	for _, s := range scripts {
		names = sortedUnion(names, encode.LiteralAccounts(s.Instrs))
	}
	problems := make([]*encode.Problem, len(scripts))
	accounts := map[string]struct{}{}
	assets := map[string]struct{}{}
	hasStrVars := false
	for i, s := range scripts {
		p, err := encode.EncodeWith(s.Instrs, encode.Options{Vars: s.Vars, Accounts: names, Patterns: patterns, MaxAlternatives: opts.MaxAlternatives})
		if err != nil {
			return nil, fmt.Errorf("%s: %w", s.Name, err)
		}
		problems[i] = p
		hasStrVars = hasStrVars || len(p.StrVars) != 0
		for _, a := range p.Accounts {
			accounts[a] = struct{}{}
		}
		for _, a := range p.Assets {
			assets[a] = struct{}{}
		}
	}

	known := prop.Known{Accounts: map[string]struct{}{}, Assets: assets}
	for a := range accounts {
		known.Accounts[a] = struct{}{}
	}
	if hasStrVars {
		// a variable can be any account, so the spec may name any; and the
		// accounts it names are instances of a forall like the touched ones
		known.Accounts = nil
		for _, n := range names {
			accounts[n] = struct{}{}
		}
	}
	universe := sortedSet(accounts)
	scriptIndex := map[string]int{}
	for i, s := range scripts {
		scriptIndex[s.Name] = i
	}
	var invs, steps []systemProp
	for _, pr := range props {
		if pr.Kind == prop.KindProp {
			return nil, PropertyError{Property: pr, Errors: []prop.Error{{Range: pr.Range, Msg: "a system takes 'inv' and 'step' declarations; 'prop' is for one script (use prove)"}}}
		}
		knownVars(nil, &known)
		var scoped *encode.Problem
		if pr.Script != "" {
			i, ok := scriptIndex[pr.Script]
			if !ok {
				names := make([]string, len(scripts))
				for j, s := range scripts {
					names[j] = s.Name
				}
				return nil, PropertyError{Property: pr, Errors: []prop.Error{{Range: pr.Range, Msg: fmt.Sprintf("no script is named %q (scripts: %s)", pr.Script, strings.Join(names, ", "))}}}
			}
			scoped = problems[i]
			knownVars(scoped, &known)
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
		sp := systemProp{Property: pr, expanded: expanded, scoped: scoped}
		if pr.Kind == prop.KindInv {
			invs = append(invs, sp)
		} else {
			steps = append(steps, sp)
		}
	}

	// Every script is encoded over every pair any property names, so the
	// invariants can be stated on each script's before and after states.
	keySet := map[encode.Key]struct{}{}
	moveSet := map[encode.MoveKey]struct{}{}
	for _, sp := range append(append([]systemProp(nil), invs...), steps...) {
		for _, atom := range prop.Atoms(sp.expanded) {
			instances := []prop.Atom{atom}
			if sp.scoped != nil {
				instances = atomInstances(sp.scoped, atom)
			}
			for _, a := range instances {
				switch a.Kind {
				case prop.Var:
					continue
				case prop.Moved:
					moveSet[encode.MoveKey{From: a.Account, To: a.Account2, Asset: a.Asset}] = struct{}{}
					continue
				}
				keySet[encode.Key{Account: a.Account, Asset: a.Asset}] = struct{}{}
			}
		}
	}
	var keys []encode.Key
	for k := range keySet {
		keys = append(keys, k)
	}
	var moves []encode.MoveKey
	for m := range moveSet {
		moves = append(moves, m)
	}
	for _, p := range problems {
		p.AddKeys(keys, moves)
	}

	report := &SystemReport{Problems: problems, Accounts: universe, Assets: sortedSet(assets)}
	for _, s := range scripts {
		report.Scripts = append(report.Scripts, s.Name)
	}

	zero := func(prop.Atom) *big.Int { return new(big.Int) }
	for _, inv := range invs {
		rep := InvariantReport{Property: inv.Property, Expanded: inv.expanded, BaseHolds: prop.Eval(inv.expanded, zero, true)}
		for i, s := range scripts {
			res := checkPreserved(ctx, s, problems[i], invs, inv, opts.Solver)
			rep.Preserved = append(rep.Preserved, ScriptResult{Script: s.Name, Result: res, Outcome: outcomeLine(problems[i], res.Model)})
		}
		report.Invariants = append(report.Invariants, rep)
	}
	for _, st := range steps {
		sr := StepReport{Property: st.Property, Expanded: st.expanded}
		for i, s := range scripts {
			if st.Script != "" && st.Script != s.Name {
				continue
			}
			res := checkStep(ctx, s, problems[i], invs, st, opts.Solver)
			sr.Results = append(sr.Results, ScriptResult{Script: s.Name, Result: res, Outcome: outcomeLine(problems[i], res.Model)})
		}
		report.Steps = append(report.Steps, sr)
	}
	return report, nil
}

// stateResolver lowers bal() to the before or the after state of a run.
func stateResolver(p *encode.Problem, after bool) func(prop.Atom) smt.Term {
	return func(a prop.Atom) smt.Term {
		if a.Kind != prop.Bal {
			panic("stateResolver: " + a.String() + " in an invariant")
		}
		k := encode.Key{Account: a.Account, Asset: a.Asset}
		if after {
			return p.After[k]
		}
		return p.Before[k]
	}
}

// stateLookup evaluates bal() on concrete balances (missing pairs are 0).
func stateLookup(state func(encode.Key) *big.Int) func(prop.Atom) *big.Int {
	return func(a prop.Atom) *big.Int {
		if a.Kind != prop.Bal {
			panic("stateLookup: " + a.String() + " in an invariant")
		}
		if v := state(encode.Key{Account: a.Account, Asset: a.Asset}); v != nil {
			return v
		}
		return new(big.Int)
	}
}

func beforeState(before map[encode.Key]*big.Int) func(encode.Key) *big.Int {
	return func(k encode.Key) *big.Int { return before[k] }
}

func afterState(before map[encode.Key]*big.Int, out encode.Outcome) func(encode.Key) *big.Int {
	return func(k encode.Key) *big.Int {
		if v, ok := out.After[k]; ok {
			return v
		}
		return before[k]
	}
}

// hypothesis asserts every invariant on the before state.
func hypothesis(p *encode.Problem, invs []systemProp) string {
	var sb strings.Builder
	sb.WriteString("\n; hypothesis: every invariant holds before the run\n")
	for _, inv := range invs {
		fmt.Fprintf(&sb, "; inv %s: %s\n", inv.Name, prop.Dump(inv.Formula))
		fmt.Fprintf(&sb, "(assert %s)\n", smt.Print(prop.Lower(inv.expanded, stateResolver(p, false), p.Success)))
	}
	return sb.String()
}

func invariantsHold(invs []systemProp, before map[encode.Key]*big.Int) bool {
	for _, inv := range invs {
		if !prop.Eval(inv.expanded, stateLookup(beforeState(before)), true) {
			return false
		}
	}
	return true
}

func checkPreserved(ctx context.Context, s Script, p *encode.Problem, invs []systemProp, inv systemProp, solver smt.Solver) Result {
	goal := prop.Lower(inv.expanded, stateResolver(p, true), p.Success)
	text := p.Text() + hypothesis(p, invs) +
		fmt.Sprintf("\n; goal: inv %s holds after the run\n(assert (not %s))\n", inv.Name, smt.Print(goal))
	return refute(ctx, s, p, inv.Property, text, solver, func(before map[encode.Key]*big.Int, _ encode.VarValues, replay encode.Outcome) bool {
		return invariantsHold(invs, before) &&
			!prop.Eval(inv.expanded, stateLookup(afterState(before, replay)), replay.Success)
	})
}

func checkStep(ctx context.Context, s Script, p *encode.Problem, invs []systemProp, st systemProp, solver smt.Solver) Result {
	goal := lower(p, st.expanded)
	text := p.Text() + hypothesis(p, invs) +
		fmt.Sprintf("\n; goal: step %s: %s\n(assert (not %s))\n", st.Name, prop.Dump(st.Formula), smt.Print(goal))
	res := refute(ctx, s, p, st.Property, text, solver, func(before map[encode.Key]*big.Int, vars encode.VarValues, replay encode.Outcome) bool {
		return invariantsHold(invs, before) && !holds(st.expanded, before, vars, replay)
	})
	res.Declared = st.Formula
	res.Property.Formula = st.expanded
	return res
}

// refute runs the solver on a problem whose sat models are counterexamples.
// A model is replayed on the VM; confirmed says whether the VM run is a
// genuine counterexample. Anything else is a ToolBug.
func refute(ctx context.Context, s Script, p *encode.Problem, pr prop.Property, text string, solver smt.Solver,
	confirmed func(map[encode.Key]*big.Int, encode.VarValues, encode.Outcome) bool) (result Result) {
	start := time.Now()
	result = Result{Property: pr, SMT: text, Problem: p}
	defer func() { result.Duration = time.Since(start) }()

	res, err := solver.CheckSat(ctx, text, append(p.InputNames(), p.OutputNames()...))
	if err != nil {
		result.Status, result.Err = SolverError, err
		return result
	}
	switch res.Status {
	case smt.Unsat:
		result.Status = Valid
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
	replay, err := encode.Replay(ctx, s.Instrs, p.VMVars(vars), before, p.Keys, p.MoveKeys)
	if err != nil {
		result.Status, result.Err = ToolBug, err
		return result
	}
	result.Replay = replay
	result.Diffs = encode.Compare(model, replay)
	if len(result.Diffs) != 0 || !confirmed(before, vars, replay) {
		result.Status = ToolBug
		return result
	}
	result.Status = Counterexample
	return result
}

func sortedSet(set map[string]struct{}) []string {
	out := make([]string, 0, len(set))
	for s := range set {
		out = append(out, s)
	}
	sort.Strings(out)
	return out
}
