# Security policy

Sable is an early prototype. Do not run untrusted Sable programs or expose Sable servers to the internet without your own review.

## Reporting
Please report vulnerabilities privately to the repository owner (GitHub: Security -> Report a vulnerability) rather than in a public issue.
Include a minimal `.sb` program or request that reproduces the problem. There is no bug bounty and no response-time guarantee yet.

## What is in scope
- Compiler crashes or hangs on hostile source (fuzzed with `FuzzFrontend`, but only for short runs so far)
- Miscompilation that breaks a documented safety guarantee (bounds checks, overflow checks, non-null, error handling)
- Memory-safety bugs in the Sable runtime (`internal/compiler/rt/*.sb`: allocator, GC, strings, sockets). The runtime uses unsafe
  intrinsics by design; they are confined to files under `rt/` (error E0290 elsewhere).
- Sandbox-escape-style problems in `std/http`, `std/html` helpers (header injection, path traversal, missing escaping)

## Known limits (not vulnerabilities, but be aware)
- The runtime and compiler have had no external audit. No sanitizer exists for Sable code; GC stress mode (`SABLE_GC_STRESS=1`) is the main check.
- The example HTTP servers are single-connection-at-a-time per worker, have no TLS, and no request rate limiting.
- Binaries are static PIE with a non-executable stack but have no stack canaries; deep recursion crashes with SIGSEGV.
