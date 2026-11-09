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
