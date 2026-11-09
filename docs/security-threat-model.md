# Security notes (v0.1)

Implemented: non-null by default, no pointer arithmetic, no unsafe code in Sable, checked integer overflow and division,
GC-managed memory, no FFI. Compiled programs are built hardened by default: stack protector, `_FORTIFY_SOURCE=2`, PIE, full RELRO + BIND_NOW,
non-executable stack (checked by `TestHardenedBinary`). Errors are values and unhandled ones are compile errors, which removes a
common class of silently ignored failures. Runtime string/array/file/network built-ins are bounds- and size-checked
(substr/char_at/array index panic instead of reading out of range; 64 KiB per socket read; 64 MiB file cap; int parsing limited to 18 digits).
Not guaranteed: the C runtime and the compiler are unaudited and unfuzzed; the compiler shells out
to `gcc` with generated temp files (mode 0600, removed after build). Memory safety would not remove logic/authorization bugs,
deadlocks, DoS or insecure config. Planned: fuzzing lexer/parser/checker, sanitizer builds of the runtime, input limits,
dependency lockfile+integrity, vulnerability reporting policy, TLS via audited libraries (no custom crypto).

## Audit round (v0.2.1)
Fixed: NUL bytes in file paths truncated them at the OS (path-truncation); `is_int`/`parse_int` rejected valid 19-digit values;
signing with a short/empty secret was allowed (now a panic / error); cookie and header injection (`;`, CR, LF, NUL) now drops
the header; a handler panic killed the only worker (now a supervisor restarts workers, rate limited); quadratic string building
(JSON parser, base64, url_decode, headers) made 1 MiB inputs a CPU denial of service; map hashing was predictable (now seeded).
Still true: no TLS, no external audit, no stack canaries, `s = s + x` loops are quadratic in user code, one process per worker
(no shared memory), request bodies up to 1 MiB are buffered in memory per connection (10,000 connections per worker maximum).

## Slow-client CPU amplification (fixed)
A client sending a request one byte at a time made the server re-join and re-scan the whole buffer on every read (quadratic CPU: 20 trickling connections cost ~2.4 s of worker CPU for 1.2 MB). `std/serve` now keeps arriving chunks in a list and checks only the last 3 bytes for the header terminator, joining once the request is complete (user CPU down about 6x in the same probe). Slow clients are still cut off after 15 s. Test: `TestTrickledRequests`.

## HTTP client (std/httpc) hardening
Chunked decoding copied the remaining body once per chunk (a malicious server sending many tiny chunks made it quadratic) - now linear via `index_from`. The response buffer is joined once instead of re-concatenated per read. A body shorter than its `Content-Length` now fails instead of being silently accepted (truncation), and an empty chunk-size line is an error.

## Request-buffer memory bound (std/serve)
At most 64 connections per worker may be receiving a body larger than 64 KiB at once (further ones get 503), so request buffers are bounded by about 64 MiB plus small per-connection buffers instead of 10,000 x 1 MiB. Test: `TestBigBodyBudget`.
