# The numscript prover

`numscript prove` checks a boolean property about one script for every initial balance and answers `valid`, `counterexample` or `unknown`. The script is compiled to the IR (see [ir-textual-format.md](ir-textual-format.md)), the IR is encoded into one quantifier-free SMT problem, and an external solver decides it. Everything lives under [internal/prove/](internal/prove/). [internal/prove/examples/](internal/prove/examples/) has small IR programs to try it on, with their SMT problems explained.

## What it proves, and what it does not

A property is a formula over the quantities of one run: the initial balance of each (account, asset) pair, the value of each `number` and `account` variable of the script, the totals moved during the run, and whether the run succeeded. The prover checks it for every assignment of initial balances and variables, unbounded integers with negatives included, not for a sample. The answer is one of three: `valid` (no initial balance and no variable value falsifies the property), `counterexample` (concrete initial balances and variable values on which the property is false, replayed through the real VM before being reported), or `unknown` (the solver hit its time limit).

The model carries the run outcome, success or the first failing instruction and its kind, and per (account, asset) pair three totals: `sent`, the sum of postings out of the account, `received`, the sum of postings into it, and `moved(a→b)`, the sum of postings from `a` to `b`. `after` is defined as `before + received − sent`. What a property cannot name is not modeled: the number, order or shape of the postings, metadata, `asset`, `monetary` and `portion` variables, asset colors, scopes and asset scaling. The exact rejection list is `prescan` in [internal/prove/encode/encode.go](internal/prove/encode/encode.go) and is reproduced in [Supported scripts](#supported-scripts-v1).

| | |
| --- | --- |
| checked for | every initial balance of every (account, asset) pair the script or the property names; every value of every `number` var, any integer; every value of every `account` var, any account, and of every `string` var, any string |
| answers | `valid`; `counterexample` with initial balances and var values the VM confirms; `unknown` on solver timeout |
| modeled | success or which instruction fails and why; `before`, `sent`, `received`, `moved`, `after` per pair; `number`, `account` and `string` vars |
| not modeled | posting list shape and order, metadata, `asset`, `monetary` and `portion` vars, colors, scopes, scaling |

## Pipeline and where things live

A `.num` file is parsed and lowered with `compiler.CompileToIR`, which also gives the layout of its vars (`VarsEncoder.Layout`); a `.ir` file is read with `ir.Parse`, and `encode.IRVars` names the vars it loads. `encode.Encode` first runs `ir.Typecheck`, `ir.Assemble` and `vm.Verify` on the stream, so every register read is defined, every jump is forward and marks balance on every path, then emits one SMT-LIB2 model of the run. For each property, `prop.Lower` turns the formula into a Bool term, its negation is asserted on top of the model, and the solver subprocess answers `(check-sat)`. `unsat` is `valid`. `sat` comes with a model: the initial balances and var values are read off it, `encode.Replay` runs the same IR on `vm.Exec` with those vars against a static store holding those balances, `encode.Compare` checks every output of the model against the VM, and `prop.Eval` evaluates the formula on the VM run. Only when the VM agrees and the formula is false on it is the result a `counterexample`.

| what | where |
| --- | --- |
| `.num` → `[]ir.Instr` | `compiler.CompileToIR` in [internal/compiler/compiler.go](internal/compiler/compiler.go) |
| `.ir` → `[]ir.Instr` | `ir.Parse` in [internal/ir/parse.go](internal/ir/parse.go) |
| precondition on the IR | `ir.Typecheck`, `ir.Assemble`, `vm.Verify`, called at the top of `encode.Encode` |
| IR → SMT model | `encode.Encode` in [internal/prove/encode/encode.go](internal/prove/encode/encode.go); merging at labels in `state.go`, portions in `values.go`, strings that depend on vars in `strings.go`, the candidate values of `account` and `string` vars in `candidates.go`, pull/send/save/balance/marks in `funds.go`, outputs and `UnsupportedError` in `problem.go`, vars in `vars.go` |
| property text → AST | `prop.ParseFile`, `prop.ParseInline` in [internal/prove/prop/parser.go](internal/prove/prop/parser.go), tokens in `lexer.go` |
| AST checks | `prop.Typecheck`, `prop.Atoms` in [internal/prove/prop/typecheck.go](internal/prove/prop/typecheck.go) |
| AST → SMT term; AST on concrete values | `prop.Lower` in `lower.go`; `prop.Eval` in `eval.go` |
| terms with folding, printer, script, solver driver, evaluator | [internal/prove/smt/](internal/prove/smt/) (`term.go`, `print.go`, `script.go`, `solver.go`, `eval.go`) |
| counterexample replay | `encode.Replay`, `encode.Compare` in [internal/prove/encode/replay.go](internal/prove/encode/replay.go) |
| orchestration, statuses, exit codes, reports | `prove.Check` in [internal/prove/prove.go](internal/prove/prove.go), `result.go`, `report.go`; account vars in properties in `accounts.go` |
| CLI | `numscript prove` in [internal/cmd/prove.go](internal/cmd/prove.go), `numscript ir` in [internal/cmd/ir.go](internal/cmd/ir.go) |
| fixtures | [internal/prove/testdata/cases/](internal/prove/testdata/cases/): `<name>.num` or `<name>.ir`, plus `.props` and `.expected` |

Both commands are registered as hidden experimental commands in `internal/cmd/root.go`: they always run, and `NUMSCRIPT_EXPERIMENTAL_CLI=1` lists them in `--help`. `numscript ir <file.num> [-o path]` prints the IR the prover sees, with `-` for stdin, so `numscript ir x.num | numscript assemble -` also works.

## The property language

### Lexical structure

| token | form | notes |
| --- | --- | --- |
| ACCOUNT | `@` then segments of `[a-zA-Z0-9_-]+` joined by `:` | as numscript: `@src`, `@users:001`, `@a-b`; in a `forall` pattern a segment may be a lone `*` (`@users:*`). A `:` followed by a blank ends the token, so `forall @u in @users:*: ...` lexes |
| ASSET | `[A-Z][A-Z0-9]*` optionally `/[0-9]+` | as numscript: `USD/2`, `COIN` |
| INT | `[0-9]+` with `_` between digit groups | `1_000_000`; no sign, `-` is an operator |
| NAME | `[a-z_][a-z0-9_]*` | keywords and property names |
| operators | `( ) , : + - * / % == != < <= > >= => <=>` | a lone `=` is "unexpected character '='" |
| comments | `//` to end of line, `/* ... */` | an unterminated block comment is an error |

Whitespace and newlines are insignificant. Keywords: `before after sent received moved delta bal success fails and or not true false prop inv step forall in accounts min max on`. `$name` is a script variable: an integer where an expression is expected, an account where an account is. Two token kinds are lexed only to be rejected with a pointed message: `"string"` ("strings are not supported in properties"), and `[` where an expression is expected ("monetary literals are not allowed in properties; amounts are plain integers in the asset's minor unit: write 100"). The names `exists` ("existential quantifiers are not supported"), `assets` ("quantifiers over assets are not supported yet"), `sum` ("sums are not supported yet") and `meta` ("metadata is not supported yet") are reserved the same way.

### Grammar

```
file        = { ("prop" NAME | "inv" NAME | "step" NAME [ "on" NAME ]) ":" top } ;
inline      = [ NAME ":" ] top ;                      the --prop form
top         = "forall" ACCOUNT "in" (ACCOUNT | "accounts") ":" formula | formula ;
formula     = iff ;
iff         = implies [ "<=>" implies ] ;             non-associative
implies     = disj [ "=>" implies ] ;                 right-associative
disj        = conj { "or" conj } ;
conj        = negation { "and" negation } ;
negation    = "not" negation | comparison ;
comparison  = sum [ ("==" | "!=" | "<" | "<=" | ">" | ">=") sum ] ;   non-associative
sum         = term { ("+" | "-") term } ;
term        = unary { ("*" | "/" | "%") unary } ;
unary       = "-" unary | primary ;
primary     = INT | VAR | "true" | "false" | "success" | "fails" | "(" formula ")"
            | ("before" | "after" | "sent" | "received" | "delta" | "bal") "(" account "," ASSET ")"
            | account ("==" | "!=") account
            | "moved" "(" account "," account "," ASSET ")"
            | ("min" | "max") "(" sum "," sum { "," sum } ")" ;
account     = ACCOUNT | VAR ;                         an account, or an account variable
```

| level | operators | associativity |
| --- | --- | --- |
| 1 (loosest) | `<=>` | none: `a <=> b <=> c` is an error, write `(a <=> b) <=> c` |
| 2 | `=>` | right: `a => b => c` is `a => (b => c)` |
| 3 | `or` | left |
| 4 | `and` | left |
| 5 | `not` | prefix, over one comparison: `not a < b` is `not (a < b)` |
| 6 | `== != < <= > >=` | none: `1 < 2 < 3` is an error, write `(1 < 2) and (2 < 3)` |
| 7 | `+ -` | left |
| 8 | `* / %` | left |
| 9 (tightest) | unary `-` | prefix |

### Atoms

| atom | type | value |
| --- | --- | --- |
| `before(@a, X)` | int | initial balance of `a` in `X` |
| `after(@a, X)` | int | `before + received − sent` |
| `sent(@a, X)` | int | total posted out of `a` in `X` |
| `received(@a, X)` | int | total posted into `a` in `X` |
| `moved(@a, @b, X)` | int | total posted from `a` to `b` in `X` |
| `delta(@a, X)` | int | sugar for `after(@a, X) - before(@a, X)` |
| `bal(@a, X)` | int | balance of `a` in `X` in one ledger state; only in `inv` (see [Systems](#systems-invariants-of-a-closed-set-of-scripts)) |
| `$n` | int | the value of the script's `number $n`; only in a `prop` and in a `step` scoped with `on` |
| `$src` where an account goes | account | the account the script's `account $src` holds: `before($src, USD/2)`, `moved($src, $dest, USD/2)`; same scopes as `$n` |
| `@a == @b`, `@a != @b` | bool | account names; useful with a bound account (`@x != @world`) and with an account var (`$src != @world`, `$src != $dest`) |
| `success`, `fails` | bool | the run committed / aborted; each is the negation of the other |
| `min(x, y, ...)`, `max(x, y, ...)` | int | at least two integer arguments |

Arithmetic is linear. `*` needs a literal operand, `/` and `%` a positive literal divisor, where a literal is any atom-free constant expression (`2 * 3 * sent(@a, USD/2)` and `sent(@a, USD/2) / min(2, 3)` typecheck). The messages are "multiplication must have a literal operand (linear arithmetic only)", "division must be by a positive literal" and "modulo must be by a positive literal". `/` and `%` are Euclidean, like SMT-LIB `div`/`mod` and Go's `big.Int.Div`/`Mod`: `-7 / 2 == -4` and `-7 % 2 == 1`, the remainder is never negative. Amounts are plain integers in the asset's minor unit, `100` where numscript writes `[USD/2 100]`; a monetary literal is rejected. The formula must be boolean, and the typechecker reports every sort error ("expected a boolean expression, found an integer", "expected an integer expression, found a boolean").

An account or asset the script never names is a typecheck error listing the known ones: `account @dset is not referenced by the script (known: @dest, @src, @world)`, `asset EUR/2 is not referenced by the script (known: USD/2)`. So is a variable that is not a `number` var of the script: `$m is not a number variable of the script (known: $n)`. An IR input has no declarations: its int var in slot `i` is `$int<i>`. It is an error and not a silent zero because a pair the script never touches has `sent == received == 0` and `after == before` by construction, so a property about it is either trivially true or a typo. A var used as an account must be an `account` var: `$id is not an account variable of the script (known: $src)`; a `string` var is not an account, and the strings pool vars of an IR input (`$str<i>`) are `string` vars.

A script with an `account` or `string` var can touch any account, so the check on account names is off for it: a property may name any account, and a typo is no longer caught.

### Files and inline properties

A `.props` file is a sequence of `prop name: formula`, comments anywhere; names must be unique ("property "a" is defined twice"), and an empty file is "no properties found". `--prop "[name:] formula"` is one property; without a name it is called `prop1`, `prop2`, ... in order. `--prop` and `--props` combine; with neither, `<script>.props` next to the script is read (`simple-send.num.props` for `simple-send.num`).

Errors print `line:col: msg` (1-based) followed by the source excerpt from `parser.Range.ShowOnSource`, prefixed with the file path for a `.props` file and with `--prop[N]` for the N-th inline property:

```
--prop[1]: 1:12: expected an asset but found '['
  0 | sent(@src, [USD/2 100]) == 0
    |            ~
```

The command then prints `invalid property` (or `invalid properties file`) and exits 3. Typecheck errors, unknown accounts or assets, nonlinear arithmetic and sort errors, are found after encoding and print as `property "name": line:col: msg` without an excerpt.

## Semantics of a run

For initial balances `B`:

| atom | run succeeds | run fails |
| --- | --- | --- |
| `before(@a, X)` | `B(a, X)` | `B(a, X)` |
| `sent(@a, X)` | Σ postings out of `a` in `X` | 0 |
| `received(@a, X)` | Σ postings into `a` in `X` | 0 |
| `moved(@a, @b, X)` | Σ postings `a → b` in `X` | 0 |
| `after(@a, X)` | `before − sent + received` | `before` |
| `delta(@a, X)` | `after − before` | 0 |
| `success` / `fails` | true / false | false / true |

A failed run applies nothing. The ledger commits a transaction or rejects it whole, so on failure every balance stays as it was and every total is 0. For `send [USD/2 100]` from `@src` to `@dest`, `after(@dest, USD/2) == before(@dest, USD/2) + 100` has the counterexample `before(@src) == -1` (the run fails, nothing moves); `success => after(@dest, USD/2) == before(@dest, USD/2) + 100` is the property about the committed run, and `before(@src, USD/2) >= 100 => success` the one about when it commits (`simple-send.num`).

A self-transfer counts on both sides: a posting `a → a` adds to `sent(@a)`, `received(@a)` and `moved(@a, @a, X)`, and leaves `after(@a)` unchanged.

`kept` funds are refunded, not sent. `remaining kept` returns the undistributed remainder to its source before the run ends, so `sent(@src)` counts only what reached a destination. In `kept.num` (`send [USD/2 100]`, `1/2 to @dest`, `remaining kept`) `success => sent(@src, USD/2) == 50` and `before(@src, USD/2) == 60 => fails` are both valid: 50 moves, but 100 must be available.

`save` only reserves. It lowers what a later `pull_account` or `balance()` sees, it is never a posting, so `after` ignores it. In `save-then-send.num` (`save [USD/2 50] from @src`, then `send [USD/2 100]` from `@src`) `success => before(@src, USD/2) >= 150` is valid and `before(@src, USD/2) >= 100 => success` has the counterexample `before(@src) == 100`.

Negative initial balances are in the universe. A `pull_account` with overdraft 0 sees `max(0, balance)`, so a negative balance sources nothing, but it is still a balance the property is checked on: `after(@src, USD/2) >= 0` is false at `before(@src) == -1` because the run fails and `after == before`. Exclude them with an antecedent, `before(@src, USD/2) >= 0 => ...`, as `send-all.num`'s `drains` does.

Properties in a file are independent checks: each is its own `check-sat`, and none assumes another.

Vacuity: `success => φ` is valid for every φ when no initial balance makes the run succeed. `vacuous.num` sends `2/3 from @a` and `2/3 from @b`, which fails `assert_leftover` on every balance, so `success => received(@dest, USD/2) == 1_000_000` is valid. The report header's `success reachable: no` is the tell; it also says whether failure is reachable (`allotment.num` and `send-all.num` never fail).

Three more fixtures show the atoms at work. `capped-source.num` (`send [USD/2 100]` from `max [USD/2 30] from @a` then `@b`, to `@dest`): `success => sent(@a, USD/2) == min(30, max(0, before(@a, USD/2)))` and `success => moved(@a, @dest, USD/2) + moved(@b, @dest, USD/2) == 100` are valid; `sent(@a, USD/2) == 30` has the counterexample `before(@a) == -1, before(@b) == -1`, where the run fails and `sent(@a) == 0`. `oneof-source.num` (`source = oneof { @a @b }`): `success <=> (before(@a, USD/2) >= 100 or before(@b, USD/2) >= 100)` and `before(@a, USD/2) >= 100 => sent(@a, USD/2) == 100` are valid, `before(@b, USD/2) >= 100 => sent(@b, USD/2) == 100` is refuted at `before(@a) == 100, before(@b) == 101` (the first branch that can pay wins), and `before(@a, USD/2) == 50 and before(@b, USD/2) >= 100 => after(@a, USD/2) == 50` is valid because the 50 pulled from `@a` on the branch that fell short is repaid by `mark_rewind`. `allotment.num` (`send [USD/2 *]` from `@src`, `1/2 to @a`, `remaining to @b`): `success => received(@a, USD/2) == sent(@src, USD/2) / 2 + sent(@src, USD/2) % 2` is valid, each share being floored and the missing unit added back to the first clause, and `received(@a, USD/2) == received(@b, USD/2)` is refuted at `before(@src) == 3` (`@a` gets 2, `@b` gets 1).

Four fixtures show `account` and `string` vars. `account-var.num` (`send [USD/2 $n]` from `$src` to `$dest`): `delta($src, USD/2) + delta($dest, USD/2) == 0` is valid; `success and $n > 0 => before($src, USD/2) >= $n` is refuted with `$src = @world`, and valid with `$src != @world` in the antecedent; `success => delta($dest, USD/2) == $n` is refuted with `$src` and `$dest` the same account, and valid with `$src != $dest`; `delta(@treasury, USD/2) == 0` is refuted because a var can be `@treasury`. `interpolated.num` (from `@users:$id` to `@shop`): `forall @u in @users:*: delta(@u, USD/2) <= 0` is valid, and `delta(@users:vip:pool, USD/2) == 0` is refuted with `$id = "vip:pool"`. `mixed-vars.num` (from `@users:$id` to `$dst`): `success and $n > 0 => delta($dst, USD/2) == $n` is refuted with `$dst` the account `@users:$id` names. `invalid-id.num` (from `@world` to `@users:$id`): `$n >= 0 => success` is refuted with an `$id` that is not a name, `""`.

## Supported scripts (v1)

Supported IR: int, string and bool constants; `add_int`, `sub_int`, `$d += $r`, `$d -= $r`, `neg_int`, `lt_int`, `eq_int`, `is_zero`, `not`; the four copies; `add_string`, `str_eq`, `int_to_string`, `portion_to_string`, `monetary_to_string` (a string is tracked as a constant when its inputs are); `mk_portion`, `add_portion`, `sub_portion`, `mul_portion`, `lt_portion`, `eq_portion`, `int_to_portion`, `portion_to_int`; `jmp`, `jmp_if_true`, `jmp_if_false` and labels; `set_current_asset`, `pull_account`, `send_to_account`, `save`, `balance`; `mark_push`, `mark_commit`, `mark_rewind`; `check_enough_funds`, `assert_non_negative_amount`, `assert_non_negative_balance`, `assert_non_negative_portion`, `assert_leftover`, `assert_leftover_exact`, `assert_same_asset`, `assert_valid_account`. `load_var<int>` of a `number` var is its free input, and `load_var<str>` of an `account` or `string` var is one of its candidate values (see [Account and string vars](#account-and-string-vars)). In numscript terms: `send` with literal amounts, `number` vars and `*`; sources `@account`, `$account`, `@users:$id` (behind its feature flag), `@world`, `max [..] from`, inorder blocks, `oneof` (behind its feature flag, which the script declares itself), allotments with literal portions and `remaining`; destinations with inorder, allotments and `kept`; `save`; `balance()` and arithmetic in amounts.

Ignored: `set_tx_meta`, `set_account_meta`. They change no balance.

Rejected with `UnsupportedError{Index, Text, Reason}`, printed as `cannot prove: unsupported instruction N `text`: reason`, exit 3, or `cannot prove: unsupported: reason` when no instruction is at fault (Index -1). The var declarations are checked first, in declaration order, and the first one the encoder does not model is rejected:

| declaration | reason |
| --- | --- |
| `monetary $m` | monetary variable $m is not supported: declare \`number $m\` and write the monetary as \`[USD/2 $m]\` |
| `asset $a` | asset variable $a is not supported: write the asset literally, with a \`number $n\` for the amount: \`[USD/2 $n]\` |
| `portion $p` | portion variable $p is not supported |

Then `prescan` walks the program in text order and names the first hit, reachable or not:

| instruction | reason |
| --- | --- |
| `meta<str>`, `meta<int>`, `meta<portion>`, `meta_monetary` | metadata reads are not supported |
| `assert_valid_color`; a `color:` operand on `pull_account` | asset colors are not supported |
| `assert_valid_scope`, `assert_unscoped`; a `scope:` operand on `pull_account`, `send_to_account`, `save`, `balance` | scoped accounts are not supported |

The pass itself rejects what it cannot keep linear or constant:

| situation | reason |
| --- | --- |
| a string the model does not track (the text of a number that is not a constant, as in `@users:$n`) reaches an account or asset operand, `str_eq`, `assert_same_asset` or `assert_valid_account` | the value of string register $rN is not a constant |
| a string built from a var reaches an asset operand or `assert_same_asset` | the value of string register $rN depends on a variable |
| a string built from a var is compared, or used as an account, while it can still be a string that is not an account name | ... `assert_valid_account` must check it first |
| `set_current_asset` of a non-constant, then a pull, send or rewind | the current asset is not a constant |
| `mul_portion` of two non-constant portions | nonlinear portion arithmetic |
| `mk_portion` with a non-constant denominator | nonlinear portion arithmetic: the denominator is not a constant |
| a string register, a portion register or the current asset holding different constants on paths that join at a label | string register $rN takes different values on joining paths (likewise `portion register`, `the current asset differs`) |
| more than 255 live registers in one bank, or a program too large to assemble | the `ir.Assemble` error text, at index -1 |
| any other instruction | not modeled |

With `account` or `string` vars, `scanStrings` in `candidates.go` first rejects the account names the candidates do not cover (Index -1 unless one instruction is at fault):

| situation | reason |
| --- | --- |
| `@users:$a:$b` | an account name built from more than one variable ($a and $b) is not supported |
| a var that does not fill whole segments (hand-written IR: `"user_" + $id`) | in the account name "@user_$id", $id must stand for whole ':'-separated segments between valid ones |
| `@users:$a` and `@users:$b:hold` in one script: equal when `$a` is `x:hold` | the account names @users:$a and @users:$b:hold can be the same account for some values of $a and $b, which is not supported |
| a var used both as an account and inside one (hand-written IR) | $s is used both as an account name and inside one |
| a var-built string compared with a constant that is not an account name (hand-written IR) | a variable is compared with "...", which is not an account name |
| a var with more candidate values than `--max-alternatives` (default 256), or a string register with more alternatives | $src has 300 candidate values, more than 256 (raise --max-alternatives) |

The compiler never emits the joining-paths cases from numscript. Asset scaling is rejected by the compiler (`feature not implemented: scaling`) before the prover sees it.

The known accounts and assets, which the typechecker holds property atoms to, are collected syntactically: `prescan` follows string constants through `str_copy` and `add_string` in text order, ignoring jumps, and records every (account, asset) pair reaching a `pull_account`, `send_to_account`, `save` or `balance` operand (the current asset for pulls and sends, the explicit asset operand for `save` and `balance`); the pass adds whatever it touches. An account on a branch the model folds away, such as a run that always fails before reaching it, is still known.

## Quantifiers

The implicit universal over initial balances and variables is the whole meaning of "holds". Every `before(@a, X)` and every `number` var `$n` (the symbol `|var($n)|`) is a free `Int`; the prover asserts `model ∧ ¬φ` and asks whether it is satisfiable. `unsat` means no balance falsifies φ; a model is one concrete counterexample. The user never writes this quantifier.

Over accounts: `forall @x in P: ψ`, once, at the top of a formula, where `P` is `accounts` or a pattern such as `@users:*` (a `*` segment matches exactly one segment). `prop.Expand` eliminates it before typechecking: without vars the accounts the scripts name are a finite set, so the forall becomes the conjunction of `ψ[x := a]` for each named account `a` matching `P`, plus `ψ[x := g]` for one generic account `g` (named after the pattern, `@users:*`, or `@<any>` for `accounts`) that stands for every matching account no script names. No script touches `g`, so `g` behaves like each of those accounts. At the top of the formula the expansion is exact: refuting it refutes the forall, with `g` or a named account as the witness. Under `not`, `=>` or `<=>` the quantifier would flip into an existential, so it is rejected there ("forall is only allowed at the top of a formula, once"). Account comparisons fold to constants, and `g` differs from every named account. `forall @x in accounts: @x != @src => sent(@x, USD/2) == 0` is valid on `simple-send.num`. `exists` and `sum` stay reserved: conservation is still the hand-written `delta(@src, USD/2) + delta(@dest, USD/2) == 0`.

Over integers: possible in principle, quantified linear integer arithmetic is decidable, and not needed. The implicit universal already covers "for any balance", and an existential over an amount is a fresh free variable. The cost would be robustness: a quantified problem leaves `QF_LIA`, and `unknown` stops meaning "timeout".

`number` vars need nothing more: a var is one more free `Int`, so "for every amount" is the same implicit universal.

With `account` and `string` vars the touched accounts depend on the vars, and the expansion follows the candidate values. The instances of `forall @x in P` are the accounts the scripts or the properties name that match `P`, the candidate accounts that match `P` (the made-up `fresh` names that stand for the accounts nobody names), and the generic account `g`. `g` is never a candidate, so no run touches it and it keeps meaning "every other matching account". Each pattern of a forall shapes the candidates: there is a candidate inside and one outside every pattern, and one for every combination of patterns that an account can match (see below). `forall @x in accounts: @x != $src and @x != $dest => delta(@x, USD/2) == 0` is valid on `account-var.num`.

## Systems: invariants of a closed set of scripts

`numscript prove-system <spec> <script>...` assumes the given scripts are the only transactions the ledger ever runs, any number of times and in any order, starting from the ledger where every balance is 0. Under that assumption it proves properties of every reachable state, which a single-script check cannot: `prove` quantifies over every initial balance, negative and unreachable ones included, while a system knows which states can actually occur. The assumption is the caller's to enforce (no inline scripts, no raw postings, no reverts, no imports).

The spec file holds two declaration kinds:

| declaration | formula over | checked as |
| --- | --- | --- |
| `inv name: φ` | `bal(@a, X)` only: one ledger state | induction, below |
| `step name: ψ` | the run atoms (`before`, `after`, `sent`, ...) | for every script, from every state satisfying all the invariants |
| `step name on s: ψ` | the run atoms and the `number` and `account` vars of script `s` | for the script whose file base name is `s` only, from every state satisfying all the invariants |

All take a top-level `forall`. `prop` is rejected in a spec (it is about one script), and `inv`/`step` are rejected by `prove`. Every run of every script is checked for every value of its `number`, `account` and `string` vars, so a script with vars is a family of transactions. The candidate values of a script's `account` and `string` vars are built from every account the system spells out, the spec's and every script's (`encode.LiteralAccounts`), and from the spec's forall patterns. A var can be named only where one script is in scope: in an `inv` it is rejected ("an invariant is about one ledger state, which has no variables: it cannot name $n"), in an unscoped `step` too ("this step is about every script: to name $n, scope it to one script with 'step name on <script>: ...'"), and `on` names an unknown script with `no script is named "x" (scripts: ...)`. `on` after `prop` or `inv` is a parse error.

An invariant is proved by induction. Base: φ holds when every balance is 0, evaluated without the solver. Step: for every script, `model ∧ ⋀ invariants[bal := before] ∧ ¬φ[bal := after]` is unsat. The step assumes all the invariants together, so a set can be inductive when none of its members is alone, and the result is that their conjunction holds in every reachable state. So when one invariant is not proved, none is: the step checks of the others assumed it. The report labels an invariant whose own checks pass `conditional` in that case. A failed run applies nothing, so only successful runs can break an invariant. Every script is encoded over every (account, asset) pair the spec names, padded with `AddKeys`, so a pair a script does not touch keeps its balance.

A refuted step is a counterexample to induction: a state that satisfies every invariant from which the script breaks φ. It is replayed on the VM like any counterexample, but it is not necessarily a bug, because the state may be unreachable. Either the script does break φ from a reachable state, or the invariants are too weak to exclude that state and need strengthening. `testdata/system/wallet` shows both. With `weak.spec`, `world_only_issues: bal(@world, USD/2) <= 0` is true but not inductive: the step for `withdraw` starts from `@users:bob = 51, @world = 0`, where a user holds money `@world` never issued. Adding `conservation` (the four balances sum to 0, `wallet.spec`) excludes that state and every invariant is proved. Adding `advance.num`, which lets `@users:bob` overdraw by 20, refutes `users_non_negative` from a reachable state: a real bug.

A step property holds from every state satisfying the invariants. It is sound for the system only when every invariant is proved, and the report warns otherwise.

```
$ numscript prove-system wallet.spec deposit.num transfer.num fee.num withdraw.num
system of 4 scripts: deposit, transfer, fee, withdraw
accounts: @fees, @users:alice, @users:bob, @world in USD/2
assumption: these scripts are the only transactions, run in any order from the all-zero ledger

invariants (induction: they hold at zero, and every script preserves all of them together)
  ✓ users_non_negative            proved      zero ✓  deposit ✓  transfer ✓  fee ✓  withdraw ✓
  ✓ fees_non_negative             proved      zero ✓  deposit ✓  transfer ✓  fee ✓  withdraw ✓
  ✓ world_only_issues             proved      zero ✓  deposit ✓  transfer ✓  fee ✓  withdraw ✓
  ✓ conservation                  proved      zero ✓  deposit ✓  transfer ✓  fee ✓  withdraw ✓

step properties (every run of every script, from any state satisfying the invariants)
  ✓ fees_never_decrease           valid       deposit ✓  transfer ✓  fee ✓  withdraw ✓
  ✓ runs_keep_users_non_negative  valid       deposit ✓  transfer ✓  fee ✓  withdraw ✓
```

Exit codes: 0 everything proved; 1 an invariant is not proved or a step has a counterexample; 2 otherwise only unknowns; 3 an invalid spec, an unsupported script, a missing solver, or a model the VM disagrees with. `--emit-smt <dir>` writes one problem per (declaration, script).

Tests: `system_test.go` checks the wallet verdicts, and for every proved invariant and valid step runs 50 random walks of 40 scripts on the VM from zero, with random values for the scripts' `number` vars (negative ones included), requiring each reached state and each run to satisfy them. `vars.spec` with `deposit_n.num`, a deposit of any amount `$n`, keeps every wallet invariant proved, proves `step deposit_credits on deposit_n: success => delta(@users:alice, USD/2) == $n`, and refutes `success => $n > 0` with `$n = 0`. Forcing the overdraft system's verdicts to "proved" makes that walk fail within a few steps.

`testdata/system/p2p` is a system over every user: `deposit` (`@world` to `@users:$id`), `transfer` (`@users:$from` to `@users:$to`), `withdraw`, and `payout` between two `account` vars. `p2p.spec` proves `forall @u in @users:*: bal(@u, USD/2) >= 0` for every `$id`, proves `step transfer_leaves_world on transfer: delta(@world, USD/2) == 0`, and refutes `step payout_spares_treasury on payout: delta(@treasury, USD/2) >= 0` with `$from = @treasury`. Adding `advance.num`, an overdraft on `@users:$id`, refutes the invariant with a user nobody names (`$id = "fresh0"`), and refutes `forall @u in @users:*:*: bal(@u, USD/2) >= 0` with an `$id` of two segments. The random walk gives the `account` and `string` vars their candidate values and arbitrary ones (`users:zed`, `users:a:b`, `not an account`), and checks each forall on every account of the walk.

Not yet: invariants need user-written strengthening (no inference: a CHC encoding for z3's Spacer would find them for literal accounts), `sum` over a pattern (the way to state conservation over `@users:*` is a ghost total updated by the deltas of the matching accounts, and without it a system over every user cannot state conservation), history counters, and an initial state other than zero.

### Decided for script vars

Status: `number`, `account` and `string` vars are implemented as below.

- **No assumptions on var values.** A var ranges over every value the VM accepts, so every verdict is unconditional. Consequences, all reported as real counterexamples: `$amount` may be negative, `$id` in `@users:$id` may contain `:` (giving `users:a:b`) or not be a name at all, a source account var may be `@world`, which mints money, and two account vars may hold the same account.
- **Patterns keep `*` = exactly one segment.** No `**`. An account deeper than a pattern is outside it, so `@users:$id` with a multi-segment `$id` is not covered by `forall @u in @users:*`.
- **Asset-carrying vars stay unsupported.** `monetary` and `asset` vars are rejected with an error pointing to `number $n` with `[USD/2 $n]`. `portion` vars are rejected too, pending a decision: a symbolic fraction can make the arithmetic nonlinear.
- **Properties may name vars**, `$n` as an int and `$src` as an account, in a `prop` about one script and in a `step name on <script>:` scoped to one script. Never in `inv` (a state has no vars), never in an unscoped `step`. A `string` var cannot be named: it is not an account.
- **One guarded encoding, no case enumeration.** Each `account` or `string` var is a choice among finitely many candidate values, encoded once; the solver explores the aliasing. `--max-alternatives` (default 256) bounds the encoding and fails as unsupported above it, never with a weaker answer.

## Account and string vars

### Candidate values

An `account` or `string` var is a free `Int`, `|var($src)|`, that indexes a list of candidate values, with the assertion `0 <= var < n`. The assertion is the domain of the var, not an assumption on it: the candidates hold one value per class of values that anything can tell apart, so checking them checks every value. The argument follows.

A run depends on the value of a var only through the account names built from it. About such a name, only four things matter:

1. whether it is a valid account name (`assert_valid_account`);
2. which named account it is, if any. The named accounts are the ones a script or a property spells out, and `@world`, which the compiler compares every source with;
3. which forall patterns of the properties it matches;
4. which other names built from the vars it is equal to.

Take two assignments of the vars that agree on these four points for every name the script builds. The two runs are the same up to a renaming of the accounts nobody names. The initial balances are universally quantified, and a property (after forall expansion) treats two unnamed accounts that match the same patterns alike. So the property holds on one run exactly when it holds on the other, and one assignment per class is enough.

The renaming exists because of point 3. Map each name the first run builds to the name the second run builds from the same expression, and each named account to itself. By the four points this is one-to-one on a finite set of names, and it keeps the patterns each name matches. It extends to a renaming `π` of every account name that keeps the patterns too. Group the names by the exact set of patterns they match. A group is either infinite, and then the finitely many names already mapped leave two infinite remainders to pair up, or finite, and a one-to-one map from part of a finite set into itself extends to a renaming of the whole set. The second run starts from the balances `B ∘ π⁻¹`. It reads the same validity, the same `str_eq` results and the same balances as the first run, so it takes the same branches and posts the same amounts between accounts that correspond through `π`.

The candidates of an `account` var (`candidates.go`, `buildCandidates`):

- every named account, `@world` included;
- for every combination of patterns that an unnamed account can match, one made-up account, in as many copies as there are account vars so that the vars can hold different accounts of one class. The made-up names use segments `fresh0`, `fresh1`, ... that appear nowhere else. With the patterns `@a:*` and `@*:b` the classes are `fresh0` (neither), `a:fresh2`, `fresh4:b`, and the account `a:b` that matches both;
- every name an interpolation of the script can build from its own candidates, so that the var can be that very account (`$dst` equal to `@users:$id`).

The candidates of a `string` var used in an interpolation such as `@users:$id`:

- the ids that spell a named account through some interpolation of the script (`alice` for `@users:alice`, `vip:pool` for `@users:vip:pool`);
- one fresh id per combination of patterns that the built names can match, again in as many copies as there are such vars. Without a pattern this is one segment, `fresh0`. With `forall @u in @users:*` there is also `fresh1:fresh2`, which builds a name outside the pattern;
- the empty string, which stands for every string that is not a list of segments. Only `assert_valid_account` inspects such a string, and it fails on all of them.

The value is chosen per var, not per name, so `@users:$id` and `@wallets:$id` stay consistent. A `string` var that reaches no account name (metadata only) has the single candidate `""`.

Two restrictions keep point 4 simple, and `scanStrings` rejects a script that breaks them. An interpolated name has exactly one var, which fills whole segments: then the name is valid exactly when the var is a valid list of segments. And two different interpolations must never build the same name (`@users:$a` and `@users:$b:hold` can, with `$a = x:hold`): then two names of different vars are equal only when both vars go through the same interpolation and are equal, or when an account var holds the whole name, and both cases have a candidate. `scanStrings` finds the interpolations by following every string through the program without regard to control flow, which can only add interpolations.

A counterexample prints the value of each var, `$src = @world` or `$id = "vip:pool"`. A `fresh` name stands for any name that nobody spells out, and the replay runs the script on that very name. `TestCandidates` pins the lists; the tests of the next section are what show that they are enough.

### Encoding

A string register holds a guarded string: a list of alternatives, each a concrete string under a choice of candidates for the vars it was built from (`strings.go`). A constant is one alternative under the empty choice, so a script without `account` or `string` vars encodes exactly as before, byte for byte. `load_var<str>` gives one alternative per candidate; `add_string` is the product of the alternatives, dropping the pairs that give one var two values; `str_eq` is the disjunction of the choices under which the two sides are the same string, and still folds to a constant when both sides are constants; `assert_valid_account` is a fail site on the choices that give an invalid name.

Each path also remembers the choices it has ruled out: the invalid ones after `assert_valid_account`, and on each side of a branch on a `str_eq` that depends on one var, the candidates the other side takes. That is how the unbounded-overdraft arm, taken when the source is `world`, sees only the `world` alternative of `$src`.

A funds operation acts on every account its operand can name. `pull_account` reads the balance as an `ite` chain over the alternatives, computes one amount, and writes `bal(k) := ite(choice, bal(k) − amount, bal(k))` for each. A queue slot remembers the alternatives it was pulled from. `send_to_account` adds each take to `sent` of every source alternative and to `received` of every destination alternative, under their choices, and to `moved(a→d)` under both, skipping the pairs whose choices contradict each other. `save`, `balance` and `mark_rewind` are guarded the same way. The asset is never a var, so it stays a constant.

A property that names an account var is lowered the same way: `before($src, USD/2)` is the `ite` chain of `before` over the candidates of `$src`, and `$src == @world` is the choice of the `world` candidate (`prove/accounts.go`). To evaluate a property on a concrete run, `prop.BindAccounts` first replaces each account var by its value.

## Reading the output

`numscript prove internal/prove/testdata/cases/simple-send.num`:

```
internal/prove/testdata/cases/simple-send.num: touches @dest, @src in USD/2; success reachable: yes; failure reachable: yes

  ✓ enough_means_success         valid          10ms
  ✓ dest_credited                valid          8ms
  × src_never_negative           counterexample 8ms
  ✓ src_not_negative_on_success  valid          8ms
  ✓ conservation                 valid          6ms
  ✓ moved_all                    valid          6ms
  ✓ fails_below_100              valid          6ms

× src_never_negative: after(@src, USD/2) >= 0
  initial balances:
    | Account | Asset | Balance |
    | dest    | USD/2 | 0       |
    | src     | USD/2 | -1      |
  outcome: fails at instruction 20 `check_enough_funds($r9, $r2)`: missing funds
  atoms:
    after(@src, USD/2) = -1

6 valid, 1 counterexample
```

The header names the touched accounts and assets and answers two extra `check-sat`s, the model with `success` asserted and with `fails` asserted (`yes`, `no`, or `unknown` when the solver could not tell). Then one line per property with its status and the solver plus replay time, one block per property that is neither valid nor unknown, and the counts. A counterexample block shows the formula, the initial balances of every pair the model knows (property-only pairs included), the value of each var under `variables:` (`$n = -1`, `$src = @world`, `$id = "vip:pool"`, omitted for a script without vars), the outcome (`success`, or the failing IR instruction and the failure kind), and the value of each atom of the formula on the VM run.

| status | icon | meaning | exit |
| --- | --- | --- | --- |
| `valid` | ✓ | `unsat`: no initial balance falsifies the property | 0 |
| `counterexample` | × | `sat`; the VM replay agrees with the model on outcome and every total, and the property is false on the VM run | 1 |
| `unknown` | ? | the solver answered `unknown` (its time limit) | 2 |
| `tool-bug` | ! | the model and the VM disagree, or the property is true on the VM run: a bug in the prover, never a finding about the script | 3 |
| `solver-error` | ! | the solver could not be run or rejected the problem | 3 |

The exit code is the worst status over all properties, by precedence rather than by value: a tool or solver problem (3), then a counterexample (1), then an unknown (2), so a refutation is never reported as inconclusive. A `tool-bug` block prints "the prover's model does not match the vm; this is a bug in the prover, not in the script:" followed by each disagreement (`sent(@a,USD/2): model 30, vm 0`) or "the property holds on the vm run". Errors before any check (an unsupported script, an invalid property, no properties, a missing solver) go to stderr with exit 3.

`-o json` renders the same report for machines (trimmed here to two results):

```json
{
  "script": "internal/prove/testdata/cases/simple-send.num",
  "accounts": ["dest", "src"],
  "assets": ["USD/2"],
  "successReachable": true,
  "failureReachable": true,
  "results": [
    { "name": "dest_credited", "formula": "success => after(@dest, USD/2) == before(@dest, USD/2) + 100", "status": "valid", "durationMs": 8 },
    {
      "name": "src_never_negative", "formula": "after(@src, USD/2) >= 0", "status": "counterexample", "durationMs": 8,
      "counterexample": {
        "balances": [ { "account": "dest", "asset": "USD/2", "amount": 0 }, { "account": "src", "asset": "USD/2", "amount": -1 } ],
        "outcome": "fails",
        "failure": { "kind": "missing funds", "instruction": 20 },
        "atoms": { "after(@src, USD/2)": "-1" }
      }
    }
  ]
}
```

A counterexample of a script with vars also carries `"vars": { "n": -1, "src": "world" }`, by name without the `$`: a JSON number for a `number` var, a JSON string for an `account` or `string` var. For a script with `account` or `string` vars the header lists the named accounts and then `any account through $src, $dest`, while `"accounts"` in the JSON also lists the made-up `fresh` names. `successReachable`/`failureReachable` are `null` when unknown; `failure` is present only when `outcome` is `"fails"`; balance amounts are JSON numbers, atom values are strings; a `tool-bug` result carries `modelVmDiffs`, and a solver or replay error carries `error`.

Flags: `--prop` (repeatable) and `--props <file>`; `--solver z3|cvc5|<path>` (default `z3`; the executable's basename picks the arguments, `z3 -in -smt2 -t:<ms>` or `cvc5 --lang smt2 --tlimit=<ms>`, and any other executable is run with no arguments and must read SMT-LIB2 on stdin); `--timeout` (default `10s` per property, passed as the solver's own soft limit so it answers `unknown` instead of dying, with the process killed 2 s later; `0` disables both); `--max-alternatives <n>` (default 256) bounds the candidate values of an `account` or `string` var, and a script that needs more is unsupported; `--emit-smt <dir>` writes each property's complete problem to `<dir>/<name>.smt2`, `--emit-smt -` prints them to stdout under `; ---- <name>` headers. The emitted text ends at `(assert (not property))`; append `(check-sat)` to reproduce a verdict outside the tool.

## How the encoding works

Every initial balance is a free `Int` named `|before(@src,USD/2)|`, and every `number` var a free `Int` named `|var($n)|`, declared after the balances; `load_var<int>` reads it, so the var flows through the encoding like any register. An `account` or `string` var is a free `Int` of the same name that indexes its candidate values; [Account and string vars](#account-and-string-vars) describes them and what follows for strings and funds operations. The compiler's `VarsEncoder.Layout` says which ints pool slot each var fills (`encode.IRVars` names the slots of IR input), and a replay builds the `vm.Vars` payload from the model's values with `encode.VMVars`. The IR has only forward jumps, so text order is execution order and one pass over the instructions suffices: each state write (a register, a running balance, a queue slot, a total) becomes a `define-fun` named after what it writes and the instruction index, `$r9@18` or `|bal(@src,USD/2)@18|`, so the script is a DAG that reads like the IR. A conditional jump clones the state with the condition conjoined into its reach guard and parks the clone on the target label; a label merges the fallthrough and the parked edges, every differing value becoming an `ite` chain over the edges' reach guards. Constant folding in the term constructors is load-bearing: `str_eq("src", "world")` folds to `false`, which kills the `@world` arm outright, and `lt_int(0, 100)` folds to `true`, which collapses the `max(0, amount)` diamond, so the simple send has no merge at all.

`pull_account` with an overdraft reads `available = max(0, balance + max(0, overdraft))` and takes `available`, or `max(0, cap)` when the cap is smaller; without an overdraft (the `@world` arm) it takes `max(0, cap)` without reading any balance; with neither it is an unconditional failure. What it takes becomes a queue slot and is subtracted from the running balance. `send_to_account` drains the slots in pull order, each `take = ite(rem > 0, min(slot, rem), 0)` for a capped send and the whole slot otherwise, and adds the takes to `sent` of the slot's account, `received` of the destination and `moved(a→d)`; a send without a destination (`kept`) refunds the takes to the running balances and touches no total. `save` clamps the running balance (`max(0, bal − amount)` when it is positive, or `min(bal, 0)` for `save all`; a balance at or below zero is left as it is, so saving never forgives a debt) and nothing else; `balance` reads the running balance. `mark_push` opens a region and `mark_rewind` repays every slot pulled inside it, guarded by which push opened the region when a region's end is reached from several pushes (`oneof`). The VM fails closed when a pull is still queued at a `set_current_asset` or at the end of the run: the model has a fail site of kind `funds left in the queue` there, on the condition that some slot is positive (it folds away for compiled scripts, whose sends drain the queue). A failing instruction defines a flag `fail@20 = alive ∧ cond` and continues with `alive ∧ ¬cond`, so the flags of different sites are never true together and the counterexample names the first failure; `fails` is their disjunction and every output is masked by it: `sent(k) = ite(fails, 0, …)`, `after(k) = before(k) + (received(k) − sent(k))`. Portions are exact rational linear forms over Int terms, `c₁·t₁ + … + c₀` with rational coefficients, so `mul_portion` by a constant, `add_portion` and comparisons stay linear and `portion_to_int` is `(div (D·form) D)` with `D` the common denominator; the whole problem is `QF_LIA`.

The compiled `send [USD/2 10] (source = @src destination = @dest)` has the overdraft pull at index 18, `check_enough_funds($r9, $r2)` at 20 and `send_to_account(account: $r10)` at 22, and encodes to exactly this (`internal/prove/encode/__snapshots__/encode_test.snap`):

```smt2
(set-logic QF_LIA)
(set-option :produce-models true)
(declare-const |before(@dest,USD/2)| Int)
(declare-const |before(@src,USD/2)| Int)
; 18: $r9 = pull_account(account: $r6, cap: $r4, overdraft: $r7)
(define-fun available@18 () Int (ite (< |before(@src,USD/2)| 0) 0 |before(@src,USD/2)|))
(define-fun $r9@18 () Int (ite (< 10 available@18) 10 available@18))
(define-fun |bal(@src,USD/2)@18| () Int (- |before(@src,USD/2)| $r9@18))
(define-fun fail@20 () Bool (not (= $r9@18 10)))
(define-fun alive@20 () Bool (= $r9@18 10))
; 22: send_to_account(account: $r10)
(define-fun |bal(@dest,USD/2)@22| () Int (+ |before(@dest,USD/2)| $r9@18))

; outputs: the ledger applies nothing on failure
(define-fun fails () Bool fail@20)
(define-fun success () Bool (not fails))
(define-fun |sent(@dest,USD/2)| () Int 0)
(define-fun |received(@dest,USD/2)| () Int (ite fails 0 $r9@18))
(define-fun |after(@dest,USD/2)| () Int (+ |before(@dest,USD/2)| (- |received(@dest,USD/2)| |sent(@dest,USD/2)|)))
(define-fun |sent(@src,USD/2)| () Int (ite fails 0 $r9@18))
(define-fun |received(@src,USD/2)| () Int 0)
(define-fun |after(@src,USD/2)| () Int (+ |before(@src,USD/2)| (- |received(@src,USD/2)| |sent(@src,USD/2)|)))
(define-fun |moved(@src,@dest,USD/2)| () Int (ite fails 0 $r9@18))
```

Per property, `prove.Problem` appends `; property <name>: <formula>`, `(define-fun property () Bool …)` and `(assert (not property))`; the driver adds `(check-sat)` and a `(get-value …)` of every input and output. A pair a property names and the script never touches gets a free `before`, `after` equal to it and zero totals (`Problem.AddKeys`).

Three mechanisms keep the model honest. Every counterexample is replayed on the real VM, and a model the VM does not reproduce, or on which the property is not actually false, is a `tool-bug`, never a counterexample. Differential tests evaluate the model at concrete balances with `smt.Eval`, without a solver, and compare every output with `vm.Exec`: `encode/sweep_test.go` runs the spec corpus in `internal/interpreter/testdata/script-tests`, where 181 of 234 scripts encode (the rest use `asset`, `monetary` or `portion` vars, metadata, colors, scopes or scaling) and all 192 of their test cases agree, with the VM given the payload the compiler's own `VarsEncoder` builds from each case's vars (`Options.Candidates` adds the case's own account and string values to the candidates); `TestNumberVarsAgreeWithVM` runs six scripts where a `number` var drives an amount, a cap, an overdraft bound, a save and an arithmetic expression on 200 random (balances, vars) draws each, negative values included; `TestStringVarsAgreeWithVM` runs six scripts with `account` and `string` vars (plain sources and destinations, `oneof`, `save`, `balance()`, interpolations, an account var that can be an interpolated name) on 400 draws each over every candidate, `@world`, equal vars, multi-segment and invalid ids included; and `encode/funds_ir_test.go` does the same on hand-written IR for shapes the compiler never emits (a capped send smaller than the queue, a negative cap, an uncapped overdraft pull, an asset switch between pull and send, a queue left undrained, `kept` then send, `save` then pull). Finally `prove_test.go` cross-checks every `valid` verdict of the fixtures on 64 seeded random assignments of balances and vars (numbers in `[-200, 400]`, one in four drawn from `{0, 50, 100, 150}`; `account` and `string` vars from their candidates and from arbitrary values that no candidate list holds) run through the VM with the formula evaluated by `prop.Eval`, each forall expanded over the accounts of that run; counterexample models are not pinned, since they depend on the solver, but each must replay-confirm.

## Extension path

`number`, `account` and `string` vars are symbolic inputs (see [Decided for script vars](#decided-for-script-vars)). `TestGeneratedScriptsAgreeWithVM` still encodes 0 of 200 generated scripts: 184 declare an `asset` var, 5 a `monetary` var, and 11 overflow a register bank, so it needs asset-carrying vars or a generator option to leave them out. Next for vars: account names built from two vars (`@users:$a:orders:$b`) and interpolations that can build the same name, which need candidates chosen jointly for the vars; a join of string registers that differ, which hand-written IR can produce and the compiler does not.

Metadata reads become free symbols: `meta<int>` a free `Int`, `meta<str>` a free string that only `str_eq` against constants inspects, a finite case split per comparison. `forall`, `exists` and `sum` expand over the known accounts and assets as described under [Quantifiers](#quantifiers). Colors and scopes become extra dimensions of `encode.Key` (`problem.go` notes they are `""` in v1), with the property atoms growing matching arguments. Tagged monetary literals, `[USD/2 100]` as an int whose asset must match the atom it is compared with, are a typecheck rule rather than a new value.
