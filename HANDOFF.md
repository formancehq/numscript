# Handoff: script vars in the numscript prover

> **Remove this file before merging.** It is committed on this branch only so that the work can continue from a Claude cloud session. Delete it in the last commit before the PR merges (`git rm HANDOFF.md`). The durable content belongs in `prove.md`.

## Goal

Make the prover (`numscript prove` and `numscript prove-system`) support scripts with `number` and `account` vars. Each var is symbolic: the prover checks every value of it. This is what makes realistic saved scripts provable.

Status: steps 1 and 2 are done. `number`, `account` and `string` vars are symbolic.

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

### Step 2: account and string vars (done, 2026-12-14, cloud session)

Done on branch `claude/pensive-curie-vhn8kj`, 3 commits on top of the merge with `main`:

1. `fix(prove): follow main` and `fix(compiler): classify assembler capacity errors again`. The merge with `main` left the branch broken: `ir.ErrProgramTooLarge` no longer exists, the VM now fails closed when funds stay queued (modeled as a new fail kind, `QueuedFunds`; `vm.ErrSetAssetWithQueuedFunds` and `vm.ErrEndWithQueuedFunds` are exported for it), and `capacityError` wrapped the wrong call in `compiler.Compile`.
2. `feat(prove): check scripts for every value of their account and string vars`.

prove.md is up to date: read "Account and string vars" (candidate values and the soundness argument, encoding) and "Decided for script vars".

What differs from the plan:

- **Guards are structural, not terms.** An alternative of a string is a concrete string under a choice `var = candidate` for each var it was built from (`encode/strings.go`). Contradicting choices are dropped without the solver, and each path remembers the choices it ruled out (`assert_valid_account`, a branch on a `str_eq` of one var).
- **A join of string registers that differ is still rejected** ("takes different values on joining paths"), as before. The compiler never emits it. Supporting it needs guards that mix path conditions with choices.
- **Restrictions that keep the candidates complete**, each rejected as unsupported: an account name built from two vars (`@users:$a:$b`); two different interpolations that can build the same name (`@users:$a` and `@users:$b:hold`); a var that does not fill whole segments. See `checkTemplates` and `templateOf` in `encode/candidates.go`.
- **`world` and the named accounts**: the candidates include every account the scripts or the properties spell out. With `account` or `string` vars the typo check on account names in properties is off.
- **IR input**: an `str<i>` var is a `string` var. It can be an account operand only after `assert_valid_account`; a direct use is rejected ("assert_valid_account must check it first"). It cannot be named in a property.
- **`TestGeneratedScriptsAgreeWithVM` still encodes 0 of 200**: every generated script also declares an `asset` or `monetary` var (decision 3), or overflows a register bank. `TestStringVarsAgreeWithVM` covers account and string vars instead.
- `Options.Candidates` (encode) adds concrete values to a var's candidates. The differential tests use it to run given payloads.

Validation done:

- Existing snapshot unchanged; the spec corpus encodes 181 of 234 scripts (was 168), 192 cases agree with the VM.
- Fixtures: `account-var`, `interpolated`, `mixed-vars`, `invalid-id` in `testdata/cases`; `testdata/system/p2p`.
- The fixture cross-check and the system random walk give the vars arbitrary values outside the candidate lists and check each forall on every account of the run.
- Mutation checks, each caught by a test other than `TestCandidates`: no multi-segment witness, one copy per class, no interpolated names for account vars, no invalid id, no pattern classes, no named-derived ids, narrowing swapped, guards dropped in pull and send, `assert_valid_account` dropped, a refuted verdict forced to "proved".
- Not run in the cloud session: `golangci-lint` (the installed binary is built with Go 1.25 and refuses the module) and `just generate` (no `antlr4`). Run `just pre-commit` locally: the `Dirty` CI job was failing on the PR before this work.

### Next steps

- Review the restrictions above against real saved scripts: two-var account names are the most likely one to matter.
- `portion` vars: still a pending decision (decision 3).
- A generator option to leave out asset-carrying vars would make `TestGeneratedScriptsAgreeWithVM` useful.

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
- No commit attribution lines. Do not push from the local worktree; a cloud session pushes to its own `claude/...` branch only.


## Open questions for the user

None block step 2.
