# Garbage collector specification (v0.1, implemented)

Precise, stop-the-world, non-moving mark-sweep, single-threaded. Source: `internal/compiler/runtime/sable_rt.c`.
- **Roots:** shadow-stack frames linked from `sable_top`; compiled code keeps every GC pointer in a frame slot. Temporaries
  holding pointers across any allocating operation are rooted and zeroed after use.
- **Objects:** 32-byte header (next, mark, kind, n, refmask) + payload. Struct fields 8 bytes; `refmask` marks pointer fields (max 64).
  Strings are immutable bytes; literals live in rodata (kind static, never freed).
- **Cycles:** handled (tracing). **Deep graphs:** iterative mark stack, no C recursion.
- **Trigger:** bytes allocated since last GC >= threshold (min 1 MiB, then 2x live). `gc()` forces. Env: `SABLE_GC_STRESS=1`
  (collect on every allocation), `SABLE_GC_THRESHOLD=<bytes>`, `SABLE_GC_STATS=1` (summary on stderr).
- **OOM:** `calloc` failure triggers one collection then exits 102 with `panic: out of memory`.
- **Not implemented:** weak refs, finalizers, generational/concurrent/moving, large-object space, container limit detection,
  threads, safe points, FFI pinning, pause-time metrics. Dead locals stay rooted until overwritten/function exit.
- **Evidence:** tests/programs run normally and again under GC stress (identical output required); stress already caught two real rooting bugs.
