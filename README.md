<p align="center">
  <img src="assets/sable-logo.png" alt="Sable" width="520">
</p>

<p align="center">
  <a href="https://github.com/Raktim94/sable/actions/workflows/ci.yml"><img src="https://github.com/Raktim94/sable/actions/workflows/ci.yml/badge.svg" alt="CI"></a>
  <a href="LICENSE"><img src="https://img.shields.io/badge/license-BSD--3--Clause-blue.svg" alt="License: BSD-3-Clause"></a>
  <a href="CONTRIBUTING.md"><img src="https://img.shields.io/badge/PRs-welcome-brightgreen.svg" alt="PRs welcome"></a>
</p>

<h1 align="center">Sable: a native programming language and compiler for fast, memory-lean, secure web servers</h1>

<p align="center">
  Statically typed &middot; garbage-collected &middot; compiles to a tiny static x86-64 Linux binary &middot; <b>no gcc, no libc, no linker</b> &middot;
  runtime and standard library written in Sable itself
</p>


Statically typed, garbage-collected, non-null by default, with errors as values. The compiler turns `.sb` source directly into a
static x86-64 Linux executable. **No gcc, no linker, no libc, no C runtime**: the assembler, the ELF writer and the runtime
(allocator, garbage collector, strings, sockets) are all part of this repository, and the runtime is written in Sable itself.

> **Status: v0.2, usable for small services, CLIs and static sites; not production-hardened.** It compiles and runs real programs,
> including HTTP/JSON servers with keep-alive, and is tested against a reference interpreter on thousands of random programs.
> Linux x86-64 only; no TLS or threads yet; PostgreSQL works (`std/postgres`), SQLite does not. "Sable" is a working name and is not legally cleared.
> See [Status](#status) and [Honest caveats](#honest-caveats) for what works and what does not.

**Keywords:** Sable programming language, native compiler, self-contained compiler, no libc, static ELF binary, x86-64 assembler written from scratch,
garbage collector, memory-safe web server language, HTTP server, JSON API, epoll, errors as values, generics, closures, self-hosting compiler.

## Why Sable?

- **Tiny, dependency-free binaries.** `hello world` is a 13 KB static executable. The compiler contains its own x86-64 assembler and ELF writer, so there is no gcc, no linker and no libc to install, patch or audit.
- **Memory-lean.** A precise mark-sweep garbage collector with 16-byte object headers and size-class heaps: a 1M-object linked list takes 31 MB.
- **Secure by default.** Non-null types, bounds-checked arrays and strings, overflow and divide-by-zero panics, results you cannot ignore, HTML escaping in server-side rendering, seeded hash maps, and a web stack built with request-smuggling, slow-client and injection defences ([threat model](docs/security-threat-model.md)).
- **Batteries for web services.** HTTP/1.1 keep-alive server on epoll (about 299k requests/s on the test machine), JSON, HTTP client, sessions and signed cookies, SHA-256/HMAC, logging, a test runner, formatter and language server.
- **Small and readable.** Errors are values (`T!` with `?`), enums with exhaustive `match`, generics, closures, string interpolation. See the [15-minute tour](docs/tour.md).
- **Becoming self-hosted.** The lexer and parser are already written in Sable and produce exactly the same tokens and syntax trees as the Go bootstrap compiler on every source file in this repository ([progress](docs/selfhost.md)).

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
| Language | `Int` `Float` `Bool` `String`, structs, enums with payloads + exhaustive `match` (also on Int/String/Bool literals, and as an expression), `if` / `if let` as expressions, **generics** (`Option<T>`, `fn map<T, U>`, inferred, zero runtime cost), **closures** `fn(x) = x * k` (capture variables; `var` by reference), method-call syntax `xs.map(f)`, arrays `[T]`, hash maps `{K: V}`, optionals `T?`, `if let` / `while let`, `for` over ranges and arrays, `const`, bit operators, string interpolation `"${x}"`, tail-expression returns, `import` |
| Errors | `T!` results, `fail`/`fail_code`, `?` propagation with automatic traces, `if let v = f() { } else e { }`; **ignoring a result is a compile error** |
| Safety | non-null by default, bounds-checked arrays/strings, overflow and divide-by-zero panic (exit 101), no unsafe code outside the runtime |
| Memory | precise, non-moving mark-sweep GC (cycles handled), 16-byte object headers, size-class heap: **about half the memory** of the earlier malloc-based runtime |
| Toolchain | own x86-64 assembler + ELF64 writer, small-function inliner, dead-function elimination, ELF symbols (works with `gdb`, `objdump`, `nm`) |
| Tooling | `sable new` / `run` / `build` / `test` / `fmt` / `check --json`; `std/test` assertions; stack overflow reports a clear error (exit 101) |
| Libraries (all written in Sable) | `std/list`, `std/set`, `std/str`, `std/math`, `std/option`, `std/json`, `std/http`, `std/router`, `std/html`, `std/serve` (epoll + keep-alive), `std/httpc` + `std/net` (HTTP client, DNS), `std/crypto` (SHA-256, HMAC, base64), `std/session` (signed tokens, cookies, CSRF), `std/time`, `std/log`, `std/test`, `std/tensor` |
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
| Front end (lexer, parser, checker, diagnostics) | working; fuzzed only briefly (45 s run); lexer + parser also exist in Sable |
| x86-64 backend + runtime | working, unoptimised (stack-slot code, no register allocation) |
| `U64`, modules/visibility (`pub`) | not started (`U8`..`I32` done). Traits, `dyn`, generics, tuples, optionals everywhere and automatic JSON are done |
| Threads, TLS, streaming/SSE, SQLite | not started (PostgreSQL client done) (scaling today = event loop + separate worker processes) |
| ARM64, Windows, macOS | not started |
| Tensors, DLPack, ONNX Runtime, CUDA/GPU | not started |
| Language server, editor plugins | LSP (diagnostics, hover, go-to-definition, completion, outline; no rename or references yet), an MCP server for agents (`sable mcp`) and a VS Code grammar. No package manager |
| Self-hosting (compiler written in Sable) | lexer and parser done and verified against the Go ones; checker, code generator, assembler next ([plan](docs/selfhost.md)) |

The full ordered plan (about 100 items) is in [docs/TODO.md](docs/TODO.md); detailed status in [docs/STATUS.md](docs/STATUS.md).

## FAQ

**What is Sable?** A statically typed, garbage-collected programming language with its own compiler that produces static x86-64 Linux executables without gcc, libc or a linker. It targets web servers, JSON APIs, CLIs and server-rendered sites.

**How is it different from Go, Rust or Zig?** Sable's whole toolchain (assembler, ELF writer, runtime, GC, HTTP stack) is in this repository and the runtime is written in Sable. It is much younger and smaller: no threads or TLS yet, only a PostgreSQL driver, and slower generated code than Go or C (no register allocation).

**Is it production-ready?** Not yet. It is usable for small services, tools and static sites, has a large automated test suite and differential tests against reference models, but has had no external security audit. See [Honest caveats](#honest-caveats).

**Can I use HTTPS?** Terminate TLS at a reverse proxy or tunnel (Caddy, nginx, Cloudflare Tunnel). Sable has no TLS implementation yet.

**Which platforms?** Linux x86-64 only today.

**Is the compiler written in Sable?** Partly, on the way to fully: the lexer and parser are, and are tested against the Go versions. The rest of the compiler is still Go ([plan](docs/selfhost.md)).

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
- No TLS (terminate it at a reverse proxy or tunnel such as Caddy, nginx or Cloudflare Tunnel), no threads (scale with worker processes), PostgreSQL only (`std/postgres`, no TLS to the database), x86-64 Linux only.
- "Sable" is a working name and has not been legally cleared; it may change before 1.0.

## Contributing

Contributors are very welcome: this is an early project and almost every area is open (language features, standard library, tooling, docs, benchmarks).
Why Sable exists, with benchmarks and the full story: [the blog post](https://www.raktimranjit.com/blog/sable-programming-language-native-compiler-no-libc). Coding agents: read [AGENTS.md](AGENTS.md). Start with [CONTRIBUTING.md](CONTRIBUTING.md) and the issues labelled [good first issue](https://github.com/Raktim94/sable/labels/good%20first%20issue).
`go vet ./... && go test ./...` must pass; new behaviour needs a test program. Questions and ideas: [Discussions](https://github.com/Raktim94/sable/discussions).

## License

Sable is released under the [BSD 3-Clause License](LICENSE). Copyright (c) 2026 The Sable Authors.
