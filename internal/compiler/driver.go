package compiler

import (
	"embed"
	_ "embed"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
)

//go:embed runtime/sable_rt.c
var runtimeC string

//go:embed std/*.sb
var stdFS embed.FS

// loadAll parses file and, recursively, everything it imports. Imports named
// "std/x" come from the embedded standard library; others are paths relative
// to the importing file. Each file is parsed once.
func loadAll(name, src string, visited map[string]bool, all *Diagnostics, out *File, isMain bool) {
	fd := &Diagnostics{File: name}
	toks := Lex(src, fd)
	ast := Parse(toks, fd)
	all.List = append(all.List, fd.List...)
	for _, imp := range ast.Imports {
		var key, isrc, iname string
		if strings.HasPrefix(imp.Path, "std/") {
			b, err := stdFS.ReadFile(strings.TrimSuffix(imp.Path, ".sb") + ".sb")
			key, iname = "std:"+imp.Path, imp.Path
			if err != nil {
				d := all.add("E0106", "resolution", imp.Start, imp.End, "unknown standard library module `"+imp.Path+"`")
				d.File = name
				continue
			}
			isrc = string(b)
		} else {
			p := filepath.Join(filepath.Dir(name), imp.Path)
			b, err := os.ReadFile(p)
			key, iname = p, p
			if err != nil {
				d := all.add("E0106", "resolution", imp.Start, imp.End, "cannot read import `"+imp.Path+"`")
				d.File = name
				continue
			}
			isrc = string(b)
		}
		if visited[key] {
			continue
		}
		visited[key] = true
		loadAll(iname, isrc, visited, all, out, false)
	}
	for _, s := range ast.Structs {
		s.File = name
	}
	for _, e := range ast.Enums {
		e.File = name
	}
	for _, f := range ast.Funcs {
		f.File = name
	}
	for _, k := range ast.Consts {
		k.File = name
	}
	out.Consts = append(out.Consts, ast.Consts...)
	out.Structs = append(out.Structs, ast.Structs...)
	out.Enums = append(out.Enums, ast.Enums...)
	out.Funcs = append(out.Funcs, ast.Funcs...)
}

// Frontend runs lex, parse and check on src (and its imports).
func Frontend(file, src string) (*File, *Diagnostics) {
	ds := &Diagnostics{File: file}
	ast := &File{}
	loadAll(file, src, map[string]bool{file: true}, ds, ast, true)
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
