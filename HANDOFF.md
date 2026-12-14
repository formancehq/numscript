# Handoff: script vars in the numscript prover

> **Remove this file before merging.** It is committed on this branch only so that the work can continue from a Claude cloud session. Delete it in the last commit before the PR merges (`git rm HANDOFF.md`). The durable content belongs in `prove.md`.

## Goal

Make the prover (`numscript prove` and `numscript prove-system`) support scripts with `number` and `account` vars. Each var is symbolic: the prover checks every value of it. This is what makes realistic saved scripts provable.

## Where things are

- Branch `feat/prove-invariants`. Locally it lives in the worktree `~/Documents/dev/formance/numscript-invariants`; in a cloud session, use the repository checkout.
- Base: `origin/feat/prove`, which is numscript PR #219 (the single-script prover). On top of it, 3 commits:
  - `7a837f17` adds `prove-system`.
  - `9a834e51` records the design decisions.
  - `9d07b526` makes `number` vars symbolic (step 1).
- Read first:
  - `prove.md`: the sections "Quantifiers", "Systems: invariants of a closed set of scripts", and "Decided for script vars". The last one is binding, except its last bullet ("account vars are encoded by a case split … with a cap"), which decision 5 below supersedes.
  - `internal/prove/system.go`: `CheckSystem`, the induction loop, and `refute`, which does solve, replay on the VM, and confirm.
  - `internal/prove/encode/encode.go`: `prescan`, which rejects unsupported IR today; `step`; `setStr`; `finish`.
  - `internal/prove/encode/vars.go` (step 1): `checkVars`, `loadVar`, `IRVars`, `VMVars`.
  - `internal/prove/encode/replay.go`: `Replay` takes the `*vm.Vars` payload (step 1); `VMVars` fills the ints pool only and must learn the strings pool.
  - `internal/prove/prop/quant.go`: `Expand`, which expands `forall` over named accounts plus one generic account per pattern, named after the pattern (e.g. `users:*`, or `<any>`).

## Binding decisions (user, 2026-12-14)

1. **No assumptions on var values, ever.** A var ranges over every value the VM accepts. Expect real counterexamples with:
   - a negative `$n`;
   - `$id` containing `:`;
   - an account var equal to `world`, which mints money because `@world` has unbounded overdraft.
2. **Patterns:** `*` matches exactly one segment. Do not add `**`.
3. **`monetary`, `asset` and `portion` vars stay unsupported.** The error message should point to `number $n` with `[USD/2 $n]`. Portion vars stay rejected through step 2 (confirmed 2026-12-14); supporting them is a separate decision, because a symbolic fraction can make the arithmetic nonlinear.
4. **Properties may name vars:** `$n` as an int, `$src` as an account.
   - Allowed in a single-script `prop`, and in a new scoped form `step name on <script>: ...`, where `<script>` is the file base name.
   - Rejected in `inv` and in an unscoped `step`.
   - Done for `$n` in step 1 (a `prop.Var` atom). Step 2 adds `$src` as an account: it is not an int, so it needs its own handling in the parser, typechecker and `forall` expansion.
5. **One guarded encoding, no case enumeration (2026-12-14).** Each account or string var is a symbolic choice among finitely many candidate values, encoded once; the solver explores the aliasing. This supersedes the earlier "cap at 256 cases" decision. A `--max-alternatives` flag (default 256) only bounds the encoding size and fails as unsupported above it.

## How vars reach the IR and the VM (verified)

- `ir.LoadVar{Dest, Typ, Index}` reads `vm.Vars{StringsPool, IntsPool}` by index.
- `compiler.CompileToIR` returns a `VarsEncoder`. Its `Encode(map[string]string)` builds `vm.Vars` from the decls in declaration order: number goes to the ints pool, account to the strings pool. Step 1 added `VarsEncoder.Layout()`, which gives each var's name, type and pool slots.
- Done in step 1: `prove.Script.Vars` carries the layout, from `loadScript` in the tests and in the CLI. A `.ir` input names its vars `int<i>`/`str<i>` (`encode.IRVars`). Its `str<i>` vars have no declared type, so step 2 must decide whether to treat them as accounts.
- Account interpolation (`@users:$id`) builds the name with `OpAddString` and is followed by `ir.AssertValidAccount`. The VM rejects invalid names, so the encoder must model that failure as a fail site.

## Plan

### Step 1: int vars (done, 2026-12-14)

Done in the commit after `9a834e51`. What shipped beyond the plan below:
- `compiler.VarsEncoder.Layout()` gives the name → slots layout; `prove.Script` carries it as `Vars`, and `prove.Check` now takes a `Script`.
- `encode.Encode(instrs, vars, extraKeys, extraMoves)` rejects unsupported decls up front (monetary/asset with the `[USD/2 $n]` hint, portion, account "not supported yet", string). IR input names vars `int<i>`/`str<i>` (`encode.IRVars`).
- Vars are a new atom kind `prop.Var`, so `Atoms`, reports and lookups carry them; `prop.CheckKind` now takes the `Property`.
- `TestGeneratedScriptsAgreeWithVM` still encodes 0 of 200: 187 declare an account var. `TestNumberVarsAgreeWithVM` covers number vars instead.


- `LoadVar` with an int type becomes a free `Int` symbol named `var($n)`.
  - Declare it in `Problem.Text()` next to the `before(...)` symbols.
  - Add it to `InputNames`.
  - Read it back in `OutcomeFromValues`.
- Replay builds `vm.Vars` from the model values.
- Reports print the var values next to the balances: text report, JSON, and the system report.
- Property language: accept `$n` as an int atom. Typecheck it against the script's declared vars, and apply the kind rules from decision 4.
- Remove `LoadVar<int>` from the `prescan` rejection list.

Validation:
- Existing `encode` sweep tests: `TestGeneratedScriptsAgreeWithVM` should now encode some generated scripts. Today 0 of 200 are encoded, and 189 of the rejections are because of vars.
- Add fixtures with `number` vars: one where a negative `$n` is the counterexample, and one where `$n` appears in a property.

### Step 2: account and string vars, one guarded encoding

Decided 2026-12-14: one encoding per script, not one per aliasing case (decision 5). The solver explores the aliasing itself, in one call per property, and the problem grows with vars × candidates instead of exponentially.

Facts checked on the compiler (`numscript ir`):
- A plain `account $d` is `load_var<str>` with no `assert_valid_account` after it. `VarsEncoder.Encode` rejects invalid account names, so the var ranges over valid account names only.
- `@users:$id` needs `#![feature("experimental-account-interpolation")]`. `$id` is a `string` var, the name is built with `add_string` and checked by `assert_valid_account`. So `string` vars become symbolic too. A `string` var used only in metadata is harmless: metadata is not modeled.

Representation:
- A string register becomes a **guarded string**: a finite list of alternatives `(guard, concrete string)` whose guards are exclusive and cover the reach. A constant is one alternative guarded by `true`, so every script without vars encodes exactly as today, and the existing snapshot must not change.
- A string var is a free `Int` id `|var($d)|` with an alternative per candidate value, `id = i → value_i`, and an assert `0 <= id < n` (the only constraint, and it is the domain itself, not an assumption: decision 1 holds).
- Operations on guarded strings:
  - `add_string`: the product of the alternatives, guards conjoined, equal results merged.
  - `str_eq`: the disjunction of the guard pairs whose values are equal. It folds to a constant when every alternative is concrete and they agree, so `str_eq("src", "world")` still kills the `@world` arm.
  - `assert_valid_account`: a fail site whose condition is the disjunction of the guards of invalid alternatives.
  - A join at a label merges alternatives by value, guards or-ed with the edges' reach guards. This replaces today's "string register $rN takes different values on joining paths" rejection.
- Funds operations with a guarded account (`pull_account`, `send_to_account`, `save`, `balance`): one concrete `Key` per alternative, each read and write guarded. A read is `ite(g1, bal(k1), ite(g2, bal(k2), …))`, a write is `bal(ki) := ite(gi, new, old)` for every alternative. A queue slot records its guarded account, and a send adds each take to `sent`, `received` and `moved` per alternative pair, under the conjoined guards.
- The current asset stays a constant: asset-carrying vars stay rejected (decision 3).
- Keep a safety bound on the encoding: `--max-alternatives` on `prove` and `prove-system`, default 256 alternatives per string register (it bounds the `add_string` products). Above it, return `UnsupportedError` naming the register, the count and the flag, never a weaker answer.

Candidate values, the core of the soundness argument (write it in prove.md):
- Every account the scripts or the spec name, and `world` always (decision 1).
- Witnesses for the accounts no script names. Two unnamed accounts behave alike when they agree on: membership in every forall pattern, validity, the segment structure the interpolation prefixes see, and equality with the other vars. So one witness per class and per var is complete:
  - For each segment count used by a pattern, the product over positions of (the literals some pattern has at that position, plus a fresh segment), keeping the unnamed names and one per distinct membership vector. Pattern intersections are covered this way: `@a:*` and `@*:b` give the witness `a:b`.
  - One witness that matches no pattern (a segment count no pattern uses).
  - m copies of each class with fresh names, one per var, so all vars can be pairwise distinct as well as equal.
  - Witnesses are real valid account names (for example `fresh0`, `users:fresh1`), so replay can run them as they are.
- For a `string` var: the suffixes that make an interpolated name equal to a named account, a one-segment fresh value, a multi-segment fresh value (`fresh0:fresh1`, decision 1), and an invalid value (for example the empty string) so that `assert_valid_account` can fail. Choose the value of the var, not of each interpolated name, so that `@users:$id` and `@wallets:$id` stay consistent.
- `forall` expansion: the instances become the named matching accounts, the witnesses matching the pattern, and the generic account `g`. `g` is never a candidate, so it stays untouched by every run and keeps meaning "every other matching account". This replaces "g must be allowed to alias the var" in prove.md.

Reports and replay:
- A counterexample reads each id from the model and prints `$d = @users:fresh1`, with a note that a fresh name stands for any account no script names in the same class.
- Replay passes the concrete strings as the var values, through `VMVars` extended to the strings pool.
- Properties may name an account var, `$src`, wherever an account goes (`before($src, USD/2)`, `$src != @world`). In the guarded encoding an atom over `$src` is an `ite` over its alternatives. `prop.Expand` and the typechecker need the account form of a var: decision 4 still applies (single-script `prop` and scoped `step` only).
- IR input: its `str<i>` vars have no declared type. Treat them as `string` vars, so an `str<i>` reaching an account operand goes through `assert_valid_account` or is used directly. Decide whether the direct use must be restricted to valid names, and document it.

Validation:
- The guarded encoding with constant strings must produce byte-identical SMT for every existing fixture (`encode_test.snap`, and the spec corpus encodes the same 168 scripts plus the account-var ones).
- `TestGeneratedScriptsAgreeWithVM` should now encode most of the 187 generated scripts with an account var. Feed it the generated var values, plus random draws over the candidates including `world` and multi-segment ids.
- Extend the `system_test.go` random walk to draw account and string var values, including `world`, named accounts, fresh and multi-segment ids, and invalid ids.
- Mutation checks: drop a witness class (for example the multi-segment one) and confirm a fixture or the walk catches it; force a refuted verdict to "proved" and confirm the walk catches it.
- Update prove.md: "Decided for script vars" (implementation choices), Quantifiers ("With vars"), Supported scripts tables (the joining-paths string rejection is gone), and the encoding section.

## Environment gotchas

- The experimental CLI needs `NUMSCRIPT_EXPERIMENTAL_CLI=1`.
- Build with `go build -o dist/numscript ./cmd/numscript`. `dist/` is gitignored. The scratchpad does not allow running binaries.
- z3 is at `/opt/homebrew/bin/z3` on the local machine; in a cloud session, check `z3 --version` or use the Nix shell (`flake.nix`). Solver tests skip without z3 unless `NUMSCRIPT_REQUIRE_Z3=1`, so set it to be sure they ran.
- Expected noise:
  - `go vet ./...` reports 14 "unreachable code" warnings in the generated `internal/ir/internal/syntax/antlrParser`. They predate this branch.
  - The IDE shows "not in workspace" import errors for this worktree. `go build` is the truth.
- Run before handing back: `gofmt -l internal/`, `go test ./...`, and `go test ./internal/prove/prop -run '^$' -fuzz=FuzzParse -fuzztime=30s`.
- Wallet demo: in `internal/prove/testdata/system/wallet/` run
  `go run ../../../../../cmd/numscript prove-system wallet.spec deposit.num transfer.num fee.num withdraw.num`.
- No commit attribution lines. Do not push.


## Open questions for the user

None block step 2.
