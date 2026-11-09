# Sable

**An experimental, statically typed, garbage-collected language that compiles to native code.**
Built for cloud services and AI-assisted development: non-null by default, explicit about failure, and
designed so compiler errors are readable by both people and coding agents.

> **Status: early prototype (v0.1).** A small but real compiler and garbage collector. It is **not** production-ready,
> and most of the long-term vision (threads, HTTP, databases, tensors, GPU) is **not built yet**.
> Sable is a working name and has not been legally cleared. See [Status](#status) for exactly what works.

```text
struct Node {
    var value: Int
    var next: Node?          // optional: may be `none`
}

fn sum(head: Node?) -> Int {
    var total = 0
    var cur = head
    while true {
        if let n = cur {     // unwrap safely, no null dereference possible
            total = total + n.value
            cur = n.next
        } else {
            break
        }
    }
    return total
}

fn main() {
    var head: Node? = none
    var i = 1
    while i <= 1000 {
        head = Node { value: i, next: head }
        i = i + 1
    }
    println(sum(head))       // 500500
}
```

## Quick start

Building the compiler needs Go 1.26+. **Compiling Sable programs needs nothing else**: no gcc, no linker, no libc. The compiler contains its own
assembler and ELF writer, and the runtime (allocator, garbage collector, strings, sockets) is written in Sable itself. Linux x86-64 only.

```sh
git clone <this repo> && cd sable
go build -o sable ./cmd/sable

./sable run examples/hello.sb            # compile to a temp binary and run it (hello is a 38 KB static executable)
./sable build -o hello examples/hello.sb # produce a native executable
./sable check --json examples/hello.sb   # machine-readable diagnostics
./sable asm examples/hello.sb            # inspect the generated x86-64 assembly

go test ./...                            # full test suite
```

## What is in the language today

| Feature | Details |
|---|---|
| Types | `Int` (64-bit), `Bool`, `String`, user `struct`s, `enum`s with payloads, `T?` optionals (for reference types) |
| Sugar | `for` over ranges/arrays, `while let`, tail-expression returns, `+=` `-=` `*=`, growable bounds-checked arrays `[T]` with `push`/`len`/indexing |
| Errors | `T!` results, `fail`, `?` with automatic traces, `if let v = f() { } else e { }`; ignoring an error is a compile error |
| Debugging | `sable run -g` prints a full stack trace with file:line on any panic |
| Security | fully static position-independent binaries (ASLR), non-executable stack, no dynamic loader or libraries, bounds-checked everything, size-limited I/O |
| Matching | exhaustive statement-form `match` on enums, checked at compile time |
| Safety | No nulls outside `T?`; `if let` to unwrap; immutable `let` by default, `var` to mutate; fields immutable unless `var` |
| Arithmetic | Overflow and division by zero **panic** (exit 101) rather than wrapping silently |
| Memory | Automatic: precise, non-moving mark-sweep GC that handles cycles and very deep structures |
| Control flow | `if`/`else if`/`else`, `while`, `break`, `continue`, `return`; the checker proves value-returning functions return on every path |
| Diagnostics | Stable error codes, exact line/column ranges, expected vs. found types, help text, JSON output ([codes](docs/diagnostics.md)) |
| Toolchain | Self-contained: own x86-64 assembler + ELF64 writer, runtime written in Sable, raw Linux syscalls, no libc, no gcc; deterministic output |

Example of an agent-friendly diagnostic (`sable check --json`):

```json
{ "code": "E0241", "category": "type",
  "start": {"line": 6, "col": 13}, "end": {"line": 6, "col": 14},
  "message": "cannot access a field of optional Node?; it may be `none`",
  "help": "unwrap first: `if let v = ... { v.v }`" }
```

## How the garbage collector is tested

GC bugs hide until an allocation lands at exactly the wrong moment. So every test program is compiled once and run twice:
normally, and with `SABLE_GC_STRESS=1`, which forces a full collection **on every allocation**. The outputs must match.
This already caught two real rooting bugs during development. Programs cover garbage cycles, live cycles, a
300,000-node linked list, string-heavy garbage, and allocation inside nested expressions.

Useful runtime switches: `SABLE_GC_STATS=1` (summary on exit), `SABLE_GC_THRESHOLD=<bytes>`, `SABLE_GC_STRESS=1`.

## Status

| Area | State | Notes |
|---|---|---|
| Lexer, parser, type checker | Working | Single-file programs, 20 error-code tests |
| x86-64 native backend | Working, **naive** | ~3.1x slower than `gcc -O2` on recursive `fib(40)` (0.66 s vs 0.21 s; Go: 0.46 s). One microbenchmark only. |
| Garbage collector | Working | Single-threaded, stop-the-world, non-generational |
| ARM64 | Not started | Needs a target-neutral IR first |
| Generics, modules, match expressions, error kinds | Not started | Next language milestones |
| `using` deterministic cleanup | Not started | |
| Threads, scheduler, structured concurrency | Design only | [docs/concurrency-memory-model.md](docs/concurrency-memory-model.md) |
| HTTP, JSON, databases | Not started | |
| Tensors, DLPack, ONNX Runtime, CUDA | Not started | Deliberately last |
| Formatter, language server, package manager | Not started | |
| Fuzzing, sanitizers, security audit | Not started | The compiler and C runtime are unaudited |

Full table, limitations and the ordered to-do list: [docs/STATUS.md](docs/STATUS.md).

## Design documents

- [Design goals: AI-token efficiency, memory, CPU/GPU](docs/design-goals.md) (with measurements and what is still a plan)
- [Language spec (implemented subset)](docs/language-spec.md)
- [Garbage collector specification](docs/gc-spec.md)
- [Concurrency and memory model (design only)](docs/concurrency-memory-model.md)
- [Security notes](docs/security-threat-model.md) and [benchmark methodology](docs/benchmark-methodology.md)
- [Diagnostic codes](docs/diagnostics.md)
- Architecture decisions: [compiler in Go](docs/adr/0001-compiler-in-go.md), [assembly backend](docs/adr/0002-backend.md),
  [GC design](docs/adr/0003-gc-design.md), [name](docs/adr/0004-name.md)
- [Preliminary research](docs/research/preliminary-research.md) (survey of languages and complaints; sources not yet re-verified)

## Repository layout

```text
cmd/sable/                 command-line driver
internal/compiler/         lexer, parser, AST, checker, codegen, driver
internal/compiler/runtime/ C runtime: allocator + garbage collector (embedded into the compiler)
tests/programs/            end-to-end programs with expected output (also run under GC stress)
tests/errors/              programs that must produce specific diagnostic codes
examples/  docs/  benchmarks/
```

## Honest caveats

- Memory is about half that of the earlier C-runtime version (e.g. 1M-node list: 64 MB -> 31 MB), but allocation-heavy code is ~2x slower until the optimiser exists (benchmarks/RESULTS.md).
- Performance claims are not made. The only measurement so far is one microbenchmark where Sable is slower than C and Go.
- Nothing here has been security-reviewed or fuzzed.

## Contributing

Issues and ideas are welcome. Run `go vet ./... && go test ./...` before sending changes. New language behaviour needs a
test program in `tests/programs/` (with a `.out` file) or an error case in `tests/errors/`.

## License

No license has been chosen yet; until one is added, all rights are reserved by the author.
