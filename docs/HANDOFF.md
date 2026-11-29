# Handoff: everything needed to continue Sable (written 2026-11-09, updated after the "make it usable" round)

Read this first in a new session. It is the single place that records how the project works, the conventions and pitfalls
learned, the measured numbers, and the detailed plan for the next round. Companion files: `docs/TODO.md` (ordered backlog),
`docs/STATUS.md` (what exists), `docs/adr/` (decisions), `docs/diagnostics.md` (error codes), `benchmarks/*/RESULTS.md` (numbers).

## 1. Owner requirements (from the conversation, in the owner's words, tidied)
- A **new native language** "Sable", not based on anyone else's toolchain: **no external dependencies** (no gcc/ld/libc/C runtime;
  the runtime is written in Sable). Repo name stays `sable` (https://github.com/Raktim94/sable, public, BSD-3-Clause).
- Goals: easy and cheap (few tokens) for AI to write; powerful; **memory-optimised**; fast CPU; GPU later; good for backend, SSR/SSG,
  APIs and front end; **highly scalable** (handle more users than anyone); **secure**; **best error handling and debugging**.
- Working style: make smart decisions, keep working without asking, long jobs are welcome. Save work to disk/repo (not only in
  chat memory). **Commit locally as you go; push to GitHub only when the owner says "push"** (they usually ask for push + README
  update at the end of a round). Never add Co-Authored-By/Claude trailers; commits use the owner's identity (Raktim / mail@raktimranjit.com).
- Honesty rules from the original brief: do not claim performance or security that is not measured; mark what is implemented,
  experimental, or missing; publish numbers including bad ones.
- Two logos are in `assets/` (wordmark `sable-logo.png`, icon `sable-icon-512.png`); the README header uses the wordmark.

## 2. Build, test, run
```sh
cd ~/Documents/Codex/2026-11-09/new-chat/sable
go build -o /tmp/sable ./cmd/sable          # compiler (Go 1.26). Dev convenience: path stored in /tmp/sable_path
go vet ./... && go test ./...               # ~6 s; the whole suite (see section 7)
sable run [-g] file.sb | build [-g] -o out file.sb | check [--json] file.sb | asm file.sb
go test ./internal/compiler -run xxx -fuzz FuzzFrontend -fuzztime 60s     # fuzz the front end
go build -o /tmp/loadgen ./benchmarks/load   # load generator used for benchmarks/load/RESULTS.md
```
Compiled programs need nothing installed. `objdump -d` / `nm` work on outputs (symbols emitted) and are the independent check of the assembler.

## 3. Architecture (internal/compiler, ~9.9k lines Go + Sable)
Pipeline: `Frontend` (driver.go: lex -> parse -> imports (loadAll) -> `Check`) -> `InlineSmall` (inline.go) -> `GenerateOpts` (codegen.go,
emits Intel-syntax text) -> `BuildELF` (asm.go: own x86-64 assembler + ELF64 writer) -> file `0755`.

- **lexer.go**: Go-style automatic `;` at newline; string interpolation `"${expr}"` is lexed into `INTERP` parts and re-lexed in the parser;
  hex/float literals; `..` range. **parser.go**: recursive descent, error recovery; noStructLit flag in `if`/`while`/`match`/`for` heads;
  `>>` split for `Box<Box<Int>>` (`closeAngle`); `pureTarget` decides which `x op= e` targets may be evaluated twice.
- **ast.go**: `Type` is a comparable value (`Kind`, `Name`, `Opt`); arrays/maps/results/function types encode element types in `Name` and keep
  global registries (`arrElems`, `mapElems`, `resElems`, `funcSigs`, `instInfos`). Add a new compound type the same way.
- **check.go**: global tables for structs/enums/funcs/consts/variants (variant names are global); `builtins` map (name -> params/ret/runtime symbol)
  and `intrinsics` map (unsafe, runtime-only, E0290 elsewhere). Tail-expression return rewriting, definite-return analysis, unused-result check,
  optional/result/array/map/float typing. Diagnostics carry the defining file (`ds.File` is switched per declaration).
- **generics.go + clone.go**: monomorphization. Generic decls are pulled out of the file lists by `extractGenerics` (must run before any struct
  registration); uses create instances (`instStruct/instEnum/instFunc`), cloned from the *unchecked* AST with `TypeRef.Fixed` substitution;
  function instances are queued in `c.pending` and checked after normal functions; inference is `unify`; a bare `None` has a "hole" enum type.
  Hard limit 2000 instances per compilation (E0302). Instance diagnostics get a "while compiling the generic instance ..." help.
- **inline.go**: inlines tiny single-expression functions (callee in `rt/` always; user callees only when not `-g`).
- **codegen.go**: stack-slot code generator, SysV registers for args (<= 6 params). Locals/temps live in `[rbp - 8*(i+1)]`; **GC pointers live in
  "root slots"** (a shadow-stack frame linked from `sable_rt_state+0`), so the collector is precise without stack maps. Fused compare-and-branch
  (`genCond`), immediate operands, inline checked division, wrapOk/TryExpr for results, `genMatch`, `genFor`, maps/arrays via runtime calls.
  Dead-function elimination (`emitReachable`) scans emitted text for `sable_*` symbols. `-g` adds a 3-word debug frame per user function (line updated per statement).
- **asm.go**: parses exactly the instruction forms the generator emits (see `instr`); fails loudly on anything else. Includes SSE2 scalar double ops.
  Layout: R+X segment (headers+code), R segment (rodata), RW segment (.bss, 8 KiB `sable_rt_state`), `PT_GNU_STACK` RW, ET_DYN (ASLR), section headers + symtab appended.
  **Adding an instruction**: add it to `instr`, then verify with `objdump -d` on a program using it (no `(bad)` bytes) and run the suite.

### Runtime ABI and object layout v2 (rt/*.sb, written in Sable)
- Process entry `_start` (generated) -> `sable_start` (= `rt_start`) -> `call_main` -> exit via `syscall 231`. No libc; all OS access is `sys(n,a,b,c,d,e)`.
- Functions named `rt_x` in files under `rt/` get the symbol `sable_x` (so generated code can call them). Intrinsics (`peek poke peek8 poke8 sys mmap_anon state_addr
  call_main str_addr to_str wmul unsafe_cvt`) are only legal under `rt/` (E0290). Runtime functions take/return `Int` (raw addresses) and must not hold
  GC pointers in locals across an allocation: multi-object helpers wrap allocations in `ST_INHIBIT` (GC off) -- see `rt_fail_code`, `rt_arr_push`, `map_grow`.
- Object cell (16-byte aligned): word0 = kind (3 bits: 1 struct, 2 string, 3 static string, 4 array, 5 raw buffer, 6 map) | mark (bit 3) | n << 8; 0 = free cell.
  Struct: word1 = pointer mask, fields from +16. String: bytes at +8, no NUL. Array: word1 = elements-are-pointers, word2 = len, word3 = raw buffer. Map: see rt/map.sb.
  Result object = struct `[ok, value, error]`; Error object = struct `[message, trace, code]`. Floats are raw IEEE bits in ordinary registers/slots.
- Heap: 256 KiB mmap'd blocks per 16-byte size class (<= 256 B), bump + per-class free lists rebuilt by sweep; larger objects get their own mmap (table). Mark-sweep,
  iterative mark stack, trigger = max(1 MiB, 2x live). Env: `SABLE_GC_STRESS=1` (collect on every allocation), `SABLE_GC_STATS=1`, `SABLE_GC_THRESHOLD=<bytes>`.
- State block word offsets are the `ST_*` consts in `rt/core.sb` (codegen hard-codes only offsets 0 = shadow stack top and 8 = debug top, 16 = debug file, 32 = main is fallible).

### Standard library (internal/compiler/std/*.sb, embedded; `import "std/x"`)
`http` (parse requests, url_decode, headers, responses with security headers, `safe_rel_path`), `html` (`h()` escapes), `json` (strict parser, depth 64, 1 MiB, ints only),
`serve` (epoll loop: `serve(port, workers, handler)`; 10k conns/worker, 15 s idle, 1 MiB body, no keep-alive), `tensor` (CPU Float tensors), `list`, `option`.
Examples: `examples/{hello,http_server,ssr_app,ssg_site,epoll_server}.sb`.

## 3b. What changed in the "make it usable" round (read with section 3)
- **Closures**: `Lambda` AST node; `checkLambda` synthesizes a `FuncDecl` (appended to `c.file.Funcs`, name `lambda_N`) whose first parameter is the
  hidden closure pointer `$env`. Captures: immutable symbols by value; a captured `var` is marked `Symbol.Boxed` and lives in a 1-field heap cell (codegen `newBox`, reads/writes deref the cell; the closure copies the cell pointer) (`c.lams` stack + `lookup` threading through lambda boundaries).
  A function value is now a **GC struct `[code, captures...]`** (`TFunc` is `IsRef`); calls pass it in `rdi` and shift real args by one (`passArgs(args, 1)`),
  max 5 declared params (E0313). Named functions used as values get a heap closure pointing at a register-shifting stub `sable_fv_<name>` (`gen.fvWrapper`).
  Parameter types are inferred from context via `preLambda` (let annotation, return/tail, assignment, struct fields, array elements) and
  `checkOpenLambdas`/`lamWantGeneric` (call arguments, including generics: lambdas are checked after the other arguments bind type parameters).
- **Expressions**: `IfExpr{S *IfStmt}` and `MatchExpr{M *MatchStmt}`; `tailConvert` turns a trailing `if`/`match` statement into a value in value-returning
  functions/lambdas/branches; `checkValueBlock` + `joinBranches` give branches one type (context type via `Want`, else first concrete). Codegen: `genIf(s, value)`,
  `genMatch(s, value)`, `genValueBlock`. `match` also takes Int/String/Bool literal patterns (`MatchArm.Lits`, `|` alternatives).
- **Method-call syntax** (UFCS): `CallValue.UFCS` holds the rewritten `Call`; `exprBase.checked` makes `checkExpr` idempotent (the compound-assign target node
  is shared, and UFCS re-uses already-checked argument nodes). Inliner replaces such nodes by their `UFCS` call.
- **Runtime/OS**: `rt/os.sb` (args, stdin, exit, file ops, list_dir, getrandom-based `random_int/random_hex`, `consttime_eq`); `_start` installs a SIGSEGV/SIGBUS
  handler on an alternate stack (`sable_segv`, exit 101 + message) — requires `SA_RESTORER` or the kernel kills the process instead.
  **`_start` must keep rdi/rsi (argc/argv) intact for `sable_start`** (a past regression: syscalls in `_start` clobber them).
- **std**: `str` (split/join/trim/replace/...), `math`, `test` (assert_eq...), JSON floats (`JFloat`), `serve` with HTTP/1.1 keep-alive + pipelining and
  smuggling-safe framing (rejects Transfer-Encoding / duplicate Content-Length). `http_response` no longer sends `Connection: close`; `serve` closes when the
  client asks, speaks HTTP/1.0, or the response lacks Content-Length. Tests that read to EOF must send `Connection: close` (see `httpGet` helper).
- **Tooling**: `cmd/sable/{main,tools}.go`: `new`, `test` (discovers `test_*` in `*_test.sb`, generates a `main` dispatching on env `SABLE_TEST`, one process per test),
  `fmt` (`internal/format`, conservative re-indenter, raw-string/char-literal aware), `version`. Diagnostics print a source snippet with carets (`Diagnostics.Sources`).
  `docs/tour.md` code blocks are compiled by `TestTourCompiles`. `install.sh`, `.github/workflows/release.yml` (untested until a tag is pushed), `editors/vscode`.
- Small syntax: char literals (`'a'` -> Int), backtick raw strings, `P { x, y }`, `for i, x in xs`, string `< <= > >=`, `/=` `%=`.
- **Testing layers added**: `random_test.go` (random Int programs vs a Go reference interpreter; `SABLE_RANDOM_N=4000 SABLE_RANDOM_FIRST=1000` for a soak, a 4000-program soak passed),
  `random_data_test.go` (arrays/strings/maps/GC vs a Go model, half under GC stress), `TestTourCompiles` (docs/tour.md blocks), `TestStdlibReferenceIsCurrent`
  (**after changing anything under internal/compiler/std/ or the builtins table run `go run ./cmd/sable doc reference > docs/stdlib.md`**).
  Bugs these found: inliner dropped trapping arguments; quadratic string building in the JSON parser (80 s for 700 KB); `passArgs` GC-root bug.
- **Security hardening done**: keep-alive framing rejects Transfer-Encoding / duplicate Content-Length; randomised map hash seed (`SABLE_HASH_SEED` pins it);
  JSON/base64/url_decode/http_header/http_query are linear time (use `join_strings`, `string_from_bytes`, `index_from`); `s = s + x` in loops is still quadratic for users (documented).
- Other new pieces: `sable doc`, `sable lsp` (diagnostics only), `std/{str,math,test,crypto,session,net,httpc,time,log}`, OS builtins in `rt/os.sb`, string consts, CI fmt check.
- Pitfall: runtime (`rt_`) functions take GC pointers as `Int` parameters, which are NOT roots. `passArgs` must keep ref-typed argument values in rooted temporaries across the call (a "skip the temp" optimisation broke `GC_STRESS` runs; only non-ref single args take the fast path).
- Pitfall (again): `pkill -f <pattern>` killed the calling shell. Use `pgrep -x name` / PIDs.

## 4. Conventions that keep the suite meaningful
- Every program in `tests/programs/*.sb` needs `.out` (stdout) and optionally `.exit`; the harness runs it normally, under `SABLE_GC_STRESS=1` (except `deep_list`),
  and as a `-g` build. Every file in `tests/errors/*.sb` lists the exact expected codes as `// expect-error: Exxxx` comments (one per expected diagnostic, in order).
- New diagnostics get a stable code in `docs/diagnostics.md`; never reuse codes. Highest used so far: E0316 (see the file).
- Performance/safety claims must be backed by a measurement committed under `benchmarks/`.

## 5. Pitfalls learned (do not repeat)
- `.gitignore` once contained a bare `sable` and hid `cmd/sable`; it is now `/sable`. Check `git ls-files cmd` after changing ignores.
- `pkill -f <pattern>` inside a bash command kills the calling shell (pattern appears in its own command line). Kill by PID.
- `go vet` can leave the shell cwd elsewhere; always `cd` to the repo root at the start of a command, and never end a chain with `cd ../..`.
- Python-based multi-file patching with exact-text `str.replace` breaks after `gofmt` realigns struct fields/map literals; re-grep the exact text first.
- GNU-as-style symbolic `.set` constants were parsed as memory operands; frame geometry is substituted textually instead (still true: `.Lf<id>_ro/_b/_sz` placeholders in genFunc).
- Process-wide registries (`arrElems`, `instInfos`, ...) accumulate across compilations in one process (tests): never base per-compilation limits on their size.
- `struct` registration must see generics already extracted (`extractGenerics` first in `Check`).
- Wrapping multiply is required for hashing (`wmul`); ordinary `*` traps on overflow by design.
- The harness prints runtime panics to stderr; stdout-only `.out` files plus `.exit 101` are used for panic tests.

## 6. Measured numbers (single machine, 12 cores; see benchmarks/)
- Memory vs the earlier C-runtime version: 1M-node list 64 MB -> 31 MB; 400k strings + garbage 88 -> 50 MB; hello-world binary 13 KB static.
- fib(40): 0.64 s (Go 0.46 s, C -O2 0.21 s). Allocation-heavy code ~30% slower than the C runtime was (no register allocation; inliner recovered part).
- SSR page server (blocking, pre-fork): 49k req/s @1 worker, 121k @12. Epoll server: 59k @1, 122k @4 (64 clients); at 3000 clients/4 workers 113k req/s, 0 errors,
  p99.9 123 ms, versus blocking server 86k req/s, 3,456 errors, p99.9 1.9 s.
- Fuzzing: two short runs (45 s + 40 s, ~60k inputs) found nothing; this is not evidence of robustness, only a smoke test. CI config runs a 60 s fuzz.

## 7. Test inventory
`go test ./...` covers: all `tests/programs` (normal + GC stress + `-g`), all `tests/errors`, deterministic asm output, hardened-binary properties (static, NX, no
interp/dynamic), build+run with an **empty PATH** (`TestNoExternalToolchain`), debug trace exactness, HTTP/SSR/SSG/epoll servers over real sockets (incl. 3000 idle
connections and a split request), plus `FuzzFrontend` seeds. Not covered by a test: idle-timeout sweep (15 s), SSE/keep-alive (not implemented), TLS (not implemented).

## 8. Detailed plan for the next round (in recommended order; items 1 and part of 3 are done, see 3b)
_Still open and most valuable next: TLS decision, database driver (needs a throwaway Postgres to test against; docker was not usable without sudo), threads, closures capturing `var`, traits/`impl`, register allocation, sized ints, tuples._
1. ~~Closures with captures (A10)~~ DONE (by-value captures; capturing `var` done via boxed cells, A10b). Original notes: Design: capture by value for immutable `let` locals and by reference for `var` via heap "cells" is the safe rule; simplest first
   version = capture by value only (reject captured `var` with a clear error). Representation: a function value becomes a pointer to a heap object `[code, captured...]`
   (a struct-like object with a pointer mask) so the GC traces captures; calls pass the closure object in a hidden first argument (`rdi`); named functions get a tiny
   wrapper or a static closure object. Lambda syntax suggestion: `|x| x * 2` or `fn(x: Int) -> Int { ... }`. Touches: parser (lambda), checker (free variable analysis,
   `funcSigs`), codegen (closure object build, indirect call convention change for ALL function values), runtime (none), generics unify (unchanged).
2. **Register allocation** (E1/E2). Plan: (a) assign up to 5 hot scalar locals/params per function to callee-saved registers `rbx r12-r15` (save/restore in dedicated frame
   slots in prologue/epilogue; only non-GC types qualify); (b) keep binary-op left operands in callee-saved temps across calls; (c) then a real typed IR with linear scan.
   Expected gain from (a)+(b) is modest (maybe 20-30% on fib); the larger wins are inlining larger functions and avoiding the store/load of every temporary.
   Validation: the whole suite + objdump + `benchmarks/` numbers. Assembler needs r12/r13 care only if used as memory bases (not planned).
3. **HTTP keep-alive + chunked responses + SSE** (C10) in `std/serve`/`std/http`; per-connection state already exists (`Conn`). Add a test for the idle-timeout sweep.
4. **Threads** (D5-D8): per-thread shadow stacks (`ST_TOP` becomes thread-local via `fs`/TLS block), GC safe points + stop-the-world, channels, structured concurrency.
   Large; do after closures because tasks need closures. Until then scale with workers + epoll.
5. **TLS**: no custom crypto. Options: bundle a vetted implementation compiled to Sable? (large) or terminate TLS at a reverse proxy and document it. Owner decision needed.
6. **Traits/methods** (`impl`, `x.f()`), sized ints (`U8 I32 U64`), `Float` consts, `match` as expression, nested patterns, `const` strings, modules/visibility, `sable fmt`, `sable test`, LSP.
7. **GPU/AI** (F-series): first check `nvidia-smi`/driver presence on this machine (not checked yet). Plan: FFI-free path via the CUDA *driver API* needs dlopen of libcuda (no libc!) -> would require
   our own dynamic loading or talking to /dev/nvidia* directly (very hard); realistic first step is ONNX/GPU serving through a separate sidecar process over a socket, documented honestly.
8. **Quality**: longer fuzz runs; fuzz/stress the Sable runtime (allocator, GC, maps) with randomized programs; random-program differential test (normal vs GC stress vs `-g`).
9. **Open owner decisions**: license (none chosen, all rights reserved); name clearance for "Sable" (SableCC/SableVM exist; not legally cleared); TLS strategy; whether to publish publicly.

## 9. Quick reference: files worth opening first
`internal/compiler/codegen.go` (genFunc, genExpr/genRaw, genCond, passArgs), `check.go` (Check, checkCall, checkExpr), `generics.go`, `asm.go` (`instr`, `BuildELF`),
`rt/gc.sb` (alloc_cell, mark, sweep), `rt/core.sb` (state offsets, output, panics), `std/serve.sb`, `compiler_test.go` (harness), `docs/TODO.md`.
