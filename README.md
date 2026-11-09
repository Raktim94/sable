# Sable (working name)

An experimental statically typed, garbage-collected, natively compiled language aimed at cloud services and AI-assisted
development. **Early prototype (v0.1):** a small working compiler and GC, not production-ready. See `docs/STATUS.md` for
exactly what works and what does not, and `docs/language-spec.md` for the implemented subset.

```
go build -o sable ./cmd/sable
./sable run examples/hello.sb        # needs gcc on PATH (Linux x86-64)
./sable check --json file.sb         # machine-readable diagnostics
go test ./...
```
