# Bytecode Verifier

`vm.Verify` is a static pass over a `vm.Program`. A nil result means the
execution loop cannot read out of bounds or crash on that program.

It is **opt-in**. `Exec` does not call it, and neither does `compiler.Compile`:
the VM assumes its own compiler's output is well formed, and paying for a full
static pass on every compile would make that assumption cost something. The
assumption is earned by tests instead — see [What keeps it
honest](#what-keeps-it-honest).

Run it on any program that did not come out of `ir.Assemble` in this process:
anything read from a file, a wire, or a cache.

```go
program, err := vm.DecodeProgram(bytes)
if err != nil { ... }
if err := vm.VerifyWithVars(program, vars); err != nil { ... }
result, execErr := vm.Exec(ctx, vm.NewVm(program), vars, store)
```

`Verify(p)` checks the program alone. `VerifyWithVars(p, vars)` also checks that
`vars` carries every variable the program loads — a program that reads a
variable is only safe against the vars it will actually be given, so a caller
that passes vars should use the second form.

## What it checks

| Check | What it prevents |
|---|---|
| Instruction stream decodes end to end | A truncated multi-word instruction, whose ext word `Exec` reads past the end of the stream |
| Every opcode is known | `Exec` falling through to its `default` arm |
| Const-pool indices are in range | `Op_LoadInt`/`Op_LoadStr` indexing past the pool |
| Jumps land on an instruction boundary | Landing on an ext word, whose ignored opcode byte would then be decoded as an instruction |
| Register indices are below the bank's declared `MaxReg` | Indexing past a register bank — the banks are sized from those counts, so this is what makes the sizing safe |
| `nilReg` only in optional operands | Reading register 255 where `Exec` dereferences unconditionally |
| Flag operands are 0 or 1 | `Op_MarkEnd` tests `A == 1`, so a 2 silently commits a region that meant to rewind |
| Definite assignment | Reading a register not written on every path reaching the instruction |
| The current asset is set before it is used | A `send` or `pull` before any `set_current_asset` |
| A pull's destination does not alias its cap or overdraft | `funds.Pull` writes the destination before it reads the bounds on the bounded path: aliased, the cap no longer bounds the pull and the overdraft doubles the balance |
| Mark discipline (see below) | An `Op_MarkEnd` with no open mark, a send/save/asset change inside a region, a run ending with a region open |
| (`VerifyWithVars`) Var-pool indices are in range | `Op_LoadVar*` indexing past the pool, or dereferencing a nil `*Vars` |

Two properties come for free rather than as their own pass:

- **Type confusion.** A register's bank is part of its identity, so a slot
  written as an int and later read as a string is a read of a register that was
  never written. `ir.Typecheck` covers the same ground one level up, on the IR,
  where a register still has a name.
- **Termination.** Jump deltas are unsigned and relative to the following
  instruction, so a backward jump cannot be encoded. Every predecessor occurs
  before its target. The verifier can therefore check definite assignment and
  mark balance together in one forward scan.

### Mark discipline

The verifier tracks the number of open marks alongside the set of assigned
registers. It rejects a program if any of the following conditions hold.

- predecessors disagree on the depth at a join,
- an `Op_MarkEnd` runs at depth 0,
- an `Op_SendToAccount`, `Op_SetCurrentAsset` or `Op_Save` runs at depth > 0,
- the run can end (falling off the last instruction, or jumping past it) at depth > 0.

`ir/instr.go` asks emitters to keep this decidable ("never emit a mark op on
only one side of a branch").

The VM still enforces the same rules at execution time, via
`runstate.HasOpenMark()` and the `errSendWhileMarkOpen` /
`errSetAssetWhileMarkOpen` / `errSaveWhileMarkOpen` sentinels in `vm.go`:
`Exec` does not require a verified program.

**`internal/funds` must not be relaxed along with it.** The tree-walking
interpreter shares `RunState.MarkEnd` (see `interpreter.go`), and it is not
verified, so `ErrNoOpenMark` and the INVARIANT documented on `MarkEnd` stay.

## What it does not check

### Unbounded sources

`Op_PullAccount` with both cap and overdraft nil is statically decidable, but
it is a legitimate user-facing error (`InvalidUncappedSource`, "unbounded source
is not allowed here"), not a malformed program. Deliberately left to run time.

### Funds left in the queue

A pull debits its source at once; the posting only exists once a send drains the
queue. Funds still queued when `Op_SetCurrentAsset` runs would be posted under
the new asset, and funds still queued when the run ends are a debit that never
became a posting. Whether a capped send empties the queue depends on the
balances, so neither is decidable from the instruction stream: `Exec` checks
both at run time (`errSetAssetWithQueuedFunds`, `errEndWithQueuedFunds`, via
`runstate.HasQueuedFunds()`). Compiled numscript never trips them: every send
statement either pulls exactly what it sends (`Op_CheckEnoughFunds`) or sends
everything it pulled.

### Anything semantic

A verified program can still produce nonsense: allotment portions that don't sum
to 1, assets that don't line up across a pull and a send, postings that make no
business sense. The verifier is about the VM's own memory safety, and the fuzz
tests tolerate garbage output on purpose (`_, _ = vm.Exec(...)`).

### Totality of `Exec`

`Exec` is total only for callers that verified first. Making it unconditionally
total would mean verifying inside `Exec`, and paying for it on a path where the
bytecode is nearly always the compiler's own.

### Cost

The verifier decodes and checks one instruction at a time. Along straight-line
code it updates a 136-byte assignment bitset and a mark depth in place.
For each pending jump target it records the earliest jump source, including
jumps in unreachable code. Only reachable jumps contribute a snapshot of the
assigned registers and mark depth.

All jumps are forward. When the verifier decodes a two-word instruction, it
already knows every jump to the extension word and can reject those jumps.
At a valid target it merges the saved state with any reachable fallthrough
path and discards the entry. The amount of live state depends on the number
of distinct pending targets.

Decode errors take priority. Next come operand bounds and invalid jumps in
source order, then assignment errors, then mark errors. The verifier keeps
decoding after a bounds error because an earlier jump can land inside a
later instruction.

## What keeps it honest

The verifier is a second, independent model of what each opcode reads and
writes — `decodeInstr` mirrors, operand for operand, the matching arm of `Exec`.
Two models drift. Four things push back:

| Test | Property |
|---|---|
| `compiler.TestCompiledCorpusPassesVerify` | Every script in the corpus compiles to bytecode the verifier accepts |
| `vm.assembleIR` (all of `ir_test.go`) | Every IR-driven test program verifies, including sequences the compiler never emits |
| `vm.FuzzExec` | Arbitrary bytes: whatever verifies, `Exec` runs without panicking |
| `compiler.FuzzMutatedBytecode` | Corrupted real bytecode: same property, but close enough to valid to reach the deep checks |

An opcode added to `instruction.go` but not to `decodeInstr` is rejected as
unknown, so the corpus and IR tests fail loudly rather than silently skipping
it. That is the intended failure mode.
