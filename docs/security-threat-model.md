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
