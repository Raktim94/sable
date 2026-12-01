package compiler

import (
	"strconv"
	"strings"
)

// dnode is the generic tree both parsers print: (Kind "text" kids...). The self-hosted parser in
// selfhost/parser.sb builds the same shapes, so the two can be compared byte for byte.
type dnode struct {
	kind, text string
	kids       []*dnode
}

func dn(kind, text string, kids ...*dnode) *dnode { return &dnode{kind: kind, text: text, kids: kids} }

func dnone() *dnode { return dn("None", "") }

func dumpEsc(s string) string {
	var b strings.Builder
	for i := 0; i < len(s); i++ {
		switch c := s[i]; c {
		case '\\':
			b.WriteString(`\\`)
		case '"':
			b.WriteString(`\"`)
		case '\n':
			b.WriteString(`\n`)
		case '\r':
			b.WriteString(`\r`)
		case '\t':
			b.WriteString(`\t`)
		case 0:
			b.WriteString(`\0`)
		default:
			b.WriteByte(c)
		}
	}
	return b.String()
}

func (n *dnode) String() string {
	var b strings.Builder
	b.WriteString("(" + n.kind)
	if n.text != "" {
		b.WriteString(` "` + dumpEsc(n.text) + `"`)
	}
	for _, k := range n.kids {
		b.WriteString(" " + k.String())
	}
	b.WriteString(")")
	return b.String()
}

type astDumper struct{ src string }

// DumpAST parses src and renders each top-level declaration on its own line (the format printed by the
// self-hosted parser in selfhost/parser.sb). ok is false if the source has lexical or syntax errors.
func DumpAST(src string) (string, bool) {
	ds := &Diagnostics{}
	toks := Lex(src, ds)
	if ds.HasErrors() {
		return "", false
	}
	f := Parse(toks, ds)
	if ds.HasErrors() {
		return "", false
	}
	d := &astDumper{src: src}
	var decls []*dnode
	// The Go parser groups declarations by kind; the dump restores source order using start offsets.
	type item struct {
		off int
		n   *dnode
	}
	var items []item
	for _, im := range f.Imports {
		items = append(items, item{im.Start.Off, dn("Import", im.Path)})
	}
	for _, c := range f.Consts {
		items = append(items, item{c.Start.Off, dn("Const", c.Name, d.expr(c.X))})
	}
	for _, s := range f.Structs {
		n := dn("Struct", s.Name, d.tparamsB(s.TypeParams, s.Bounds))
		for _, fl := range s.Fields {
			k := "Field"
			if fl.Mutable {
				k = "VarField"
			}
			n.kids = append(n.kids, dn(k, fl.Name, d.typ(&fl.Type)))
		}
		items = append(items, item{s.Start.Off, n})
	}
	for _, e := range f.Enums {
		n := dn("Enum", e.Name, d.tparamsB(e.TypeParams, e.Bounds))
		for _, v := range e.Variants {
			vn := dn("Variant", v.Name)
			for i := range v.Fields {
				vn.kids = append(vn.kids, d.typ(&v.Fields[i]))
			}
			n.kids = append(n.kids, vn)
		}
		items = append(items, item{e.Start.Off, n})
	}
	for _, fn := range f.Funcs {
		items = append(items, item{fn.Start.Off, d.fn(fn)})
	}
	for _, t := range f.Traits {
		n := dn("Trait", t.Name)
		for _, m := range t.Methods {
			n.kids = append(n.kids, d.fn(m))
		}
		items = append(items, item{t.Start.Off, n})
	}
	for _, im := range f.Impls {
		name := im.Type
		if im.Trait != "" {
			name = im.Trait + " for " + im.Type
		}
		n := dn("Impl", name)
		if len(im.TypeParams) > 0 {
			n.kids = append(n.kids, d.tparamsB(im.TypeParams, im.Bounds))
		}
		if len(im.TypeArgs) > 0 {
			target := TypeRef{Name: im.Type, Args: im.TypeArgs}
			n.kids = append(n.kids, d.typ(&target))
		}
		for _, m := range im.Methods {
			n.kids = append(n.kids, d.fn(m))
		}
		items = append(items, item{im.Start.Off, n})
	}
	for i := 1; i < len(items); i++ { // insertion sort by source offset
		for j := i; j > 0 && items[j].off < items[j-1].off; j-- {
			items[j], items[j-1] = items[j-1], items[j]
		}
	}
	for _, it := range items {
		decls = append(decls, it.n)
	}
	var b strings.Builder
	for _, n := range decls {
		b.WriteString(n.String() + "\n")
	}
	return b.String(), true
}

func (d *astDumper) tparams(names []string) *dnode { return d.tparamsB(names, nil) }

func (d *astDumper) tparamsB(names []string, bounds map[string][]string) *dnode {
	n := dn("TPs", "")
	for _, s := range names {
		tp := dn("TP", s)
		for _, b := range bounds[s] {
			tp.kids = append(tp.kids, dn("Bound", b))
		}
		n.kids = append(n.kids, tp)
	}
	return n
}

func (d *astDumper) fn(fn *FuncDecl) *dnode {
	n := dn("Fn", fn.Name, d.tparamsB(fn.TypeParams, fn.Bounds))
	ps := dn("Params", "")
	for _, p := range fn.Params {
		ps.kids = append(ps.kids, dn("Param", p.Name, d.typ(&p.Type)))
	}
	body := dnone()
	if fn.Body != nil {
		body = d.block(fn.Body)
	}
	n.kids = append(n.kids, ps, d.optType(fn.Ret), body)
	return n
}

func (d *astDumper) optType(t *TypeRef) *dnode {
	if t == nil {
		return dnone()
	}
	return d.typ(t)
}

func (d *astDumper) typ(t *TypeRef) *dnode {
	var n *dnode
	switch {
	case t.IsFn:
		ps := dn("Ps", "")
		for i := range t.FnParams {
			ps.kids = append(ps.kids, d.typ(&t.FnParams[i]))
		}
		n = dn("FnTy", "", ps, d.optType(t.FnRet))
	case t.Name == "{}":
		n = dn("MapTy", "", d.typ(t.Key), d.typ(t.Elem))
	case t.Name == "[]":
		n = dn("Arr", "", d.typ(t.Elem))
	default:
		n = dn("Ty", t.Name)
		for i := range t.Args {
			n.kids = append(n.kids, d.typ(&t.Args[i]))
		}
	}
	if t.Opt {
		n = dn("Opt", "", n)
	} else if t.Bang {
		n = dn("Bang", "", n)
	}
	return n
}

func (d *astDumper) block(b *Block) *dnode {
	n := dn("Block", "")
	for _, s := range b.Stmts {
		n.kids = append(n.kids, d.stmt(s))
	}
	return n
}

func (d *astDumper) stmtOrNone(s Stmt) *dnode {
	if s == nil {
		return dnone()
	}
	return d.stmt(s)
}

func (d *astDumper) stmt(s Stmt) *dnode {
	switch t := s.(type) {
	case *Block:
		return d.block(t)
	case *LetStmt:
		k := "Let"
		if t.Mutable {
			k = "Var"
		}
		return dn(k, t.Name, d.optType(t.TypeAnn), d.expr(t.Init))
	case *AssignStmt:
		return dn("Assign", "", d.expr(t.Target), d.expr(t.Value))
	case *ExprStmt:
		return dn("ExprStmt", "", d.expr(t.X))
	case *ReturnStmt:
		if t.Value == nil {
			return dn("Return", "", dnone())
		}
		return dn("Return", "", d.expr(t.Value))
	case *IfStmt:
		return d.ifStmt(t)
	case *WhileStmt:
		return dn("While", t.BindName, d.expr(t.Cond), d.block(t.Body))
	case *ForStmt:
		idx := dnone()
		if t.IdxVar != "" {
			idx = dn("Name", t.IdxVar)
		}
		var rng *dnode
		if t.Hi != nil {
			rng = dn("Range", "", d.expr(t.Lo), d.expr(t.Hi))
		} else {
			rng = dn("Iter", "", d.expr(t.Iter))
		}
		return dn("For", t.Var, idx, rng, d.block(t.Body))
	case *DeferStmt:
		return dn("Defer", "", d.expr(t.Call))
	case *BranchStmt:
		if t.Break {
			return dn("Break", "")
		}
		return dn("Continue", "")
	case *MatchStmt:
		return d.match(t)
	}
	panic("ast dump: unknown statement")
}

func (d *astDumper) ifStmt(t *IfStmt) *dnode {
	return dn("If", t.BindName, d.expr(t.Cond), d.block(t.Then), d.stmtOrNone(t.Else), dn("Name", t.ElseBind))
}

func (d *astDumper) match(m *MatchStmt) *dnode {
	n := dn("Match", "", d.expr(m.X))
	for _, a := range m.Arms {
		binds := dn("Binds", "")
		for _, p := range a.Args {
			binds.kids = append(binds.kids, d.pat(p))
		}
		lits := dn("Lits", "")
		for _, l := range a.Lits {
			lits.kids = append(lits.kids, d.expr(l))
		}
		name := a.Variant
		if a.Qual != "" {
			name = a.Qual + "." + a.Variant
		}
		arm := dn("Arm", name, binds, lits)
		if a.Guard != nil {
			arm.kids = append(arm.kids, dn("Guard", "", d.expr(a.Guard)))
		}
		arm.kids = append(arm.kids, d.block(a.Body))
		n.kids = append(n.kids, arm)
	}
	return n
}

func (d *astDumper) pat(p *Pat) *dnode {
	switch {
	case p.Wildcard:
		return dn("Name", "_")
	case p.Lit != nil:
		return dn("PatLit", "", d.expr(p.Lit))
	case p.IsVariant:
		name := p.Name
		if p.Qual != "" {
			name = p.Qual + "." + p.Name
		}
		n := dn("PatV", name)
		for _, s := range p.Subs {
			n.kids = append(n.kids, d.pat(s))
		}
		return n
	}
	return dn("Name", p.Name)
}

func (d *astDumper) exprs(xs []Expr) []*dnode {
	var out []*dnode
	for _, x := range xs {
		out = append(out, d.expr(x))
	}
	return out
}

func (d *astDumper) expr(x Expr) *dnode {
	switch t := x.(type) {
	case *IntLit:
		return dn("IntLit", strconv.FormatInt(t.Val, 10))
	case *FloatLit:
		return dn("FloatLit", strings.ReplaceAll(d.src[t.Start.Off:t.End.Off], "_", ""))
	case *StringLit:
		return dn("StrLit", t.Val)
	case *BoolLit:
		return dn("BoolLit", strconv.FormatBool(t.Val))
	case *NoneLit:
		return dn("NoneLit", "")
	case *Ident:
		return dn("Ident", t.Name)
	case *Unary:
		return dn("Unary", tokNames[t.Op], d.expr(t.X))
	case *Binary:
		return dn("Binary", tokNames[t.Op], d.expr(t.L), d.expr(t.R))
	case *Call:
		return dn("Call", t.Name, d.exprs(t.Args)...)
	case *CallValue:
		return dn("CallValue", "", append([]*dnode{d.expr(t.Fn)}, d.exprs(t.Args)...)...)
	case *TryExpr:
		return dn("Try", "", d.expr(t.X))
	case *InterpExpr:
		return dn("Interp", "", d.exprs(t.Parts)...)
	case *IndexExpr:
		return dn("IndexExpr", "", d.expr(t.X), d.expr(t.Index))
	case *MapLit:
		n := dn("MapLit", "")
		for i := range t.Keys {
			n.kids = append(n.kids, d.expr(t.Keys[i]), d.expr(t.Vals[i]))
		}
		return n
	case *ArrayLit:
		return dn("ArrayLit", "", d.exprs(t.Elems)...)
	case *StructLit:
		n := dn("StructLit", t.Name)
		if t.Base != nil {
			n.kids = append(n.kids, dn("Base", "", d.expr(t.Base)))
		}
		for _, f := range t.Fields {
			n.kids = append(n.kids, dn("FieldInit", f.Name, d.expr(f.Value)))
		}
		return n
	case *FieldExpr:
		return dn("FieldExpr", t.Name, d.expr(t.X))
	case *IfExpr:
		return dn("IfExpr", "", d.ifStmt(t.S))
	case *MatchExpr:
		return dn("MatchExpr", "", d.match(t.M))
	case *Lambda:
		ps := dn("Params", "")
		for _, p := range t.Params {
			ty := dnone()
			if p.Type.Name != "" || p.Type.IsFn {
				ty = d.typ(&p.Type)
			}
			ps.kids = append(ps.kids, dn("Param", p.Name, ty))
		}
		text := "block"
		if t.ExprBody {
			text = "expr"
		}
		return dn("Lambda", text, ps, d.optType(t.Ret), d.block(t.Body))
	}
	panic("ast dump: unknown expression")
}
