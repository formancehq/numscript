package cmd

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"time"

	"github.com/formancehq/numscript/internal/prove"
	"github.com/formancehq/numscript/internal/prove/encode"
	"github.com/formancehq/numscript/internal/prove/prop"
	"github.com/formancehq/numscript/internal/prove/smt"

	"github.com/spf13/cobra"
)

type ProveSystemArgs struct {
	Solver          string
	Timeout         time.Duration
	EmitSMT         string
	MaxAlternatives int
}

func proveSystem(specPath string, scriptPaths []string, opts ProveSystemArgs) error {
	content, err := os.ReadFile(specPath)
	if err != nil {
		return err
	}
	src := string(content)
	props, errs := prop.ParseFile(src)
	if len(errs) != 0 {
		for _, e := range errs {
			fmt.Fprintf(os.Stderr, "%s:%s\n", specPath, e.Error())
			fmt.Fprintln(os.Stderr, e.Range.ShowOnSource(src))
		}
		return fmt.Errorf("invalid spec file")
	}

	var scripts []prove.Script
	seen := map[string]bool{}
	for _, path := range scriptPaths {
		script, err := loadScript(path)
		if err != nil {
			return fmt.Errorf("%s: %w", path, err)
		}
		if seen[script.Name] {
			return fmt.Errorf("two scripts are named %q", script.Name)
		}
		seen[script.Name] = true
		scripts = append(scripts, script)
	}

	solver := smt.Solver{Path: opts.Solver, Timeout: opts.Timeout}
	if err := solver.Available(); err != nil {
		return err
	}

	report, err := prove.CheckSystem(context.Background(), scripts, props, prove.Options{Solver: solver, MaxAlternatives: opts.MaxAlternatives})
	if err != nil {
		var unsupported encode.UnsupportedError
		var propErr prove.PropertyError
		switch {
		case errors.As(err, &unsupported):
			return fmt.Errorf("cannot prove: %w", err)
		case errors.As(err, &propErr):
			for _, e := range propErr.Errors {
				fmt.Fprintf(os.Stderr, "%s %q: %s\n", propErr.Property.Kind, propErr.Property.Name, e.Error())
				fmt.Fprintln(os.Stderr, e.Range.ShowOnSource(src))
			}
			return fmt.Errorf("invalid spec")
		}
		return err
	}

	if opts.EmitSMT != "" {
		if err := os.MkdirAll(opts.EmitSMT, 0o755); err != nil {
			return err
		}
		write := func(kind, name string, res prove.ScriptResult) error {
			file := filepath.Join(opts.EmitSMT, fmt.Sprintf("%s-%s-%s.smt2", kind, name, res.Script))
			return os.WriteFile(file, []byte(res.SMT), 0o644)
		}
		for _, inv := range report.Invariants {
			for _, res := range inv.Preserved {
				if err := write("inv", inv.Property.Name, res); err != nil {
					return err
				}
			}
		}
		for _, st := range report.Steps {
			for _, res := range st.Results {
				if err := write("step", st.Property.Name, res); err != nil {
					return err
				}
			}
		}
	}

	if _, err := os.Stdout.WriteString(report.Pretty()); err != nil {
		return err
	}
	if code := report.ExitCode(); code != 0 {
		return exitCodeError{code}
	}
	return nil
}

func getProveSystemCmd() *cobra.Command {
	opts := ProveSystemArgs{}

	cmd := cobra.Command{
		Use:   "prove-system <spec> <script.num|script.ir>...",
		Short: "Prove invariants of a ledger that only ever runs the given scripts",
		Long: `Assume the given scripts are the only transactions a ledger ever runs, in any
order and any number of times, starting from the ledger where every balance is
0. Prove properties of every state such a ledger can reach.

The spec file declares:

  inv  name: formula   a state invariant over bal(@account, ASSET), proved by
                       induction: it holds at zero and every script preserves
                       all the invariants together
  step name: formula   a run property (before, after, sent, ...) checked for
                       every script from every state satisfying the invariants

Both accept a leading 'forall @x in @users:*: ...' (or 'in accounts').
A refuted induction step shows a state satisfying the invariants that a script
breaks; that state may be unreachable, in which case the invariants are too
weak and need strengthening. See prove.md.

Exit codes: 0 everything proved; 1 an invariant is not proved or a step
property has a counterexample; 2 otherwise only unknowns; 3 an invalid spec,
an unsupported script, a missing solver, or the prover disagrees with the vm.
`,
		Args: cobra.MinimumNArgs(2),
		RunE: func(cmd *cobra.Command, args []string) error {
			err := proveSystem(args[0], args[1:], opts)
			if err != nil {
				cmd.SilenceUsage = true
				var exit exitCodeError
				if errors.As(err, &exit) {
					os.Exit(exit.code)
				}
				cmd.SilenceErrors = true
				fmt.Fprintln(os.Stderr, err)
				os.Exit(3)
			}
			return nil
		},
	}

	cmd.Flags().StringVar(&opts.Solver, "solver", "z3", "SMT-LIB2 solver executable: z3, cvc5, or a path")
	cmd.Flags().DurationVar(&opts.Timeout, "timeout", 10*time.Second, "Solver time limit per check")
	cmd.Flags().IntVar(&opts.MaxAlternatives, "max-alternatives", encode.DefaultMaxAlternatives, "Most candidate values of an account or string variable; a script that needs more is unsupported")
	cmd.Flags().StringVar(&opts.EmitSMT, "emit-smt", "", "Write each check's SMT-LIB2 problem to this directory")
	return &cmd
}
