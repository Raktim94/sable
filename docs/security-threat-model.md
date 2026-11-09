# Security notes (v0.1)

Implemented: non-null by default, no pointer arithmetic, no unsafe code in Sable, checked integer overflow and division,
GC-managed memory, no FFI. Not guaranteed: the C runtime and the compiler are unaudited and unfuzzed; the compiler shells out
to `gcc` with generated temp files (mode 0600, removed after build). Memory safety would not remove logic/authorization bugs,
deadlocks, DoS or insecure config. Planned: fuzzing lexer/parser/checker, sanitizer builds of the runtime, input limits,
dependency lockfile+integrity, vulnerability reporting policy, TLS via audited libraries (no custom crypto).
