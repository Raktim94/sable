# Status and remaining work (2026-11-09)

| Area | Implemented | Tested | Platforms | Limitations |
|---|---|---|---|---|
| Lexer/parser/AST | yes | 15 error-code tests | any (Go) | single file, no modules |
| Type checker | yes (Int/Bool/String/structs/optionals/enums+match) | error suite (20 cases) | any | no generics/traits; match is statement-only |
| JSON diagnostics | yes | schema check in tests | any | no auto-fix |
| x86-64 codegen | yes, naive | 11 programs, deterministic asm | Linux x86-64 | ~3.1x slower than gcc -O2 on fib |
| GC (mark-sweep, precise) | yes | all programs also under GC-stress | Linux x86-64 | single-threaded, non-generational |
| Errors: `T!`, `fail`, `?`, traces, unused-result check | yes | 3 programs + 5 error cases | any | no error kinds/matching by type yet |
| Debug mode (`-g`) stack traces | yes | exact-trace test, all programs re-run | Linux x86-64 | line granularity = statement; no debugger/DWARF yet |
| HTTP server example (blocking TCP) | yes | real-socket test under GC stress | Linux | one connection at a time, no TLS, no timeouts |
| Hardened binaries | yes | readelf test | Linux x86-64 | runtime itself unaudited |
| Deterministic cleanup (`using`) | no | - | - | planned |
| Threads/scheduler, collections, files, net | no | - | - | Phase 3 |
| HTTP/JSON/DB, tensors, GPU, FFI | no | - | - | Phases 4-6 |
| fmt, LSP, package manager | no | - | - | Phase 7 |
| ARM64, fuzzing, benchmarks suite | no | - | - | Phase 8 |

Phase 0 (docs): partial. Phase 1 (compiler): done for the v0.1 subset. Phase 2 (GC): core done; missing `using`, stats API depth,
pause metrics, memory limits.

## Next steps (in order)
1. Write the real research docs (verify claims against official docs; fill source-index).
2. Language: `Result`/`?` errors, match expressions, arrays/slices (bounds-checked), generics, modules, `using` cleanup.
3. Introduce a target-neutral IR; register allocation; ARM64 emitter; or LLVM when installable.
4. Threads: per-thread shadow stacks, safe points, scheduler, channels, structured concurrency.
5. Stdlib: HTTP, JSON, logging, config; one DB; example CRUD API.
6. Tooling: `fmt`, `test`, LSP; fuzz the front end; sanitizer builds of the runtime.
7. AI/GPU integration (tensors, DLPack, ONNX Runtime, CUDA) only after 1-5.
