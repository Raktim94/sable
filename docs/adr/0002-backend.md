# ADR 0002: Direct x86-64 assembly backend, linked with the system toolchain

Status: superseded by ADR 0005 (the gcc link step and C runtime are gone; Sable now assembles and writes the ELF itself). Linux x86-64 only so far.

**Decision.** Generate x86-64 assembly (Intel syntax) directly from the checked AST; assemble and link with `gcc`
(which drives GNU `as`/`ld`). Application code is never translated to C or JavaScript. The runtime (`sable_rt.c`) is C,
compiled by the same `gcc` call and linked in.

**Why not LLVM now.** LLVM development libraries are not installed and cannot be added without root. Emitting textual
LLVM IR would still need `clang`/`llc`, which are also absent.

**Honest costs.**
- Codegen is a naive stack-slot generator with no register allocation: measured ~3.1x slower than `gcc -O2` on recursive
  fib (benchmarks/RESULTS.md). An IR + optimiser is Phase 8 work.
- ARM64 is not implemented. Plan: introduce a target-neutral IR first, then two emitters (or LLVM) rather than a second
  AST walker.
- External dependencies: `gcc`, GNU `as`, `ld`, libc at build time. Runtime depends on libc (`malloc`, `stdio`).
- The C runtime is a bootstrap choice. Planned replacement: GC and scheduler written in a safe subset of Sable or Rust.
