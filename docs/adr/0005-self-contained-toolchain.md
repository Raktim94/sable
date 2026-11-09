# ADR 0005: Self-contained toolchain (no gcc, no libc, no C runtime)

Status: **implemented 2026-11-09** (steps 1-4; verified by `TestNoExternalToolchain`, which builds and runs with an empty PATH). Accepted 2026-11-09 (owner requirement: "don't use external dependencies; memory-optimised").

Goal: `sable` is one static binary that turns .sb into a static Linux x86-64 ELF using only the Linux kernel ABI.

Steps (each lands only with the full test suite green):
1. Language: bit operators, inline checked division, `const`, and runtime-only unsafe intrinsics (`peek poke sys ...`).
2. Runtime rewritten in Sable (`internal/compiler/rt/*.sb`): syscalls, size-class heap, mark-sweep GC, strings, arrays, results, sockets.
   Memory layout v2: 16-byte struct header, 8-byte string header, no per-object malloc overhead, no `next` pointer; mmap'd blocks.
3. Own x86-64 assembler + ELF64 writer in the compiler replace `gcc`/`as`/`ld`.
4. Remove the system-toolchain path; tests assert no `gcc` is needed (run with PATH cleared).

Consequences: the runtime is as slow as our code generator until E1-E3 land; hardening flags from gcc (stack protector, RELRO)
no longer apply: replaced by static non-PIE-free design (static PIE, NX stack, no dynamic loader). Debuggability: `-g` traces remain.
