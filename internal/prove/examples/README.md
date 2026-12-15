# Prover examples

Three small IR programs to try `numscript prove` on, and to see the SMT problem it builds. For the IR syntax see [ir-textual-format.md](../../../ir-textual-format.md); for the prover see [prove.md](../../../prove.md).

| program | what it does |
| --- | --- |
| `send.ir` | pulls up to 100 from `@src` and sends all of it to `@dest` |
| `check.ir` | the same, but the run fails unless the full 100 was pulled (`check_enough_funds`) |
| `branch.ir` | pulls up to 100 from `@src`; less than 50 goes to `@small`, the rest to `@big` |

Each program has a `.props` file with its properties and an `.expected` file with their verdicts. `TestCases` checks these verdicts.

## Run

From the repository root, with z3 on the `PATH`:

```bash
go build -o dist/numscript ./cmd/numscript
export NUMSCRIPT_EXPERIMENTAL_CLI=1

./dist/numscript prove internal/prove/examples/send.ir --props internal/prove/examples/send.ir.props
./dist/numscript prove internal/prove/examples/branch.ir --prop 'received(@small, USD/2) < 50'
```

## See the SMT problem

`--emit-smt <dir>` writes the problem of each property to `<dir>/<name>.smt2`:

```bash
./dist/numscript prove internal/prove/examples/check.ir --prop 'always: success' --emit-smt dist/smt
cat dist/smt/always.smt2
```

The file ends at `(assert (not property))`. To ask z3 yourself, add `(check-sat)`, and `(get-value ...)` for the symbols you want to see:

```bash
(cat dist/smt/always.smt2; echo '(check-sat)'; echo '(get-value (|before(@src,USD/2)| success))') | z3 -in
```

```
sat
((|before(@src,USD/2)| (- 1))
 (success false))
```

`unsat` means the property is valid. `sat` comes with values that falsify it: the prover replays these on the VM before it reports a counterexample.

## Reading the problem

- The inputs, `before(@account,ASSET)`, are the only `declare-const`. Everything else is a `define-fun` of them.
- Each definition is named after the instruction that writes it: `$r5@6` is register 5 written by instruction 6, `|bal(@src,USD/2)@6|` the balance of `@src` after it.
- An instruction that can fail defines `fail@N`; `fails` is their disjunction, and `sent`, `received` and `moved` are 0 when it holds.
- In `branch.ir` both paths are encoded, and the label `#end` merges them with `ite` on the jump condition.
