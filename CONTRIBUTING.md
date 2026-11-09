# Contributing

1. `go vet ./... && gofmt -l . && go test ./...` must pass. Tests build and run real programs; no external tools are needed.
2. New language behaviour needs a program in `tests/programs/` (with `.out`, optional `.exit`) or an error case in `tests/errors/`
   (`// expect-error: E0xxx`). Every program is run normally, under `SABLE_GC_STRESS=1`, and as a `-g` build.
3. Runtime changes (`internal/compiler/rt/*.sb`) must keep the GC-stress run green. Unsafe intrinsics are allowed only under `rt/`.
4. New diagnostics get a stable code documented in `docs/diagnostics.md`. Never reuse a code.
5. Keep claims honest: measure before writing a performance or safety claim into docs (see `benchmarks/`).
