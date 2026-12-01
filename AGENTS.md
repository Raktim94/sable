# Sable for coding agents

Sable compiles `.sb` source straight to a static x86-64 Linux executable (no gcc, no libc). Use this page as the quick reference
when writing Sable; the full details are in [docs/tour.md](docs/tour.md), [docs/language-spec.md](docs/language-spec.md) and the
generated standard library reference [docs/stdlib.md](docs/stdlib.md).

## Loop
```sh
go build -o sable ./cmd/sable            # once
sable check --json app.sb                # machine-readable diagnostics: code, span, expected/actual, help
sable explain E0210                      # what a diagnostic code means
sable run app.sb                         # build to a temp file and run
sable test                               # runs test_* functions in *_test.sb files
sable fmt                                # formats in place
sable doc all                            # signatures of the whole standard library
```
Fix errors by their `code` and `help` (some diagnostics carry `fixes`: byte-offset edits you can apply as is; `sable explain CODE` has a failing and a fixed example); warnings (`W0001` unused variable) never fail a build; silence one by naming the variable `_x`.

## As an MCP server
`sable mcp` speaks the Model Context Protocol on stdin/stdout, so an agent can use the compiler as tools: `sable_check` (diagnostics with `fixes`), `sable_run`, `sable_test`, `sable_format`, `sable_explain`, `sable_doc`. For Claude Code: `claude mcp add sable -- sable mcp`.

## Language in one screen
```text
import "std/http"                          // std modules; "other.sb" imports a file next to this one
struct User { id: Int, name: String }      // fields immutable unless `var`
enum Shape { Circle(Int), Rect(Int, Int) }
fn area(s: Shape) -> Int { match s { Circle(r) => 3 * r * r, Rect(w, h) => w * h } }   // match is exhaustive; arms take guards (`Circle(r) if r > 9 =>`), `Shape.Circle(r)` and nested patterns (`Painted(Red, Circle(0))`)
fn parse(s: String) -> Int! {              // T! = value or Error
    if !is_int(s) { return fail_code(400, "bad number: ${s}") }
    parse_int(s)
}
fn use() -> Int! { let n = parse("5")?; n * 2 }          // ? returns the error early (with a trace)
let u2 = User { ..u, name: "x" }           // struct update
fn divmod(a: Int, b: Int) -> (Int, Int) { (a / b, a % b) }   // tuples of 2 to 4: let (q, r) = divmod(7, 2); t.0 / t.1
let xs = [1, 2, 3]; let m: {String: Int} = {}; let o: Int? = none     // arrays, maps, optionals
if let v = parse("1") { ... } else e { println(err_msg(e)) }
let f = fn(x: Int) -> Int = x + 1          // closures capture let by value, var by reference
import "std/fmt"; format("%5d|%-6s|%.2f|%x", n, s, f, k)   // printf-style, checked at compile time
trait Shape { fn area(self) -> Int }; impl Shape for Circle { fn area(self) -> Int { 3 * self.r * self.r } }
fn total<T: Shape>(xs: [T]) -> Int { ... x.area() ... }      // static dispatch; c.area(), Circle.unit(), impl Show for Int, impl<T> Show for Box<T>
let shapes: [dyn Shape] = [Circle { r: 1 }, Rect { w: 2, h: 3 }]   // dyn Trait: any implementor, dispatched at run time
let n = find(xs, 3) ?? -1                  // `a ?? b`: optional with a default; Int?/Float?/Bool? work like String?
import "std/json"; json_encode(user); let u: User = json_decode(text)?   // any struct/enum/array/map/tuple, shape-checked
xs[1:3]  s[:5]  xs[2:]                    // slices of arrays and strings (copies, bounds-checked)
defer close_it(h)                          // runs when the block exits: fall-through, return, ?, break, continue; last-in first-out
```
Types: `Int` (64-bit, overflow panics), `U8 U16 U32 I8 I16 I32` (range-checked; `u8(n)`, `u8_wrap(n)`, `int(x)` convert; literals adapt to the context), `Float`, `Bool`, `String` (immutable bytes), structs, enums, `[T]`, `{K: V}` (K is Int, Bool, String, or a struct/enum/array of those, compared structurally),
`T?`, `T!`, function types, generics (`fn first<T>(xs: [T]) -> Option<T>`, inferred from arguments or the expected type).
Printing: `println(x)` works for any value (structs, enums, arrays, maps, tuples, Option, results); `debug_string(x)` returns the text.
Errors: `fail`, `fail_code(code, msg)`, `fail_err(e)`, `err_wrap(e, "context")`, `err_msg`, `err_code`, `err_trace`.
Ignoring a `T!` result is a compile error.

## Web service skeleton
```text
import "std/http"
import "std/router"
import "std/serve"

fn handle(req: String) -> String {
    let path = http_path(req)
    if route_is(req, "GET", "/users/:id") { return http_json(200, "{\"id\":\"${route_param("/users/:id", path, "id")}\"}") }
    http_text(404, "not found\n")
}
fn main() { serve(8080, 1, fn(r) = handle(r)) }     // port, worker processes, handler
```
For typed requests, a route table and middleware (rate limit, CORS, CSRF, body limit, bearer auth) use `std/web` (`let app = router_new(); route_get(app, "/u/:id", fn(r: Request) -> Response = resp_json(200, "{}")); web_serve(8080, 1, with_middleware(router_handler(app), [mw_security_headers, mw_rate_limit(100, 60)]))`).
AI apps: `std/llm` (`llm_chat`, `llm_claude`, `llm_stream` + `llm_next` for tokens) talks to Ollama/vLLM/LiteLLM or a local TLS proxy; see `examples/chat_app.sb`.
Streaming (SSE) responses: `resp_sse(fn() -> String? { ... sse_event("token", text) ... none at the end })`; a slow producer holds up its worker, so run several workers.
See `examples/todo_api.sb` (JSON API with state), `examples/ssr_app.sb`, `examples/http_server.sb`. Handlers are synchronous; scale with worker
processes. `serve` shuts down gracefully on SIGTERM/SIGINT (stops accepting, drains, exits 0); non-server programs can poll `catch_shutdown()` / `shutting_down()`. Use `std/session` for signed cookies/CSRF, `std/html` (`h()` escapes) for pages, `std/json` for bodies.

## Not available yet (do not generate code that needs these)
`U64`, threads, TLS, SQLite, WebSockets/SSE, namespaces/`pub`, a package manager.
Work around: a reverse proxy for TLS. PostgreSQL works through `std/postgres` (`pg_connect`, `pg_query(db, "select * from t where id = $1", [str(id)])`).
Each gap is tracked as an issue: https://github.com/Raktim94/sable/issues

## Rules when changing the compiler
`go vet ./... && gofmt -l . && go test ./...` must pass; every behaviour needs a program in `tests/programs/` (+`.out`) or
`tests/errors/`; regenerate `docs/stdlib.md` after std changes; keep the self-hosted lexer/parser (`selfhost/`) in sync with the Go ones. See CONTRIBUTING.md.
