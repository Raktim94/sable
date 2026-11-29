# Contributing to Sable

Thanks for helping. Sable is a young, self-contained language (own assembler, ELF writer and runtime; no gcc, no libc), so there is
real work in every area: language features, standard library, tooling, docs and benchmarks.

## Getting started
```sh
git clone https://github.com/Raktim94/sable && cd sable
go build -o sable ./cmd/sable      # Go 1.26+ is the only prerequisite
go vet ./... && gofmt -l . && go test ./...
./sable run examples/hello.sb
```
Read [docs/tour.md](docs/tour.md) for the language, [docs/HANDOFF.md](docs/HANDOFF.md) for how the project works and its pitfalls, and
[docs/TODO.md](docs/TODO.md) for the backlog. Issues labelled `good first issue` are small and well scoped; `help wanted` are bigger.
Comment on an issue before starting so two people do not do the same work.

## Rules for a pull request
1. `go vet ./... && gofmt -l . && go test ./...` must pass. Tests build and run real programs; no external tools are needed.
2. New language behaviour needs a program in `tests/programs/` (with `.out`, optional `.exit`) or an error case in `tests/errors/`
   (`// expect-error: E0xxx`). Every program is run normally, under `SABLE_GC_STRESS=1`, and as a `-g` build.
3. Runtime changes (`internal/compiler/rt/*.sb`) must keep the GC-stress run green. Unsafe intrinsics are allowed only under `rt/`.
4. New diagnostics get a stable code documented in `docs/diagnostics.md`. Never reuse a code.
5. Std or builtin changes: regenerate the reference with `go run ./cmd/sable doc reference > docs/stdlib.md`.
6. Keep claims honest: measure before writing a performance or safety claim into docs (see `benchmarks/`).
7. Keep PRs small and focused. Explain the why in the description.

## License
By contributing you agree your work is released under the [BSD 3-Clause license](LICENSE). Please follow the
[Code of Conduct](CODE_OF_CONDUCT.md). Security problems: see [SECURITY.md](SECURITY.md), do not open a public issue.
