# Numscript docs

Numscript is the DSL that Formance Ledger uses to describe transactions. This repository holds its parser, static analysis, interpreter, compiler, and VM, plus the `numscript` CLI and language server.

## Pages

- [WebAssembly binding](wasm-binding.md): run static analysis and execute scripts in a browser.

Older design notes are still at the repository root: [compiler-architecture.md](../compiler-architecture.md), [instruction-encoding.md](../instruction-encoding.md), [ir-textual-format.md](../ir-textual-format.md), [bytecode-verifier.md](../bytecode-verifier.md), and [differences-with-machine.md](../differences-with-machine.md).

## External variable limits

The VM stores external inputs in separate integer and string pools. A load instruction uses a 16-bit index, so it can address slots 0 through 65,535 in each pool. The compiler returns `CompilerCapacityExceeded` if a load would exceed that range.

A number uses one integer slot and a portion uses two (numerator and denominator). An account, asset or string uses one string slot. A monetary value uses one slot in each pool.

Each register bank has 255 slots. When a bank fills up, the assembler can free a slot by dropping an external input and reloading it when needed. A script can therefore use more than 255 inputs of one type. Computed values, including balance and metadata reads, still need registers until their last use. If no slot can be freed, compilation returns `CompilerCapacityExceeded`.
