# Benchmark results (indicative only)

Single micro-benchmark, one machine (12-core x86-64 Linux, 30 GB), 3 runs each, `fib(40)` recursive, wall time:
Sable (this compiler, naive codegen; 0.71-0.73 s before skipping GC frames in pointer-free functions) 0.66 s; Go 1.26 0.45-0.46 s; C `gcc -O2 -fno-inline-functions` 0.21 s.
Sable is currently slower than both. This is not a representative workload; no HTTP/GC-pause/memory benchmarks exist yet.
Method for real benchmarks: docs/benchmark-methodology.md.
