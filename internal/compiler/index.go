package compiler

import (
	"sort"
	"strings"
)

// IndexEntry is one named thing editors can show or jump to: a declaration or a local variable.
type IndexEntry struct {
	Name   string
	Kind   string // function, struct, enum, variant, const, trait, variable, parameter
	Detail string // signature or type, e.g. "fn area(s: Shape) -> Int"
	Doc    string // the // comment lines directly above the declaration
	File   string
	Start  Pos // the declaration's name
	End    Pos
	// FnStart..FnEnd is the byte range of the enclosing function for locals (scope approximation).
	FnStart, FnEnd int
}

// Index is what the language server answers hover, go-to-definition, completion and outline requests from.
type Index struct {
	Decls  []IndexEntry
	Locals []IndexEntry
}

func docAbove(src string, line int) string {
	lines := strings.Split(src, "\n")
	var doc []string
	for i := line - 2; i >= 0 && i < len(lines); i-- {
		t := strings.TrimSpace(lines[i])
		if !strings.HasPrefix(t, "//") {
			break
		}
		doc = append([]string{strings.TrimSpace(strings.TrimPrefix(t, "//"))}, doc...)
	}
	return strings.Join(doc, "\n")
}

func fnSignature(fn *FuncDecl) string {
	var ps []string
	for _, p := range fn.Params {
		ps = append(ps, p.Name+": "+p.Ty.String())
	}
	s := "fn " + fn.Name
	if len(fn.TypeParams) > 0 {
		s += "<" + strings.Join(fn.TypeParams, ", ") + ">"
	}
	s += "(" + strings.Join(ps, ", ") + ")"
	if fn.RetTy.Kind != TUnit && fn.RetTy.Kind != 0 {
		s += " -> " + fn.RetTy.String()
	}
	return s
}

// BuildIndex collects the declarations and local variables of a checked program. ds supplies source text for doc
// comments. Generic instances and compiler-generated code are left out.
func BuildIndex(f *File, ds *Diagnostics) *Index {
	ix := &Index{}
	doc := func(file string, line int) string {
		if ds != nil {
			if src, ok := ds.Sources[file]; ok {
				return docAbove(src, line)
			}
		}
		return ""
	}
	userFile := func(file string) bool { return !strings.HasPrefix(file, "rt/") && !strings.HasPrefix(file, "dyn__") }
	var fns []*FuncDecl
	for _, fn := range f.Funcs {
		if fn.Sym != "" || strings.ContainsAny(fn.Name, "<") || fn.IsLambda || !userFile(fn.File) {
			continue
		}
		fns = append(fns, fn)
		ix.Decls = append(ix.Decls, IndexEntry{Name: fn.Name, Kind: "function", Detail: fnSignature(fn), Doc: doc(fn.File, fn.Start.Line), File: fn.File, Start: fn.NameStart, End: fn.NameEnd})
	}
	for _, s := range f.Structs {
		if strings.Contains(s.Name, "<") || !userFile(s.File) {
			continue
		}
		var fs []string
		for _, fl := range s.Fields {
			fs = append(fs, fl.Name+": "+fl.Ty.String())
		}
		name := s.Name
		if len(s.TypeParams) > 0 {
			name += "<" + strings.Join(s.TypeParams, ", ") + ">"
		}
		ix.Decls = append(ix.Decls, IndexEntry{Name: s.Name, Kind: "struct", Detail: "struct " + name + " { " + strings.Join(fs, ", ") + " }", Doc: doc(s.File, s.Start.Line), File: s.File, Start: s.NameStart, End: s.NameEnd})
	}
	for _, e := range f.Enums {
		if strings.Contains(e.Name, "<") || !userFile(e.File) {
			continue
		}
		var vs []string
		for _, v := range e.Variants {
			d := v.Name
			if len(v.Tys) > 0 {
				var ts []string
				for _, t := range v.Tys {
					ts = append(ts, t.String())
				}
				d += "(" + strings.Join(ts, ", ") + ")"
			}
			vs = append(vs, d)
			ix.Decls = append(ix.Decls, IndexEntry{Name: v.Name, Kind: "variant", Detail: e.Name + "." + d, File: e.File, Start: v.Start, End: v.End})
		}
		ix.Decls = append(ix.Decls, IndexEntry{Name: e.Name, Kind: "enum", Detail: "enum " + e.Name + " { " + strings.Join(vs, ", ") + " }", Doc: doc(e.File, e.Start.Line), File: e.File, Start: e.NameStart, End: e.NameEnd})
	}
	for _, k := range f.Consts {
		if !userFile(k.File) {
			continue
		}
		ix.Decls = append(ix.Decls, IndexEntry{Name: k.Name, Kind: "const", Detail: "const " + k.Name, File: k.File, Start: k.NameStart, End: k.NameEnd})
	}
	for _, t := range f.Traits {
		if !userFile(t.File) {
			continue
		}
		ix.Decls = append(ix.Decls, IndexEntry{Name: t.Name, Kind: "trait", Detail: "trait " + t.Name, Doc: doc(t.File, t.Start.Line), File: t.File, Start: t.NameStart, End: t.NameEnd})
	}
	enclosing := func(file string, off int) (int, int) {
		for _, fn := range fns {
			if fn.File == file && off >= fn.Start.Off && off <= fn.End.Off {
				return fn.Start.Off, fn.End.Off
			}
		}
		return 0, 0
	}
	seen := map[[2]any]bool{}
	for _, l := range f.Lets {
		k := [2]any{l.File, l.Start.Off}
		if seen[k] || !userFile(l.File) || l.Sym == nil {
			continue
		}
		seen[k] = true
		a, b := enclosing(l.File, l.Start.Off)
		kind := "variable"
		ix.Locals = append(ix.Locals, IndexEntry{Name: l.Sym.Name, Kind: kind, Detail: l.Sym.Name + ": " + l.Sym.Ty.String(), File: l.File, Start: l.Start, End: l.End, FnStart: a, FnEnd: b})
	}
	for _, fn := range fns {
		for _, p := range fn.Params {
			if p.Name == "self" || p.Ty.Kind == 0 {
				continue
			}
			ix.Locals = append(ix.Locals, IndexEntry{Name: p.Name, Kind: "parameter", Detail: p.Name + ": " + p.Ty.String(), File: fn.File, Start: p.Start, End: p.End, FnStart: fn.Start.Off, FnEnd: fn.End.Off})
		}
	}
	sort.SliceStable(ix.Decls, func(i, j int) bool { return ix.Decls[i].Start.Off < ix.Decls[j].Start.Off })
	return ix
}

// Lookup finds what the identifier `name` at byte offset off of file refers to: a local variable or parameter of the
// enclosing function declared before off (the latest one wins), else a declaration with that name.
func (ix *Index) Lookup(file string, off int, name string) *IndexEntry {
	var best *IndexEntry
	for i := range ix.Locals {
		l := &ix.Locals[i]
		if l.Name == name && l.File == file && off >= l.FnStart && off <= l.FnEnd && l.Start.Off <= off {
			if best == nil || l.Start.Off > best.Start.Off {
				best = l
			}
		}
	}
	if best != nil {
		return best
	}
	for i := range ix.Decls {
		if ix.Decls[i].Name == name {
			return &ix.Decls[i]
		}
	}
	for i := range ix.Decls { // `x.name()` resolves to an impl method Type__name
		if strings.HasSuffix(ix.Decls[i].Name, "__"+name) {
			return &ix.Decls[i]
		}
	}
	return nil
}

// Visible lists the locals in scope at off (for completion).
func (ix *Index) Visible(file string, off int) []IndexEntry {
	var out []IndexEntry
	for _, l := range ix.Locals {
		if l.File == file && off >= l.FnStart && off <= l.FnEnd && l.Start.Off <= off {
			out = append(out, l)
		}
	}
	return out
}

// Keywords lists the language's keywords, for completion.
func Keywords() []string {
	var ks []string
	for k := range keywords {
		ks = append(ks, k)
	}
	sort.Strings(ks)
	return ks
}

// BuiltinNames lists the built-in functions (len, push, println, ...), for completion.
func BuiltinNames() []string {
	var ns []string
	for k := range builtins {
		ns = append(ns, k)
	}
	sort.Strings(ns)
	return ns
}
