# ADR 0003: Precise, non-moving mark-sweep GC with shadow-stack roots first

Status: accepted. See docs/gc-spec.md.

**Decision.** Start with a stop-the-world, precise, non-moving mark-sweep collector. Roots are a *shadow stack*: each
compiled function links a frame of GC-pointer slots into a global list (`sable_top`). No machine-stack scanning, no stack
maps, and no safe-point polling are needed in the single-threaded runtime.

**Alternatives considered.** Reference counting (cycles, atomic cost), conservative stack scanning (simple, but imprecise
and hostile to a future moving collector), LLVM `gc.statepoint` (needs the LLVM backend, ADR 0002), generational/concurrent
(premature before the correctness suite exists).

**Why shadow stack.** Trivially correct, testable, portable across x86-64/ARM64, supports a moving collector later because
every root is a known slot. Cost: extra stores per GC pointer; measured only on allocation-heavy code so far.

**Known limits.** Dead temporaries/locals stay rooted until overwritten or function exit (temps are zeroed after use;
locals are not liveness-analysed). Multithreading will need per-thread shadow stacks and safe points (Phase 3).
