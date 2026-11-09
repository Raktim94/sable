# ADR 0001: Implement the bootstrap compiler in Go

Status: accepted (2026-11-09). Reversible.

**Context.** The preliminary research (`language_research.md` §6) recommends Rust, and LLVM as an initial backend. On the
development machine used for this run there is no Rust toolchain, no LLVM tools (`clang`, `llc`, `opt`; only `libclang`
shared libraries) and no passwordless `sudo`. Go 1.26, `gcc`, GNU `as` and `ld` are present.

**Decision.** Write the compiler front end and code generator in Go. Sable is still an independent language: its own
syntax, type checker, semantics and code generator. Go is only the *implementation* language of the compiler.

**Consequences.** Fast iteration, a single static compiler binary, no install step. Trade-offs: no LLVM optimiser (see
ADR 0002), and a possible later port or self-hosting. The front end (lexer/parser/checker/AST) is deliberately plain so a
rewrite in Rust or Sable is mechanical. Revisit when the language stabilises (Phase 7+).
