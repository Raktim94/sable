# Changelog

## Unreleased
`sable mcp`: a Model Context Protocol server (stdio, newline-delimited JSON-RPC) with tools `sable_check`, `sable_run` (timeout and output caps), `sable_test`, `sable_format`, `sable_explain` and `sable_doc`. Closes #35.
Regex capture groups: `(...)`, `(?<name>...)`, `(?P<name>...)`; `re_match` (offsets), `re_captures`, `re_captures_all`, `re_group_index`, `re_replace_with` (`$1`, `${name}`, `$$`). Matching stays linear time (a priority-ordered Pike simulation over the leftmost-longest span). Closes #25.
Sized integers `U8 U16 U32 I8 I16 I32`: distinct types with context-typed literals (E0327 when out of range), same-type operators, range-checked arithmetic (panic, exit 101), explicit `u8(n)` / `u8_wrap(n)` / `int(x)` conversions, and support in structs, arrays, map keys, generics, printing and JSON. The assembler learned `shr`. `f([1, 2])` now types an array literal argument from the parameter. Closes #9 except `U64`.
`std/gzip`: pure-Sable DEFLATE and gzip. `inflate` handles stored, fixed and dynamic blocks with an output limit (decompression bombs are errors), `deflate` is LZ77 with the fixed Huffman code (stored fallback), `gzip_compress` / `gzip_decompress` check CRC-32 and length, and `mw_gzip(min_size)` compresses text-like responses for clients that accept gzip. Differentially tested against Go's compress/gzip at every level. Closes #21; part of #27 (zip and tar are still open).
`std/static`: `mw_static(root, prefix, max_age)` middleware serving files with MIME types, ETag and If-None-Match (304), single byte ranges (206/416), Cache-Control and index.html; unsafe paths are 400 and misses fall through to the routes. Part of #21 (gzip waits for #27).
`std/web`: typed `Request` / `Response`, a route table (`router_new`, `route_get/post/put/delete`, `router_handler`: 404, 405, params, `/*`), `web_serve`, and middleware (`with_middleware`, `mw_security_headers`, `mw_request_id`, `mw_log`, `mw_body_limit`, `mw_rate_limit`, `mw_cors`, `mw_csrf`, `mw_bearer`). Closes #23 and #37.
`sable check --json` diagnostics can carry `fixes`: machine-applicable edits (`{title, edits: [{start, end, text}]}`, byte offsets) for E0220 (`let` to `var`) and W0001 (rename to `_name`); a test applies them and rechecks. Closes #33 together with `sable explain`.
`sable explain Exxxx` prints a long-form explanation with a failing and a fixed example for the common codes (docs/explain.md; the test suite compiles every example). Part of #33.
Automatic JSON: `json_encode(x)`, `json_decode(text)`, `to_json(x)` and `from_json(j)` for any struct, enum, array, String-keyed map, tuple and optional, generated per type by the compiler (no reflection, no boilerplate). Decoding validates the shape and reports the path of the first mismatch (`tags: [1]: expected a string, found an integer`). `let x: T = f()?` now passes `T!` as the expected type to `f()`, so return-only type parameters infer through `?`. Closes #15.
Map keys can be Bool, structs, enums and arrays (of hashable parts), hashed and compared structurally; `Set<T>` works for them too. Float, function, map and optional keys are still E0295. Part of #11 (insertion-ordered maps landed with #49).
`T?!` parses and works: a result whose value may be `none` (`fn find(n: Int) -> Int?!`, `return none`). Closes #50.
Maps iterate in insertion order: `keys(m)` was hash order, which changed between runs (the hash seed is random per process); it is now the order keys were first inserted (re-setting a key keeps its place, remove + insert moves it to the end) and `println(m)` prints the same order instead of sorted. Closes #49.
Generic impls and bounds on types: `impl<T: Show> Show for Box<T>`, `impl<T> Box<T> { ... }`, `struct Labeled<T: Show>`, `enum Maybe<T: Show>` (E0322 on a violated bound, E0326 on a malformed generic impl). Completes #8 apart from specialised impls.
Trait objects: `dyn Trait` types (`[dyn Shape]`, parameters, returns, fields) with implicit conversion from any implementor and dynamic dispatch, built as a generated enum plus dispatch functions (E0325). Array literals now take their element type from the context: `let xs: [dyn Shape] = [a, b]`, `let o: [Int?] = [1, none]`. Part of #8.
`a ?? b` default operator for optionals (any `T?`), short-circuiting, lowest precedence; E0324 when the left side is not optional.
Value optionals: `Int?`, `Float?` and `Bool?` now work like `String?` (`none`, `== none`, `if let`, `while let`, struct fields, arrays, map values, generics `-> T?`, debug printing). They are boxed internally, so a present `0` is not `none`. `[1, none, 3]` infers `[Int?]`. E0203 now only rejects optional function types; closes #48.
`std/utf8`: `utf8_len`, `runes`, `rune_string`, `utf8_from_runes`, `utf8_chars`, `utf8_substr`, `utf8_reverse`, strict `utf8_valid`, `rune_upper`/`rune_lower` and `utf8_upper`/`utf8_lower` for Latin, Greek and Cyrillic; closes #26.
Slice syntax `xs[a:b]`, `xs[a:]`, `xs[:b]` on arrays and strings (bounds-checked copies); closes #47.
Traits with static dispatch: `trait`, `impl Trait for Type`, inherent `impl Type`, default methods, `self`, associated functions (`Type.f()`), `impl` on Int/Float/Bool/String, generic bounds `<T: A + B>` checked at instantiation (E0320-E0322). No trait objects or generic impl targets yet; part of #8.
`std/fmt`: `format("%5d|%-6s|%08.2f|%x|%q|%v", ...)`, printf-style with `%d %s %v %f %x %X %b %o %q %%`, flags `-0+ `, width and precision. The format string is a literal parsed at compile time, so a wrong verb or value count is error E0319. Float printing and `fmt_float` were already done; closes #13.
Match guards and qualified variants: `Circle(r) if r > 10 =>`, `_ if n < 0 =>`, `Shape.Circle(r)`; guarded arms do not count toward exhaustiveness. Nested patterns: `Painted(Red, Circle(0))`, `Some(Some(x))`, literals inside variant patterns, with exhaustiveness checked across the nesting; closes #10.
`defer call(...)`: deterministic cleanup. The call runs when the enclosing block exits on every path (fall-through, `return`, `?`, `break`, `continue`), last-in first-out; the deferred call must return nothing (E0318); closes #12.
`std/regex`: linear-time (Thompson NFA, no backtracking) regular expressions: `re_compile`, `re_test`, `re_find`, `re_find_all`, `re_replace`, `re_split`; closes #25 apart from captures.
Float printing is now the shortest text that reads back as the same Float (`0.1 + 0.2` prints `0.30000000000000004`, `1.0 / 3.0` prints `0.3333333333333333`), checked against Go's formatter on 20,000 random doubles (`TestFloatPrintingShortestRoundTrip`). `std/json` parses decimals correctly rounded (19.99 no longer reads as 19.990000000000002). New runtime-only intrinsic `fbits`.
Self-hosting stage 2: `selfhost/parser.sb` is a Sable parser producing the same syntax tree as the Go parser on every valid repo source (`TestSelfHostedParser`). The lexer library moved to `selfhost/lex.sb`.

## 0.2.0 (2026-11-09) - "usable" round
Language: closures (capture `let` by value), `if` / `if let` / `match` as expressions, literal match patterns, method-call syntax
(`xs.map(f)`), char literals, raw strings, struct shorthand, `for i, x in xs`, string ordering, string constants, `/=` `%=`.
Standard library: `std/str`, `std/math`, `std/test`, `std/crypto` (SHA-256, HMAC, base64), `std/session` (signed tokens, cookies, CSRF),
`std/net` + `std/httpc` (outbound TCP, DNS, plain-HTTP client), `std/time`, `std/log`, JSON floats.
Runtime: command-line arguments, stdin, `exit`, file operations, `list_dir`, kernel CSPRNG, constant-time compare, stack-overflow handler.
Servers: HTTP/1.1 keep-alive and pipelining (299k req/s on the test machine), request-smuggling-safe framing.
Tooling: `sable new`, `sable test`, `sable fmt`, source-snippet diagnostics, `install.sh`, release workflow, VS Code grammar.
Docs: a tour whose code is compiled by the test suite. Known gaps: see README "Honest caveats" and docs/STATUS.md.

## 0.1.0
Self-contained compiler (own assembler, ELF writer and runtime), structs, enums, generics, results, GC, epoll server.
