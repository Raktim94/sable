# Benchmark methodology (plan, not yet executed beyond benchmarks/RESULTS.md)

Equivalent programs in Go, Rust, Node/TS, Python, Java, C++ for: hello HTTP, JSON validate, CRUD+Postgres, streaming,
background jobs, parallel CPU, allocation-heavy, long-running memory pressure. Same hardware, CPU/memory limits (cgroups),
TLS and validation settings. Report p50/p95/p99/p99.9, CPU/request, peak+steady RSS, GC pause p50-max, startup, binary and
image size, build times; >=10 runs with median and spread; publish source, versions, commands; never drop bad runs.
Prerequisite: HTTP, JSON and threads (Phases 3-4) do not exist yet.
