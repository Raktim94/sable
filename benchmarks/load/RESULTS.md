# Load test: examples/ssr_app.sb (route /user/1, 64 concurrent clients, 4 s, one request per connection)

Same machine (12 cores) runs both server and load generator, so the generator competes for CPU; real ceilings are higher.
| workers | requests/s | p50 | p99 | errors |
|---|---|---|---|---|
| 1 | 71,835 | 0.86 ms | 1.76 ms | 0 |
| 4 | 136,618 | 0.40 ms | 1.55 ms | 0 |
| 12 | 140,212 | 0.32 ms | 2.44 ms | 0 |
Single run each, 2026-11-09, no comparison to other frameworks yet. Scaling model: shared-nothing pre-forked processes on one
listening socket (no shared heap, no GC coordination); it does not help with 10k+ idle keep-alive connections (needs epoll, TODO D2).

## After the runtime rewrite (Sable runtime, no libc) - same test, same machine
| build | 1 worker | 12 workers |
|---|---|---|
| C-runtime version (above) | 71,835 rps | 140,212 rps |
| Sable runtime, first version | 37,400 rps | 102,630 rps |
| + inliner, single-allocation `${}` | 49,194 rps | 120,815 rps |
Net: ~30% slower than the C runtime for this string-heavy SSR page, with about half the memory per object. The remaining gap is
our unoptimised code generator (no register allocation); see TODO E1-E2. Server binary is ~44 KB, static, no libc.
