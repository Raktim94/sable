# Benchmark results (indicative only)

Single micro-benchmark, one machine (12-core x86-64 Linux, 30 GB), 3 runs each, `fib(40)` recursive, wall time:
Sable (this compiler, naive codegen; 0.71-0.73 s before skipping GC frames in pointer-free functions) 0.66 s; Go 1.26 0.45-0.46 s; C `gcc -O2 -fno-inline-functions` 0.21 s.
Sable is currently slower than both. This is not a representative workload; no HTTP/GC-pause/memory benchmarks exist yet.
Method for real benchmarks: docs/benchmark-methodology.md.

## Runtime rewrite (C runtime -> Sable runtime, no libc), 2026-11-09
Same programs, same machine; old = C runtime with malloc (32-byte headers), new = Sable runtime (16-byte headers, size-class heap).
| program | old time / max RSS | new time / max RSS |
|---|---|---|
| 1,000,000-node linked list | 0.04 s / 64.1 MB | 0.09 s / 31.1 MB |
| 400k live strings + 2M garbage strings | 0.23 s / 88.3 MB | 0.47 s / 50.5 MB |
| fib(40) (no allocation) | 0.66 s / 1.6 MB | 0.66 s / 0.4 MB |
Memory is roughly halved; allocation-heavy code is ~2x slower because the allocator/GC is now compiled by Sable's own naive code
generator (no register allocation or inlining yet, E1-E3 in docs/TODO.md). Single runs; the executable is 38 KB, statically linked.

## Sable vs Go net/http (2026-11-29), /healthz returning "ok\n", keep-alive, 64 clients, 5 s, same 12-core machine
The load generator shares the CPUs. Go server: `http.HandleFunc` + `ListenAndServe` (Go 1.26, default settings). Sable server: `examples/epoll_server.sb`.
| server | req/s | p50 | p99 | p99.9 | binary |
|---|---|---|---|---|---|
| Go, all cores | 346,675 | 0.13 ms | 1.00 ms | 2.05 ms | 8.4 MB |
| Go, GOMAXPROCS=4 | 282,436 | 0.19 ms | 0.82 ms | 1.33 ms | 8.4 MB |
| Sable, 4 workers | 291,654 | 0.20 ms | 0.64 ms | 1.49 ms | 53 KB |
Reading: on a trivial handler Sable with 4 worker processes is on par with Go limited to 4 cores (about 3% more requests, lower p99, 160x smaller binary).
It is not faster than Go overall: Go at full parallelism is 19% ahead, and CPU-bound code is slower (fib(40): Sable 0.65 s, Go 0.46 s). Single runs, no
real handler, no TLS, no database; Go has far more features. Do not read this as "Sable beats Go".
