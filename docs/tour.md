# A tour of Sable

Sable is a small, statically typed, garbage-collected language that compiles straight to a static x86-64 Linux
executable. This tour takes about fifteen minutes. Every ```` ```sable ```` block below is compiled by the test suite
(`go test ./internal/compiler -run TestTourCompiles`), so the examples are known to type-check.

## Install and first run

```sh
git clone https://github.com/Raktim94/sable && cd sable
go build -o sable ./cmd/sable          # needs Go 1.26+, only to build the compiler itself
sudo install sable /usr/local/bin/      # optional
sable new hello && cd hello
sable test                              # runs app_test.sb
sable run main.sb                       # a tiny web server on :8080
```

Compiled programs need nothing installed: no libc, no linker, no runtime library. `sable build -o app main.sb`
produces one static file.

## Values and functions

```sable
fn square(x: Int) -> Int = x * x            // one-expression function

fn describe(n: Int) -> String {
    if n < 0 {                              // the last expression of a block is its value
        "negative"
    } else if n == 0 {
        "zero"
    } else {
        "positive, square ${square(n)}"     // "${...}" interpolates Int, Bool, String
    }
}

fn main() {
    let name = "Sable"                      // let = immutable
    var count = 0                           // var = mutable
    count += 2
    println("${name}: ${describe(count)}")
}
```

Types: `Int` (64-bit, overflow panics), `Float` (IEEE double, no implicit conversion: `float(i)`, `int(f)`), `Bool`,
`String` (immutable bytes). `Unit` is "no value". Statements end at a newline.

## Structs, enums and `match`

```sable
struct Point { x: Int, var y: Int }          // fields are immutable unless marked var

enum Shape {
    Circle(Int)
    Rect(Int, Int)
    Empty
}

fn area(s: Shape) -> Int {
    match s {                                // must be exhaustive; `match` is also an expression
        Circle(r) => 3 * r * r
        Rect(w, h) => w * h
        Empty => 0
    }
}

fn kind(n: Int) -> String {
    match n {                                // literals work on Int, String and Bool; `_` is the catch-all
        0 => "zero"
        1 | 2 | 3 => "small"
        _ => "big"
    }
}

fn main() {
    let p = Point { x: 1, y: 2 }
    p.y += 5
    println("${p.x},${p.y} ${area(Rect(3, 4))} ${kind(2)}")
}
```

## Arrays, maps, loops

```sable
fn main() {
    let xs = [3, 1, 2]
    xs.push(10)                              // method-call syntax: x.f(a) is f(x, a)
    var total = 0
    for x in xs {
        total += x
    }
    for i in 0..xs.len() {                   // ranges are end-exclusive
        total += xs[i]                       // indexing is bounds-checked
    }
    let ages: {String: Int} = {"ann": 31}
    ages["bo"] = 27
    println("${total} ${ages["bo"]} ${has(ages, "cy")} ${get_or(ages, "cy", 0)}")
}
```

`for i, x in xs` also gives the index; character literals like `'a'` are `Int` code points; backtick strings are raw
and may span lines; `P { x, y }` is shorthand for `P { x: x, y: y }`.

Arrays and maps are reference values (assignment aliases). Map keys are `Int` or `String`; iteration order is unspecified.

## Errors are values

`T!` means "a `T` or an Error". `fail("msg")` makes one, `?` returns the error to the caller (adding a trace
line), and ignoring a `T!` is a compile error.

```sable
fn parse_age(s: String) -> Int! {
    if !is_int(s) {
        return fail("not a number: ${s}")
    }
    let n = parse_int(s)
    if n < 0 || n > 150 {
        return fail_code(422, "age out of range")
    }
    n
}

fn double_age(s: String) -> Int! {
    let a = parse_age(s)?                    // on error: return it, tracing "at double_age (file:line)"
    a * 2
}

fn main() {
    if let v = double_age("21") {
        println(v)
    } else e {
        println("failed: ${err_msg(e)} (code ${err_code(e)})")
    }
    let shown = if let v = double_age("x") { "ok ${v}" } else e { "error: ${err_msg(e)}" }
    println(shown)
}
```

Bugs (index out of range, overflow, division by zero, `assert`, `panic`) stop the program with exit code 101.
Run with `sable run -g file.sb` to get a stack trace with file and line numbers.

## Optionals

Any type can be optional (`String?`, `Int?`, `Node?`, ...); `none` is its empty value.

```sable
struct Node { value: Int, var next: Node? }

fn sum(list: Node?) -> Int {
    var total = 0
    var cur = list
    while let n = cur {                      // binds the non-none value
        total += n.value
        cur = n.next
    }
    total
}

fn main() {
    let list = Node { value: 1, next: Node { value: 2, next: none } }
    println(sum(list))
}
```

`a ?? b` is `a` when present and `b` otherwise, and `Int?`, `Float?` and `Bool?` behave like the rest (a present `0` is not `none`):

```sable
fn find(xs: [Int], target: Int) -> Int? {
    var i = 0
    while i < len(xs) {
        if xs[i] == target { return i }
        i += 1
    }
    none
}

fn main() {
    println(find([5, 7, 0], 0) ?? -1)    // 2
    println(find([5, 7, 0], 9) ?? -1)    // -1
}
```

Use the generic `Option<T>` from `std/option` when you want `match` on `Some`/`None`.

## Generics and function values

Generic functions and types are monomorphised: no boxing, no runtime cost. Type arguments are inferred.

```sable
import "std/list"

struct Pair<A, B> { first: A, second: B }

fn swap<A, B>(p: Pair<A, B>) -> Pair<B, A> = Pair { first: p.second, second: p.first }

fn main() {
    let p = swap(Pair { first: 1, second: "one" })
    println("${p.first} ${p.second}")
    let k = 10
    let scaled = [1, 2, 3].map(fn(x) = x * k)        // closures capture `let` variables by value
    let evens = scaled.filter(fn(x) = x % 20 == 0)
    println("${scaled.len()} ${evens.len()} ${scaled.fold(0, fn(acc, x) = acc + x)}")
}
```

`fn(x) = expr` and `fn(x: Int) -> Int { ... }` are function values. Parameter types may be left out when the context
fixes them (an argument position or an annotated `let`). A closure captures `let` variables by value and `var`
variables by reference (the variable moves into a shared heap cell), so `fn(x) { total += x }` updates the outer
`total`. Function values take at most 5 arguments.

A counter that closes over a `var`:

```sable
fn make_counter() -> fn() -> Int {
    var n = 0
    fn() -> Int {
        n += 1
        n
    }
}

fn main() {
    let next = make_counter()
    println("${next()} ${next()} ${next()}")     // 1 2 3
    var sum = 0
    [1, 2, 3].each(fn(x) { sum += x })
    println(sum)
}

fn each(xs: [Int], f: fn(Int)) {
    for x in xs {
        f(x)
    }
}
```

## Traits and `dyn`

A trait names methods; `impl Trait for Type` implements them. Generic functions can require a trait, and a
`dyn Trait` value is any implementor, chosen at run time:

```sable
trait Shape {
    fn area(self) -> Int
    fn describe(self) -> String { "area ${self.area()}" }     // default method
}

struct Circle { r: Int }
struct Rect { w: Int, h: Int }

impl Shape for Circle { fn area(self) -> Int { 3 * self.r * self.r } }
impl Shape for Rect { fn area(self) -> Int { self.w * self.h } }

fn total<T: Shape>(xs: [T]) -> Int {                 // static dispatch, one copy per T
    var sum = 0
    for x in xs { sum += x.area() }
    sum
}

fn main() {
    let shapes: [dyn Shape] = [Circle { r: 1 }, Rect { w: 2, h: 3 }]   // mixed types behind one name
    for s in shapes { println(s.describe()) }
    println(total([Circle { r: 1 }, Circle { r: 2 }]))
}
```

`impl<T> Shape for Box<T> { ... }` implements a trait for a generic type, and `struct Labeled<T: Shape>` bounds one.

## JSON for any type

`json_encode(x)` and `json_decode(text)` work for structs, enums, arrays, maps, tuples and optionals with no
hand-written code; decoding checks the shape and names the path of the first mismatch:

```sable
import "std/json"

struct Item { name: String, qty: Int, note: String? }

fn main() -> Unit! {
    let text = json_encode(Item { name: "pen", qty: 3, note: none })
    println(text)                                        // {"name":"pen","note":null,"qty":3}
    let back: Item = json_decode(text)?
    println(back.qty)
}
```

## Streaming (Server-Sent Events)

`resp_sse` streams a response piece by piece: the function you give it is called for every next chunk and returns
`none` when the stream is over. This is what a chat page needs to show tokens as they arrive:

```sable
import "std/web"

fn main() {
    let app = router_new()
    route_get(app, "/events", fn(r: Request) -> Response {
        var n = 0
        resp_sse(fn() -> String? {
            n += 1
            if n > 3 { return none }
            sleep_ms(200)
            sse_event("tick", "number ${n}")
        })
    })
    web_serve(8080, 2, router_handler(app))
}
```

In the browser: `new EventSource("/events").addEventListener("tick", e => console.log(e.data))`. The producer runs in the
server loop, so give streaming services several worker processes.

## Standard library

Import what you need; everything is written in Sable and compiled into your program (unused functions are dropped).

| Module | What |
|---|---|
| `std/list` | `map filter fold any all sort reverse slice concat contains find_first first last range_of` |
| `std/str` | `split join trim replace repeat pad_left pad_right lines ends_with str_contains` (`to_lower`, `to_upper`, `starts_with`, `substr`, `index_of`, `len` are built in). Building a big string with `s = s + x` in a loop copies every time (quadratic); push the pieces into an array and `join` once |
| `std/math` | `abs min max clamp pow fmin fmax round fmt_float` (`sqrt exp ln floor ceil` are built in) |
| `std/option` | `Option<T>` with `Some` / `None`, `option_map`, ... |
| `std/json` | strict parser + serializer: `json_parse`, `json_stringify`, `json_get`, `json_str_or`, `json_int_or` (integers and floats) |
| `std/http` | request parsing (`http_method http_path http_header http_body http_query`), responses (`http_text http_json http_html http_redirect`), `path_seg`, `safe_rel_path` |
| `std/html` | `h()` escaping, `html_page`, helpers |
| `std/postgres` | PostgreSQL client: `pg_connect`, `pg_query` / `pg_exec` with `$1` parameters, transactions, `pg_pool_*` |
| `std/tz` | IANA time zones with DST (`tz_load("Asia/Kolkata")`, `tz_iso`, `tz_to_utc`), from the system tz database |
| `std/metrics` | Prometheus metrics, request metrics and trace-context middleware |
| `std/llm` | chat models over plain HTTP: `llm_chat`, `llm_claude`, token streaming with `llm_stream` / `llm_next` |
| `std/gzip` | `gzip_compress`, `gzip_decompress`, `inflate`, `deflate`, `crc32`, `mw_gzip` |
| `std/web` | typed `Request`/`Response`, route table, middleware (rate limit, CORS, CSRF, body limit, bearer auth, request ids) |
| `std/serve` | `serve(port, workers, handler)`: epoll event loop plus pre-fork workers |
| `std/crypto` | `sha256 sha256_hex hmac_sha256 to_hex base64_encode base64_decode base64url_*` (test vectors from NIST/RFC 4231/RFC 4648; no encryption, no TLS) |
| `std/session` | signed tokens (`issue_token`/`check_token` with expiry), `cookie_get`, `set_cookie`, `csrf_token` |
| `std/net` | `tcp_connect(host, port, timeout_ms)` with name resolution (dotted quad, /etc/hosts, DNS over UDP; IPv4 only) |
| `std/httpc` | HTTP/1.1 client over plain TCP: `http_get`, `http_post`, `http_request`; `https://` is refused (no TLS client) |
| `std/time` | `iso_time(unix_time())`, `weekday` |
| `std/log` | `log_info` / `log_warn` / `log_error`: timestamped lines on stderr (`eprintln` is the built-in) |
| `std/tensor` | CPU tensors (`matmul`, `softmax`, ...) |
| `std/test` | `assert_eq`, `assert_ne`, `assert_true` for `sable test` |

Files: `read_file`, `write_file`, `append_file`, `remove_file`, `list_dir`, `file_exists`, `mkdir_p`. Process: `args()`, `env`, `exit`,
`read_line()` / `read_stdin()`. Time: `now_ms` (monotonic), `unix_time`. Randomness: `random_int(n)`, `random_hex(bytes)` (kernel CSPRNG);
`consttime_eq(a, b)` compares secrets. Raw TCP: `tcp_listen`, `tcp_accept`, ...

## A web service

State lives in a value that the handler closure captures (maps and structs are references, so the closure sees
later changes). Full version with JSON and routing: [`examples/todo_api.sb`](../examples/todo_api.sb).

```sable
import "std/http"
import "std/serve"

struct Counter { var hits: Int }

fn handle(c: Counter, req: String) -> String {
    c.hits += 1
    match http_path(req) {
        "/" => http_text(200, "visit number ${c.hits}\n")
        "/health" => http_text(200, "ok\n")
        _ => http_text(404, "not found\n")
    }
}

fn main() {
    let counter = Counter { hits: 0 }
    serve(8080, 1, fn(req) = handle(counter, req))
}
```

With several workers each worker process has its own copy of the state (no shared memory between workers yet);
keep shared state in a database or file. HTTP/1.1 keep-alive and pipelining are supported.
Request size limits and idle timeouts are enforced by `serve`. `html_escape` / `h()` escape text for HTML so
server-rendered pages are injection-safe by default.

## Tests and formatting

A test is a function named `test_*` (no parameters) in a file named `*_test.sb`:

```sable
import "std/test"

fn double(x: Int) -> Int = x * 2

fn test_double() {
    assert_eq(double(21), 42)
}

fn main() {}
```

`sable test` builds each test file and runs every test in its own process, so a failing assertion shows a stack trace
and does not stop the others. (The `main` above is only needed here so the example is a complete program; `sable test`
adds its own.) `sable fmt` re-indents files; `sable fmt --check` is for CI.

## Tooling summary

```text
sable new <name>          project template with a test
sable run [-g] f.sb       compile to a temp file and run (-g: stack traces)
sable build -o out f.sb   static executable
sable test [-v] [path]    run tests
sable fmt [--check]       format
sable check --json f.sb   diagnostics as JSON (for editors and AI agents); error codes in docs/diagnostics.md
sable asm f.sb            generated x86-64 assembly
sable mcp                 MCP server for AI agents (check, run, test, format, explain, doc)
```

Environment variables for any compiled program: `SABLE_GC_STATS=1` prints collector statistics at exit,
`SABLE_GC_STRESS=1` collects on every allocation (finds memory bugs; slow), `SABLE_GC_THRESHOLD=<bytes>`.

## What is not there yet

Threads, TLS, streaming responses/SSE, 64-bit unsigned integers, SQLite and other non-PostgreSQL databases, Windows/macOS/ARM64 targets, a package
manager, namespaces/`pub`. See [STATUS.md](STATUS.md) and [TODO.md](TODO.md) for the full, honest list.
