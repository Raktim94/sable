<p align="center">
  <img src="assets/sable-logo.png" alt="Sable" width="520">
</p>

<h3 align="center">A native, self-contained language for fast, memory-lean, secure servers and web apps.</h3>


Statically typed, garbage-collected, non-null by default, with errors as values. The compiler turns `.sb` source directly into a
static x86-64 Linux executable. **No gcc, no linker, no libc, no C runtime**: the assembler, the ELF writer and the runtime
(allocator, garbage collector, strings, sockets) are all part of this repository, and the runtime is written in Sable itself.

> **Status: v0.2, usable for small services, CLIs and static sites; not production-hardened.** It compiles and runs real programs,
> including HTTP/JSON servers with keep-alive, and is tested against a reference interpreter on thousands of random programs.
> Linux x86-64 only; no TLS, threads or database drivers yet. "Sable" is a working name and is not legally cleared.
> See [Status](#status) and [Honest caveats](#honest-caveats) for what works and what does not.

```text
import "std/http"
import "std/html"

struct User { id: Int, name: String }

fn page(u: User) -> String {
    http_html(200, html_page(u.name, "<h1>${h(u.name)}</h1>"))   // h() escapes: SSR is injection-safe by default
}

fn parse_age(s: String) -> Int! {                                 // Int! = an Int or an Error
    if !is_int(s) { return fail("not a number: ${s}") }
    parse_int(s)
}

fn double_age(s: String) -> Int! {
    let a = parse_age(s)?                                         // ? returns the error, adding "at double_age (file:line)"
    a * 2
}

fn main() {
    if let v = double_age("21") { println(v) } else e { println(err_trace(e)) }
}
```

## Quick start

Building the compiler needs Go 1.26+. **Compiling Sable programs needs nothing else.**

```sh
git clone https://github.com/Raktim94/sable && cd sable
go build -o sable ./cmd/sable                # or: sh install.sh  (builds and installs to ~/.local/bin)

./sable new myapp && cd myapp                # project with a web handler and tests
../sable test                                # run test_* functions in *_test.sb files
../sable run main.sb                         # serve on http://127.0.0.1:8080

./sable run examples/hello.sb                # compile to a temp binary and run it
./sable build -o hello examples/hello.sb     # 13 KB static executable
./sable run -g file.sb                       # debug build: panics print a stack trace with file:line
./sable fmt                                  # format; `sable fmt --check` for CI
./sable check --json file.sb                 # machine-readable diagnostics for tools and AI agents

go test ./...                                # full suite (also builds and runs programs with an empty PATH)
```

New here? Read the **[15-minute tour](docs/tour.md)**. For a realistic program see the
[JSON todo API](examples/todo_api.sb).

## What works today

| Area | Details |
|---|---|
| Language | `Int` `Float` `Bool` `String`, structs, enums with payloads + exhaustive `match` (also on Int/String/Bool literals, and as an expression), `if` / `if let` as expressions, **generics** (`Option<T>`, `fn map<T, U>`, inferred, zero runtime cost), **closures** `fn(x) = x * k` (capture `let` variables), method-call syntax `xs.map(f)`, arrays `[T]`, hash maps `{K: V}`, optionals `T?`, `if let` / `while let`, `for` over ranges and arrays, `const`, bit operators, string interpolation `"${x}"`, tail-expression returns, `import` |
| Errors | `T!` results, `fail`/`fail_code`, `?` propagation with automatic traces, `if let v = f() { } else e { }`; **ignoring a result is a compile error** |
| Safety | non-null by default, bounds-checked arrays/strings, overflow and divide-by-zero panic (exit 101), no unsafe code outside the runtime |
| Memory | precise, non-moving mark-sweep GC (cycles handled), 16-byte object headers, size-class heap: **about half the memory** of the earlier malloc-based runtime |
| Toolchain | own x86-64 assembler + ELF64 writer, small-function inliner, dead-function elimination, ELF symbols (works with `gdb`, `objdump`, `nm`) |
| Tooling | `sable new` / `run` / `build` / `test` / `fmt` / `check --json`; `std/test` assertions; stack overflow reports a clear error (exit 101) |
| Libraries (all written in Sable) | `std/list`, `std/str`, `std/math`, `std/option`, `std/json`, `std/http`, `std/html`, `std/serve` (epoll + keep-alive), `std/httpc` + `std/net` (HTTP client, DNS), `std/crypto` (SHA-256, HMAC, base64), `std/session` (signed tokens, cookies, CSRF), `std/time`, `std/log`, `std/test`, `std/tensor` |
| Testing | unit-style tests for the compiler, every program also under GC stress, fuzzing, and **differential tests**: random programs checked against independent Go reference models (arithmetic/control flow, arrays/strings/maps/GC) |
| AI foundation | `Float` + `exp`/`ln`/`sqrt`, `std/tensor` (CPU tensors: matmul, transpose, softmax, relu, dense layer) with shape errors as values; no SIMD/GPU yet, so slow |
| Data | `std/json`: strict JSON parser with depth/size limits and serializer (ints and floats) |
| Scale | `std/serve`: epoll event loop (thousands of connections per worker process, idle-timeout and size limits) + pre-fork workers; measured 113k req/s at 3000 concurrent clients with 0 errors |
| Web | `std/http` (request parsing, URL decoding, responses with security headers, path-traversal check), `std/html` (escaping), blocking TCP, per-connection timeouts, pre-fork workers (`fork_workers`) |
| Examples | HTTP server, server-rendered app ([SSR](examples/ssr_app.sb)), static site generator ([SSG](examples/ssg_site.sb)) |
| Diagnostics | stable error codes, exact ranges, expected/found types, help text, JSON output ([codes](docs/diagnostics.md)) |
| Security | static PIE (ASLR), non-executable stack, no dynamic loader; fuzz test for the front end; every test program also runs under GC stress |

## Measured (single machine, single runs; see [benchmarks/](benchmarks/))

- 1M-object linked list: 31 MB (was 64 MB with a malloc-based runtime).
- Recursive `fib(40)`: 0.66 s, versus 0.46 s for Go and 0.21 s for C `-O2`. Our code generator has no register allocation yet.
- SSR page server: ~49k requests/s with 1 worker, ~121k with 12 workers; the epoll server holds 3000 concurrent clients at 113k req/s with 0 errors (the blocking one dropped 3,456). Load generator shares the machine.
- Allocation-heavy code is currently ~30% slower than the earlier C-runtime version. No comparisons to other web frameworks yet.

## Status

| Area | State |
|---|---|
| Front end (lexer, parser, checker, diagnostics) | working; fuzzed only briefly (45 s run) |
| x86-64 backend + runtime | working, unoptimised (stack-slot code, no register allocation) |
| Traits / `impl` blocks, closures capturing `var`, sized ints, tuples, modules/visibility | not started (functions + method-call syntax cover most uses) |
| Threads, TLS, streaming/SSE, database drivers | not started (scaling today = event loop + separate worker processes) |
| ARM64, Windows, macOS | not started |
| Tensors, DLPack, ONNX Runtime, CUDA/GPU | not started |
| Language server, package manager, editor plugins | not started (a TextMate grammar is in `editors/`) |

The full ordered plan (about 100 items) is in [docs/TODO.md](docs/TODO.md); detailed status in [docs/STATUS.md](docs/STATUS.md).

## Documentation

- **[Tour of the language (start here)](docs/tour.md)**
- **[Handoff: architecture, conventions, pitfalls, numbers, next-round plan](docs/HANDOFF.md)**
- **[Standard library reference](docs/stdlib.md)** (generated by `sable doc`), [language reference](docs/language-spec.md) and [diagnostic codes](docs/diagnostics.md)
- [Design goals: AI-token efficiency, memory, CPU/GPU](docs/design-goals.md)
- [GC specification](docs/gc-spec.md), [concurrency design](docs/concurrency-memory-model.md), [security notes](docs/security-threat-model.md)
- Architecture decisions: [Go compiler](docs/adr/0001-compiler-in-go.md), [self-contained toolchain](docs/adr/0005-self-contained-toolchain.md), [GC](docs/adr/0003-gc-design.md), [name](docs/adr/0004-name.md)
- [Research notes](docs/research/) (sources not yet re-verified against official docs)

## Repository layout

```text
cmd/sable/                  command-line driver
internal/compiler/          lexer, parser, checker, inliner, code generator, assembler + ELF writer
internal/compiler/rt/       the runtime, written in Sable (allocator, GC, strings, I/O, sockets, start-up)
internal/compiler/std/      standard library written in Sable (http, html)
tests/programs, tests/errors, tests/debug    end-to-end programs and expected diagnostics
examples/  benchmarks/  docs/
```

## Honest caveats

- Performance claims are limited to the numbers above. The code generator is naive (no register allocation).
- The runtime and compiler have had no external audit. See [SECURITY.md](SECURITY.md).
- No TLS (terminate it at a reverse proxy or tunnel such as Caddy, nginx or Cloudflare Tunnel), no threads (scale with worker processes), no database drivers (use files, or a service over HTTP), x86-64 Linux only.
- No license has been chosen yet; until one is added, all rights are reserved by the author.

## Contributing

See [CONTRIBUTING.md](CONTRIBUTING.md). `go vet ./... && go test ./...` must pass; new behaviour needs a test program.
