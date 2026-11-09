# Concurrency model (research notes; design in `docs/concurrency-memory-model.md`)

Async I/O is not CPU parallelism; both are needed. **Nothing here is implemented.**
- Scheduler candidates: work-stealing M:N (Go/Tokio style), thread-per-core, plain thread pool. Evaluate: CPU quota awareness
  (cgroups), blocking-call isolation, fairness/starvation, GC interaction, tracing. Choice deferred until a benchmark exists [H].
- Structured concurrency: child tasks scoped to a parent; failure cancels siblings; deadlines propagate; detached work must be
  spelled out; bounded task groups give backpressure.
- Races: a GC does not prevent data races. Options: (a) static isolation (send-only-immutable/owned), (b) detection only. Needs
  a written memory model and a race detector before any safety claim.
- GC coupling: per-thread shadow stacks, stop-the-world handshake at safe points, loops must poll.
- Cancellation vs side effects: a cancelled remote operation may have completed; use idempotency keys [R-expansion B3].
