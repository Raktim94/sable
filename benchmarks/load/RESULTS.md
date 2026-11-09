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

## Event loop (epoll) server vs blocking server, /healthz, 4 s runs, same machine (load generator shares the CPUs)
| server | workers | clients | req/s | errors | p50 | p99 | p99.9 |
|---|---|---|---|---|---|---|---|
| epoll (examples/epoll_server.sb) | 1 | 64 | 58,995 | 0 | 1.0 ms | 1.6 ms | 2.3 ms |
| epoll | 4 | 64 | 121,771 | 0 | 0.42 ms | 1.7 ms | 2.6 ms |
| epoll | 12 | 64 | 125,076 | 0 | 0.38 ms | 2.0 ms | 3.0 ms |
| epoll | 4 | 3000 | 113,247 | 0 | 21.8 ms | 88 ms | 123 ms |
| blocking (examples/ssr_app.sb) | 4 | 3000 | 86,381 | 3,456 | 0.9 ms | 3.2 ms | **1,865 ms** (max 4.3 s) |
The blocking server serves one connection at a time per worker, so under 3000 clients connections queue in the kernel backlog and
tail latency/errors explode; the event loop keeps every connection live. (Its p50 is higher because 3000 clients are in flight at once.)
Also verified by test: 3000 idle connections held open do not stop other clients (TestEpollServer). Single runs; no TLS; each response closes the connection.

## Keep-alive (2026-11-09), epoll server, /healthz, 5 s runs, 4 workers, same machine (load generator shares the CPUs)
`go run ./benchmarks/load -k` reuses one connection per client; without `-k` each request opens a connection and sends `Connection: close`.
| mode | clients | req/s | errors | p50 | p99 | p99.9 |
|---|---|---|---|---|---|---|
| connection per request | 64 | 138,443 | 0 | 0.38 ms | 1.5 ms | 2.4 ms |
| keep-alive | 64 | 299,435 | 0 | 0.17 ms | 0.66 ms | 1.3 ms |
| keep-alive | 3000 | 268,382 | 0 | 10.7 ms | 15.8 ms | 28.0 ms |
Single runs, trivial handler. Keep-alive and pipelining are covered by TestKeepAlive; idle keep-alive connections are dropped after 120 s.
A stateful JSON API (examples/todo_api.sb, GET /todos, 1 worker) ran at ~12k req/s with a flat ~0.8 MB resident size over 240k requests.
