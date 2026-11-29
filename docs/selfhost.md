# Self-hosting: writing the Sable compiler in Sable

Today the compiler is Go (about 10,000 lines) and the runtime and standard library are already Sable. The goal is a compiler
written in Sable that compiles itself. The route is bootstrapping: the Go compiler is "stage 0" and builds each Sable component;
each component must match the Go one exactly (checked by tests) before it replaces it.

| Stage | Component | Go size | State |
|---|---|---|---|
| 1 | Lexer (`selfhost/lexer.sb`) | 450 lines | **done**: identical tokens, positions and automatic semicolons on all 135 repo sources (`TestSelfHostedLexer`) |
| 2 | Parser + AST (`selfhost/parser.sb`) | 1,400 | **done for valid programs**: same syntax tree (s-expression dump) as the Go parser on all 136 error-free repo sources, including itself (`TestSelfHostedParser`). Still Go-only: error recovery and diagnostics with spans; the tree is a generic `Node` (kind, text, kids), a typed AST comes with the checker |
| 3 | Checker, generics, closures, inliner | 3,500 | next; compare diagnostics (`tests/errors` already lists the expected codes) |
| 4 | Code generator | 1,300 | compare emitted assembly text byte for byte |
| 5 | Assembler + ELF writer (`selfhost/asm.sb`, ~1,000 lines) | 900 | **done**: byte-identical executables to the Go assembler on all 74 sampled programs, plain and `-g` (`TestSelfHostedAssembler`); assembles hello world in 8 ms |
| 6 | Driver, formatter, test runner, LSP | 800 | formatter **done** (`selfhost/fmt.sb`, identical output to the Go formatter on every repo file and on mangled variants, `TestSelfHostedFormatter`); driver, test runner and LSP still Go |

Then: build the Sable compiler with Go (stage 1 binary), use it to build itself (stage 2), and require stage 2 == stage 3 output.
Go stays in the repository only as the bootstrap seed. Missing language features that will matter on the way: a faster string
builder, sum types with many variants (fine today), and good compile times for a ~10k-line Sable program (untested).
