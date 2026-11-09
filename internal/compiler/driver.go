package compiler

import (
	"embed"
	_ "embed"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

//go:embed std/*.sb
var stdFS embed.FS

//go:embed rt/*.sb
var rtFS embed.FS

// loadAll parses file and, recursively, everything it imports. Imports named
// "std/x" come from the embedded standard library; others are paths relative
// to the importing file. Each file is parsed once.
func loadAll(name, src string, visited map[string]bool, all *Diagnostics, out *File, isMain bool) {
	all.SetSource(name, src)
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
	if ents, err := rtFS.ReadDir("rt"); err == nil { // the runtime is part of every program
		for _, e := range ents {
			b, _ := rtFS.ReadFile("rt/" + e.Name())
			loadAll("rt/"+e.Name(), string(b), map[string]bool{}, ds, ast, false)
		}
	}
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
	InlineSmall(ast, o.Debug)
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
	// ADR 0005: Sable assembles and links itself; no gcc, as, ld or libc.
	elf, err := BuildELF(asm)
	if err != nil {
		return nil, fmt.Errorf("internal assembler error (this is a compiler bug, please report): %w", err)
	}
	if err := os.WriteFile(out, elf, 0o755); err != nil {
		return nil, err
	}
	return ds, nil
}

// StdModules returns the embedded standard library sources keyed by import path ("std/list").
func StdModules() map[string]string {
	out := map[string]string{}
	ents, _ := stdFS.ReadDir("std")
	for _, e := range ents {
		b, _ := stdFS.ReadFile("std/" + e.Name())
		out["std/"+strings.TrimSuffix(e.Name(), ".sb")] = string(b)
	}
	return out
}

// BuiltinSignatures lists the user-visible built-in functions as "name(params) -> result" lines, sorted by name.
// Polymorphic built-ins (print, push, len, ...) show "any" for parameters whose type depends on the call.
func BuiltinSignatures() []string {
	var out []string
	for name, b := range builtins {
		ps := make([]string, len(b.params))
		for i, p := range b.params {
			if p.Kind == TErr {
				ps[i] = "any"
			} else {
				ps[i] = p.String()
			}
		}
		ret := b.ret.String()
		if b.ret.Kind == TErr {
			ret = "any"
		}
		if b.ret.Kind == TUnit {
			out = append(out, fmt.Sprintf("%s(%s)", name, strings.Join(ps, ", ")))
		} else {
			out = append(out, fmt.Sprintf("%s(%s) -> %s", name, strings.Join(ps, ", "), ret))
		}
	}
	sort.Strings(out)
	return out
}
