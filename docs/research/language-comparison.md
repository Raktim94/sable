# Language comparison

**Evidence labels:** [V] documented behaviour, [S] survey (self-selected respondents), [C] community complaint (anecdote),
[P] proposal for Sable, [H] unproven hypothesis. Sources: see `source-index.md`; **not re-verified in this run.**
Selection is purposive, not a ranking.

| Language | Strength worth keeping | Recurring problem | What Sable does about it | Status in Sable |
|---|---|---|---|---|
| C | native control, stable ABI, tiny runtime | unchecked memory, UB [V][R6] | no raw pointers in safe code, checked arithmetic [P] | arithmetic checks done |
| C++ | zero-cost abstraction | huge surface, UB, build time | small core, one build tool [P] | partly (one tool) |
| Rust | safety without tracing GC | ownership/lifetimes/async learning curve [S R7][C1][C2]; compile time | GC for ordinary code, ownership only for opt-in resources [P][H] | GC done |
| Go | simple deploy, goroutines | error-handling verbosity [S R9][C3]; races, goroutine leaks | typed `Result` + propagation; structured tasks [P] | not built |
| Java/Kotlin | mature runtime, tooling | startup/footprint depend on config; platform-type nulls | AOT native, non-null by default [P] | non-null done |
| C# | async, tooling, AOT | reflection vs AOT limits | no reflection in v1 [P] | n/a |
| Python | readability, AI ecosystem | interpreter cost; GIL in default CPython [V R10] | static types, native data, FFI for AI libs [P] | types done |
| JS/Node | I/O, ecosystem | coercion, blocking event loop [V R12], supply chain | no coercion; explicit conversions [P] | done (no coercion) |
| TypeScript | familiar types | types erased, no runtime validation [V R5][C5] | `Untrusted<T>` boundary types + generated validators [P] | not built |

Design rule: copy a feature only if it solves a listed problem and composes with the others. Not copied: macros,
inheritance, implicit conversions, `any`/dynamic values, exceptions as hidden control flow.
Unknown: whether the combination is actually easier for developers or AI agents [H]; needs the studies in the
research agenda. No superiority claim over Rust or Go is made.
