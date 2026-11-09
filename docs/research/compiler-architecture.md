# Compiler architecture

Implemented pipeline (`internal/compiler`): lexer (Go-style automatic statement termination) -> recursive-descent parser with
error recovery -> checker (types, optionals, mutability, definite return) -> x86-64 assembly -> `gcc` assemble/link with embedded C runtime.
Every stage reports `Diagnostic`s with code, range, expected/actual, help.
Planned: name/module resolution, a typed target-neutral IR (explicit allocation, drop, error paths) between checker and backend,
register allocation, ARM64 emitter, debug info, incremental/parallel builds, formatter and LSP sharing the front end.
Decisions: ADR 0001 (Go), ADR 0002 (direct assembly; LLVM unavailable here). Revisit LLVM when installable: the main gain is
optimisation and ARM64, the cost is a large dependency and `gc.statepoint` integration work.
Measured weakness: naive stack-slot code is ~3.1x slower than `gcc -O2` on fib (benchmarks/RESULTS.md).
