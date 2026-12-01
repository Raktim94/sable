# Sable TODO (ordered roughly by priority). `[x]` = done and tested.

## A. Language core
- [x] Int/Bool/String, structs, optionals `T?`, `if let`, `while let`
- [x] enums with payloads + exhaustive `match`
- [x] arrays `[T]` (bounds-checked), `for` loops, ranges
- [x] results `T!`, `fail`, `?`, error traces, unused-result error
- [x] string interpolation `"${x}"`
- [x] `+=` `-=` `*=`, tail-expression returns, `fn f() = expr`
- [x] A1 `/=` `%=` compound ops
- [x] A2 `match` as an expression; `match` on Int/String/Bool values (`if`/`if let` as expressions too)
- [ ] A3 modules: `import "path.sb"` with per-file diagnostics
- [ ] A4 visibility (`pub`) and namespaced names
- [x] A5 float type (`Float`, 64-bit IEEE, no implicit conversions)
- [x] A6 sized ints `U8 U16 U32 I8 I16 I32` with explicit conversions (`U64` still missing: needs unsigned compare/divide)
- [x] A7 maps `{K: V}` (Int/String keys; sets: std/set)
- [x] A8 generics for functions, structs, enums (monomorphisation, inference, instance limit)
- [x] A9 traits/interfaces + impl blocks, methods `x.f()`
- [x] A10a function values (named functions, indirect calls)
- [x] A10 closures that capture `let` variables by value
- [x] A10b closures capturing `var` by reference (heap cells)
- [x] A21 method-call syntax `x.f(a)` = `f(x, a)` (UFCS)
- [x] A11 `Option<T>` for any type via generics (std/option); `T?` now covers Int/Float/Bool too (#48)
- [x] A12 tuples (2-4 elements), destructuring `let (a, b) = ...`, `t.0` access (sugar for generic structs)
- [x] A13a char literals `'a'` (Int code points)
- [ ] A13 UTF-8 string iteration, Unicode-safe `len`
- [x] A14 raw multi-line strings (backticks)
- [x] A15 constants `const X = 5`
- [x] A16a struct shorthand `P { x, y }`
- [x] A16 struct update `P { ..p, x: 1 }`
- [x] A17 nested match patterns, guards, literals in patterns
- [x] A18 `defer` / `using` deterministic cleanup
- [ ] A19 integer wrap/saturate/checked explicit ops
- [x] A20 `assert_eq` (std/test) + `sable test` (test_* functions in *_test.sb)

## B. Errors and debugging
- [x] stack traces on panics (`-g`), error traces through `?`
- [ ] B1 error kinds / typed errors, `match` on error code
- [x] B2 `err_wrap(e, "context")`
- [ ] B3 DWARF line info so gdb works
- [x] B4 source-line snippet + caret in text diagnostics
- [x] B5 `sable check --json` fix suggestions (E0220, W0001; more to add)
- [x] B6 warnings: unused variable (W0001); unreachable code and shadowing still open
- [x] B7 `sable explain E0210` long-form docs
- [ ] B8 allocation profiler `sable profile`

## C. Web: SSR, SSG, APIs
- [x] HTML escape built-in, file/dir writing, interpolation
- [x] C1 SSG example: build a multi-page site into `dist/`
- [x] C2 SSR example: server-rendered pages with escaping
- [x] C3 HTTP request parser (method, path, query, headers, body) with limits
- [x] C4 response builder, status helpers, content types
- [x] C5 router: std/router (`:param` segments, trailing `*`, `route_is`)
- [x] C6 JSON encode/decode: `json_encode(x)` / `json_decode(text)` generated per type (shape validation with error paths; no value-range schemas yet)
- [ ] C7 static file serving (helper `safe_rel_path` exists in std/http; no serve function yet)
- [x] C8 cookies, signed sessions/tokens, CSRF token helper (std/session)
- [ ] C9 template includes/layouts
- [x] C10a HTTP/1.1 keep-alive + pipelining in std/serve (TestKeepAlive; 299k req/s @64 clients)
- [ ] C10 chunked/streaming responses, SSE
- [ ] C11 TLS via a vetted library (no custom crypto)
- [ ] C12 WebSockets
- [x] C13a HTTP client over plain TCP (std/httpc, std/net DNS); [ ] C13 TLS client
- [ ] C14 OpenAPI generation from route declarations
- [ ] C15 WebAssembly target + small JS bridge (front end)

## D. Scale and concurrency
- [x] per-connection timeouts, pre-fork workers (`fork_workers`)
- [x] D1 load-test harness + published numbers (1 vs N workers)
- [x] D2 epoll event loop (std/serve; one worker holds thousands of connections; no keep-alive yet)
- [x] D3 graceful shutdown: catch_shutdown()/shutting_down(), std/serve drains on SIGTERM/SIGINT, supervisor forwards to workers
- [ ] D4 rate limiting + request size limits as library
- [ ] D5 threads with per-thread shadow stacks
- [ ] D6 GC safe points + stop-the-world across threads
- [ ] D7 channels, structured concurrency, cancellation, deadlines
- [ ] D8 worker pool + bounded queues (backpressure)
- [ ] D9 cgroup-aware CPU/memory limits
- [ ] D10 connection pool for DB clients
- [ ] D11 database drivers (SQLite first, then PostgreSQL)

## Z. Self-contained toolchain (owner requirement)
- [x] Z1 runtime written in Sable (raw syscalls, size-class heap, GC, strings, sockets)
- [x] Z2 own x86-64 assembler + ELF64 writer; gcc/as/ld/libc removed
- [x] Z3 memory layout v2 (16-byte headers; ~50% less memory)
- [x] Z4 test proving build+run works with empty PATH
- [x] Z5 ELF symbol table + section headers so gdb/objdump work
- [x] Z6 dead-function elimination (smaller binaries)
- [ ] Z7 generational GC / allocation fast path to win back the 2x allocation slowdown
- [ ] Z8 ARM64 assembler + ELF writer

## E. Performance
- [x] skip GC frame for pointer-free functions, peephole
- [ ] E1 typed IR between checker and backend
- [ ] E2 register allocation
- [x] E3 inlining of small functions
- [ ] E4 bounds-check elimination in `for`
- [ ] E5 constant folding
- [ ] E6 generational GC; large-object space; pause metrics
- [ ] E7 value-type structs inline (no heap)
- [ ] E8 arenas per request
- [ ] E9 ARM64 backend
- [ ] E10 benchmark suite vs Go/Rust/Node (published, reproducible)

## F. AI / GPU
- [x] F1a CPU `Tensor` (Float, row-major, shape-checked errors; std/tensor: matmul, transpose, add, relu, softmax, dense)
- [ ] F1 `Tensor` strides, dtypes (F32/F16/I8), views, device field
- [ ] F2 C-ABI FFI with pinning/handles
- [ ] F3 DLPack import/export
- [ ] F4 ONNX Runtime CPU inference
- [ ] F5 CUDA driver API: detect, alloc, copy, streams
- [ ] F6 GPU kernel launch of prebuilt PTX
- [ ] F7 model-serving example with batching

## G. Security and quality
- [x] hardened binaries, bounds checks, size limits
- [x] G1 fuzz front end (FuzzFrontend; only a 45 s run so far: 38k execs, no findings; longer runs TODO)
- [ ] G2 stress/fuzz the Sable runtime (allocator, GC, string ops) - there is no C runtime any more
- [ ] G3 `Untrusted<T>` boundary + generated validators
- [x] G4 secure random (`random_int`, `random_hex`), constant-time compare (`consttime_eq`), SHA-256/HMAC (std/crypto)
- [ ] G5 dependency lockfile + integrity (package manager)
- [x] G6 vulnerability reporting policy (SECURITY.md)
- [x] G7 CI workflow (test, vet, race)

## H. Tooling
- [x] H1 `sable fmt` (conservative re-indenter; not an AST pretty-printer)
- [x] H2 `sable test` runner
- [~] H3 language server: `sable lsp` publishes diagnostics; hover, completion, go-to-def not yet
- [ ] H4 package manager + manifest
- [ ] H5 `sable doc`
- [x] H6 `sable new` project template
- [ ] H7 MCP/agent tool interface
- [x] H8 syntax highlighting grammar (TextMate/VS Code) in editors/
- [ ] H9 playground
- [~] H10 `install.sh` (builds from source) + release workflow (untested until a tag is pushed)

## I. Docs and project
- [ ] I1 re-verify research sources against official docs
- [ ] I2 language tour / tutorial
- [ ] I3 LICENSE chosen by owner
- [x] I4 CONTRIBUTING.md, CODE_OF_CONDUCT
- [ ] I5 name clearance (trademark, domains)
