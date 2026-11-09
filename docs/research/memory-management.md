# Memory management

| Strategy | Pros | Cons | Sable |
|---|---|---|---|
| Ownership/borrowing | no collector, predictable | hard graphs/async; checker soundness is hard [C1][C7] | later, for opt-in resources [H] |
| Reference counting | local cleanup | counter cost, cycles | rejected as sole mechanism (cycles) |
| Tracing GC | graphs and sharing "just work" | pauses/CPU/headroom depend on design | **chosen default** |
| Arenas/regions | fast, bulk free | escaping refs, no per-object free | planned, request-scoped [P] |
| Manual | control | memory-safety bugs | unsafe/FFI only [P] |

**Implemented:** precise stop-the-world non-moving mark-sweep with shadow-stack roots (`docs/gc-spec.md`, ADR 0003).
**Why start simple:** correctness first; root precision is verified by running every test under collect-on-every-allocation.
**Next, in order:** pause/CPU metrics -> large-object space -> per-thread roots + safe points -> generational -> concurrent mark.
Do not add a mode until the previous one has tests and measurements.
**Not GC-managed (must use deterministic cleanup, `using`, not yet built):** files, sockets, DB connections, locks, GPU
buffers/streams, temp files, transactions. Finalizers must never be the only cleanup.
**Limits to state publicly:** the runtime cannot guarantee a hard total-RSS limit (native libraries, thread stacks, mmap,
GPU memory are outside the managed heap); container limit detection is not implemented.
