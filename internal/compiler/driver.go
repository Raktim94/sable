package compiler

import (
	_ "embed"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
)

//go:embed runtime/sable_rt.c
var runtimeC string

// Frontend runs lex, parse and check on src.
func Frontend(file, src string) (*File, *Diagnostics) {
	ds := &Diagnostics{File: file}
	toks := Lex(src, ds)
	ast := Parse(toks, ds)
	if !ds.HasErrors() {
		Check(ast, ds)
	}
	return ast, ds
}

// EmitAsm returns the generated assembly, or diagnostics.
func EmitAsm(file, src string) (string, *Diagnostics) { return EmitAsmOpts(file, src, Options{}) }

// EmitAsmOpts is EmitAsm with options.
func EmitAsmOpts(file, src string, o Options) (string, *Diagnostics) {
	ast, ds := Frontend(file, src)
	if ds.HasErrors() {
		return "", ds
	}
	o.File = filepath.Base(file)
	return GenerateOpts(ast, o), ds
}

// Build compiles src to a native executable at out using the system `gcc` as
// assembler/linker driver (see docs/adr/0002-backend.md). The C runtime is
// compiled and linked in; application code is never translated to C.
func Build(file, src, out string, opt string) (*Diagnostics, error) {
	return BuildOpts(file, src, out, opt, Options{})
}

// BuildOpts is Build with code generation options (e.g. Debug).
func BuildOpts(file, src, out string, opt string, o Options) (*Diagnostics, error) {
	asm, ds := EmitAsmOpts(file, src, o)
	if ds.HasErrors() {
		return ds, nil
	}
	dir, err := os.MkdirTemp("", "sable-build-")
	if err != nil {
		return nil, err
	}
	defer os.RemoveAll(dir)
	sPath, cPath := filepath.Join(dir, "prog.s"), filepath.Join(dir, "sable_rt.c")
	if err := os.WriteFile(sPath, []byte(asm), 0o600); err != nil {
		return nil, err
	}
	if err := os.WriteFile(cPath, []byte(runtimeC), 0o600); err != nil {
		return nil, err
	}
	if opt == "" {
		opt = "-O2"
	}
	// Hardened by default: stack protector, fortified libc calls, PIE with full
	// RELRO and immediate binding, non-executable stack.
	cmd := exec.Command("gcc", opt, "-Wall", "-fstack-protector-strong", "-D_FORTIFY_SOURCE=2",
		"-fPIE", "-pie", "-Wl,-z,relro,-z,now,-z,noexecstack", "-o", out, sPath, cPath)
	if b, err := cmd.CombinedOutput(); err != nil {
		return nil, fmt.Errorf("native toolchain failed (this is a compiler bug, please report):\n%s", b)
	}
	return ds, nil
}
