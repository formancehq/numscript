# Numscript docs

Numscript is the DSL that Formance Ledger uses to describe transactions. This repository holds its parser, static analysis, interpreter, compiler, and VM, plus the `numscript` CLI and language server.

## Pages

- [Compiler feature policy](compiler-feature-policy.md) for Go hosts.
- [WebAssembly binding](wasm-binding.md): run static analysis and execute scripts in a browser.

Older design notes are still at the repository root: [compiler-architecture.md](../compiler-architecture.md), [instruction-encoding.md](../instruction-encoding.md), [ir-textual-format.md](../ir-textual-format.md), [bytecode-verifier.md](../bytecode-verifier.md), and [differences-with-machine.md](../differences-with-machine.md).
