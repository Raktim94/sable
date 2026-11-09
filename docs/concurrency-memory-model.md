# Concurrency and memory model — DESIGN ONLY (nothing implemented)

Proposed: M:N scheduler with work stealing and a bounded worker pool sized from cgroup CPU quota; structured concurrency
(scoped child tasks, cancellation + deadline propagation, explicit `detached`); channels/message passing as the default;
shared mutable data only via locks/atomics; transferring `Send`-like immutable data. Needs per-thread shadow stacks,
safe points and a stop-the-world handshake in the GC. A data-race detector and a written memory model are required before
claiming race safety. Open question: static race prevention (ownership/isolation) vs detection only.
