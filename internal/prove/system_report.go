package prove

import (
	"fmt"
	"math/big"
	"strings"

	"github.com/formancehq/numscript/internal/ansi"
	"github.com/formancehq/numscript/internal/prove/encode"
	"github.com/formancehq/numscript/internal/prove/prop"
)

func mark(ok bool) string {
	if ok {
		return ansi.ColorGreen("✓")
	}
	return ansi.ColorRed("×")
}

func scriptMark(r ScriptResult) string {
	return r.Script + " " + statusIcon(r.Status)
}

// Pretty renders the human report of a system.
func (r *SystemReport) Pretty() string {
	w := &strings.Builder{}
	fmt.Fprintf(w, "system of %d scripts: %s\n", len(r.Scripts), strings.Join(r.Scripts, ", "))
	fmt.Fprintf(w, "accounts: %s in %s\n", touchedAccounts(r.Accounts, r.Problems...), strings.Join(r.Assets, ", "))
	fmt.Fprintln(w, "assumption: these scripts are the only transactions, run in any order from the all-zero ledger")

	width := 0
	for _, inv := range r.Invariants {
		width = max(width, len(inv.Property.Name))
	}
	for _, st := range r.Steps {
		width = max(width, len(st.Property.Name))
	}

	if len(r.Invariants) != 0 {
		fmt.Fprintln(w, "\ninvariants (induction: they hold at zero, and every script preserves all of them together)")
		proved := r.InvariantsProved()
		conditional := false
		for _, inv := range r.Invariants {
			icon, verdict := mark(true), "proved"
			switch {
			case !inv.ChecksPass():
				icon, verdict = mark(false), "not proved"
			case !proved:
				icon, verdict = ansi.ColorYellow("!"), "conditional"
				conditional = true
			}
			cells := []string{"zero " + mark(inv.BaseHolds)}
			for _, p := range inv.Preserved {
				cells = append(cells, scriptMark(p))
			}
			fmt.Fprintf(w, "  %s %-*s  %-11s %s\n", icon, width, inv.Property.Name, verdict, strings.Join(cells, "  "))
		}
		if conditional {
			fmt.Fprintln(w, ansi.ColorYellow("  ! a conditional invariant is preserved only assuming every invariant, including one that is not proved: it is not proved either"))
		}
	}

	if len(r.Steps) != 0 {
		fmt.Fprintln(w, "\nstep properties (every run of every script, from any state satisfying the invariants)")
		for _, st := range r.Steps {
			ok := true
			var cells []string
			for _, res := range st.Results {
				ok = ok && res.Status == Valid
				cells = append(cells, scriptMark(res))
			}
			verdict := "valid"
			if !ok {
				verdict = "not valid"
			}
			fmt.Fprintf(w, "  %s %-*s  %-11s %s\n", mark(ok), width, st.Property.Name, verdict, strings.Join(cells, "  "))
		}
		if !r.InvariantsProved() {
			fmt.Fprintln(w, ansi.ColorYellow("  ! some invariant is not proved: a valid step property is only valid from states satisfying the invariants, which may not include every reachable state"))
		}
	}

	for _, inv := range r.Invariants {
		if !inv.BaseHolds {
			fmt.Fprintf(w, "\n%s inv %s: %s\n  does not hold when every balance is 0\n", mark(false), inv.Property.Name, prop.Dump(inv.Property.Formula))
		}
		for _, p := range inv.Preserved {
			if p.Status == Valid {
				continue
			}
			fmt.Fprintf(w, "\n%s inv %s: %s\n  is not preserved by %s (%s)\n", statusIcon(p.Status), inv.Property.Name, prop.Dump(inv.Property.Formula), p.Script, p.Status)
			if p.Before == nil {
				writeErr(w, p.Result)
				continue
			}
			fmt.Fprintln(w, "  state before the run (it satisfies every invariant, but may be unreachable):")
			fmt.Fprint(w, indent(balanceRows(p.Before).PrettyPrint(), "    "))
			writeVars(w, p.Result)
			fmt.Fprintf(w, "  outcome: %s\n", p.Outcome)
			fmt.Fprintln(w, "  balances the invariant reads, before -> after:")
			for _, a := range prop.Atoms(inv.Expanded) {
				k := encode.Key{Account: a.Account, Asset: a.Asset}
				fmt.Fprintf(w, "    %s: %s -> %s\n", a, orZero(beforeState(p.Before)(k)), orZero(afterState(p.Before, p.Replay)(k)))
			}
			if p.Status == Counterexample {
				fmt.Fprintln(w, "  either this state is reachable and the script breaks the invariant, or it is not and the invariants are too weak to exclude it: strengthen them")
			}
			writeErr(w, p.Result)
		}
	}

	for _, st := range r.Steps {
		for _, res := range st.Results {
			if res.Status == Valid {
				continue
			}
			fmt.Fprintf(w, "\n%s step %s: %s\n  fails for %s (%s)\n", statusIcon(res.Status), st.Property.Name, prop.Dump(st.Property.Formula), res.Script, res.Status)
			if res.Before == nil {
				writeErr(w, res.Result)
				continue
			}
			fmt.Fprintln(w, "  state before the run (it satisfies every invariant):")
			fmt.Fprint(w, indent(balanceRows(res.Before).PrettyPrint(), "    "))
			writeVars(w, res.Result)
			fmt.Fprintf(w, "  outcome: %s\n", res.Outcome)
			fmt.Fprintln(w, "  atoms:")
			for _, av := range res.AtomValues() {
				fmt.Fprintf(w, "    %s = %s\n", av.Atom, av.Value)
			}
			writeErr(w, res.Result)
		}
	}
	return w.String()
}

func writeErr(w *strings.Builder, res Result) {
	if res.Status == ToolBug {
		fmt.Fprintln(w, "  the prover's model does not match the vm; this is a bug in the prover, not in the scripts:")
		for _, d := range res.Diffs {
			fmt.Fprintf(w, "    %s\n", d)
		}
	}
	if res.Err != nil {
		fmt.Fprintf(w, "  %s\n", res.Err)
	}
}

func orZero(v *big.Int) *big.Int {
	if v == nil {
		return new(big.Int)
	}
	return v
}
