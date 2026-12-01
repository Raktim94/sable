# Status (updated 2026-11-09, after the closures / expressions / tooling round)

What exists and is tested (all programs under `tests/programs` also run under GC stress and as `-g` builds; `go test ./...`):

| Area | State | Limits |
|---|---|---|
| Front end: lexer, parser, checker, JSON diagnostics | working; stable error codes (docs/diagnostics.md) | fuzzed only in short runs (45 s + 40 s) |
| Types | Int, Float, Bool, String, structs, enums, arrays, maps, optionals `T?`, results `T!`, function values, closures (`let` by value, `var` by reference), **generics**, **traits** (`impl`, `dyn`, bounds, generic impls), tuples, slices, `defer`, `format`; `if`/`match` as expressions with guards and nested patterns, method-call syntax; `T?` for every type with `??`; maps with structural keys; automatic JSON | sized ints U8-U32/I8-I32 (no U64), no Float/optional map keys, no specialised impls |
| Errors / debugging | `T!`, `fail`, `?` with traces, unused-result check, `panic`, `-g` stack traces | no error kinds / matching on type |
| Native toolchain | own x86-64 assembler + ELF writer, no gcc/libc; inliner; dead-function elimination; symbols for gdb/objdump | Linux x86-64 only; no register allocation (fib 0.64 s vs Go 0.46 s, C -O2 0.21 s) |
| Runtime (written in Sable) | size-class heap, mark-sweep GC (cycles), strings, arrays, maps, floats, math, files, sockets, epoll | single-threaded, non-generational, no weak refs/finalizers |
| Standard library (in Sable) | http, html, json, serve (epoll), tensor (CPU), list, option | JSON floats are approximate beyond 15 digits; tensors are plain loops; no TLS, no streaming |
| Scale | epoll event loop + pre-fork workers + HTTP/1.1 keep-alive: 299k req/s at 64 clients (keep-alive), 113k at 3000 clients without it, 0 errors (benchmarks/load) | no threads; no shared state across workers |
| Security | static PIE, NX stack, bounds/overflow checks, size limits, escaping helpers, E0290 confines unsafe intrinsics to the runtime, stack overflow caught (exit 101 + message) | no external audit; no stack canaries |

Tooling now: `sable new/run/build/test/fmt/doc/lsp/check/asm`, `std/test`, VS Code grammar (`editors/`), `install.sh`, release workflow.
Not started: threads, TLS, streaming/SSE, database drivers, ARM64, GPU/CUDA, ONNX/DLPack, LSP rename/references, package manager.
Ordered plan: docs/TODO.md. Measurements: benchmarks/.
