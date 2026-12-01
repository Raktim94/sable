package compiler

import (
	"fmt"
	"regexp"
	"strings"
)

// Generics are implemented by monomorphization: every distinct use `Box<Int>`, `first<String>(..)`
// becomes an ordinary struct/enum/function (cloned with the type parameters replaced), checked and
// compiled like hand-written code. There is no runtime cost and no boxing. Type arguments of calls and
// literals are inferred from argument types; there are no trait bounds (a body that does something
// invalid for a particular T is reported when that instance is checked).

type instInfo struct {
	base string
	args []Type
	hole bool // all arguments unresolved: the type of a bare `None`
}

var instInfos = map[string]instInfo{}

type genVariant struct {
	enum *EnumDecl
	tag  int
}

func argKey(t Type) string {
	if t.Kind == TErr {
		return "?"
	}
	return t.String()
}

func instName(base string, args []Type) string {
	parts := make([]string, len(args))
	for i, a := range args {
		parts[i] = argKey(a)
	}
	return base + "<" + strings.Join(parts, ",") + ">"
}

var symSanitize = regexp.MustCompile(`[^A-Za-z0-9_]`)

func (c *Checker) paramMap(params []string, args []Type) map[string]Type {
	m := map[string]Type{}
	for i, p := range params {
		m[p] = args[i]
	}
	return m
}

const maxInstances = 2000

// instLimit reports E0302 and returns false once too many generic instances exist: a generic that
// instantiates itself with ever-growing types (e.g. f<T> calling f<[T]>) would otherwise never finish.
func (c *Checker) instLimit(s, e Pos) bool {
	c.instAt = [2]Pos{s, e}
	if c.instCount < maxInstances {
		return true
	}
	if !c.instLimitHit {
		c.instLimitHit = true
		d := c.ds.add("E0302", "resolution", s, e, fmt.Sprintf("more than %d generic instances: infinite or runaway instantiation", maxInstances))
		d.Help = "a generic type or function is instantiating itself with an ever-growing type argument"
	}
	return false
}

func (c *Checker) holeArgs(n int) []Type { return make([]Type, n) } // zero Type is TErr

// instStruct returns the concrete struct type for g<args>, creating it on first use.
func (c *Checker) instStruct(g *StructDecl, args []Type) Type {
	c.checkTypeBounds(g.Name, g.TypeParams, g.Bounds, args)
	name := instName(g.Name, args)
	if _, ok := c.structs[name]; ok {
		return Type{Kind: TStruct, Name: name}
	}
	ns := &StructDecl{Name: name, File: g.File, Start: g.Start, End: g.End, NameStart: g.NameStart, NameEnd: g.NameEnd}
	sb := c.paramMap(g.TypeParams, args)
	for _, fl := range g.Fields {
		ns.Fields = append(ns.Fields, &Field{Name: fl.Name, Mutable: fl.Mutable, Type: substRef(fl.Type, sb), Index: fl.Index, Start: fl.Start, End: fl.End})
	}
	c.instCount++
	c.structs[name] = ns
	instInfos[name] = instInfo{base: g.Name, args: args}
	c.file.Structs = append(c.file.Structs, ns)
	saved := c.ds.File
	c.ds.File = g.File
	for _, nf := range ns.Fields {
		nf.Ty = c.resolveType(nf.Type)
	}
	c.ds.File = saved
	return Type{Kind: TStruct, Name: name}
}

func (c *Checker) instEnum(g *EnumDecl, args []Type) *EnumDecl {
	c.checkTypeBounds(g.Name, g.TypeParams, g.Bounds, args)
	name := instName(g.Name, args)
	if e, ok := c.enums[name]; ok {
		return e
	}
	ne := &EnumDecl{Name: name, File: g.File, Start: g.Start, End: g.End, NameStart: g.NameStart, NameEnd: g.NameEnd}
	sb := c.paramMap(g.TypeParams, args)
	for _, v := range g.Variants {
		nv := &Variant{Name: v.Name, Tag: v.Tag, Enum: ne, Start: v.Start, End: v.End}
		for _, f := range v.Fields {
			nv.Fields = append(nv.Fields, substRef(f, sb))
		}
		ne.Variants = append(ne.Variants, nv)
	}
	c.instCount++
	c.enums[name] = ne
	hole := true
	for _, a := range args {
		if a.Kind != TErr {
			hole = false
		}
	}
	instInfos[name] = instInfo{base: g.Name, args: args, hole: hole}
	c.file.Enums = append(c.file.Enums, ne)
	saved := c.ds.File
	c.ds.File = g.File
	for _, nv := range ne.Variants {
		for _, tr := range nv.Fields {
			if hole {
				nv.Tys = append(nv.Tys, tyErr)
			} else {
				nv.Tys = append(nv.Tys, c.resolveType(tr))
			}
		}
	}
	c.ds.File = saved
	return ne
}

func (c *Checker) instFunc(g *FuncDecl, args []Type) *FuncDecl {
	key := instName(g.Name, args)
	if fn, ok := c.funcInst[key]; ok {
		return fn
	}
	fn := cloneFuncDecl(g, c.paramMap(g.TypeParams, args))
	fn.Name = key
	fn.Sym = fmt.Sprintf("%s__i%d", symSanitize.ReplaceAllString(g.Name, "_"), len(c.funcInst))
	c.instCount++
	c.funcInst[key] = fn
	c.file.Funcs = append(c.file.Funcs, fn)
	saved := c.ds.File
	c.ds.File = g.File
	for _, p := range fn.Params {
		p.Ty = c.resolveType(p.Type)
	}
	fn.RetTy = tyUnit
	if fn.Ret != nil {
		fn.RetTy = c.resolveType(*fn.Ret)
	}
	c.ds.File = saved
	if g.Name == "debug_string" && len(args) == 1 {
		c.genDebugBody(fn, args[0])
	}
	if (g.Name == "to_json" || g.Name == "from_json") && len(args) == 1 && g.File == "std/json" {
		c.genJSONBody(fn, args[0])
	}
	c.pending = append(c.pending, fn)
	return fn
}

// resolveGenericRef resolves `Name<A, B>` (or a bare generic name, which is an error).
func (c *Checker) resolveGenericRef(tr TypeRef) Type {
	var params []string
	var gs *StructDecl
	var ge *EnumDecl
	if gs = c.genStructs[tr.Name]; gs != nil {
		params = gs.TypeParams
	} else if ge = c.genEnums[tr.Name]; ge != nil {
		params = ge.TypeParams
	} else {
		c.ds.add("E0301", "type", tr.Start, tr.End, fmt.Sprintf("`%s` takes no type arguments", tr.Name))
		return tyErr
	}
	if len(tr.Args) != len(params) {
		d := c.ds.add("E0301", "type", tr.Start, tr.End, fmt.Sprintf("`%s` expects %d type argument(s), found %d", tr.Name, len(params), len(tr.Args)))
		d.Help = fmt.Sprintf("write it as `%s<%s>`", tr.Name, strings.Join(params, ", "))
		return tyErr
	}
	args := make([]Type, len(tr.Args))
	for i, a := range tr.Args {
		args[i] = c.resolveType(a)
		if args[i].Kind == TErr {
			return tyErr
		}
	}
	if !c.instLimit(tr.Start, tr.End) {
		return tyErr
	}
	if gs != nil {
		return c.instStruct(gs, args)
	}
	e := c.instEnum(ge, args)
	return Type{Kind: TEnum, Name: e.Name}
}

// unify binds type parameters by matching a declared type against an argument's actual type.
func (c *Checker) unify(tr TypeRef, t Type, params map[string]bool, bind map[string]Type) {
	if tr.Fixed != nil || t.Kind == TErr {
		return
	}
	switch {
	case tr.IsFn:
		if t.Kind == TFunc {
			sig := funcSigs[t.Name]
			for i, p := range tr.FnParams {
				if i < len(sig.params) {
					c.unify(p, sig.params[i], params, bind)
				}
			}
			if tr.FnRet != nil {
				c.unify(*tr.FnRet, sig.ret, params, bind)
			}
		}
		return
	case tr.Key != nil: // {K: V}
		if t.Kind == TMap {
			kt, vt := t.kv()
			c.unify(*tr.Key, kt, params, bind)
			c.unify(*tr.Elem, vt, params, bind)
		}
		return
	case tr.Elem != nil: // [T]
		if t.Kind == TArray {
			c.unify(*tr.Elem, t.elem(), params, bind)
		}
		return
	case tr.Bang:
		inner := tr
		inner.Bang = false
		if t.Kind == TResult {
			c.unify(inner, t.inner(), params, bind)
		} else {
			c.unify(inner, t, params, bind) // a plain value is implicitly wrapped
		}
		return
	case tr.Opt:
		inner := tr
		inner.Opt = false
		c.unify(inner, t.nonOpt(), params, bind)
		return
	case len(tr.Args) > 0:
		if info, ok := instInfos[t.Name]; ok && info.base == tr.Name && len(info.args) == len(tr.Args) {
			for i, a := range tr.Args {
				c.unify(a, info.args[i], params, bind)
			}
		}
		return
	}
	if params[tr.Name] {
		switch t.Kind {
		case TNone, TEmptyArr, TEmptyMap, TFail, TUnit:
			return // not informative
		}
		if _, done := bind[tr.Name]; !done {
			bind[tr.Name] = t
		}
	}
}

func setOf(names []string) map[string]bool {
	m := map[string]bool{}
	for _, n := range names {
		m[n] = true
	}
	return m
}

// bindArgs returns the inferred arguments in declaration order, or nil after reporting E0300.
func (c *Checker) bindArgs(params []string, bind map[string]Type, what string, s, e Pos) []Type {
	args := make([]Type, len(params))
	for i, p := range params {
		t, ok := bind[p]
		if !ok {
			d := c.ds.add("E0300", "type", s, e, fmt.Sprintf("cannot infer type parameter `%s` of %s", p, what))
			d.Help = "give the arguments concrete types, or add a type annotation to the variable receiving the result"
			return nil
		}
		args[i] = t
	}
	return args
}

func (c *Checker) callGeneric(x *Call, g *FuncDecl) {
	if len(x.Args) != len(g.Params) {
		d := c.ds.add("E0231", "type", x.Start, x.End, fmt.Sprintf("`%s` takes %d argument(s), found %d", x.Name, len(g.Params), len(x.Args)))
		d.Expected, d.Actual = fmt.Sprint(len(g.Params)), fmt.Sprint(len(x.Args))
		return
	}
	params := setOf(g.TypeParams)
	bind := map[string]Type{}
	for i, p := range g.Params {
		if _, open := isOpenLambda(x.Args[i]); !open {
			c.unify(p.Type, x.Args[i].ty(), params, bind)
		}
	}
	for i, p := range g.Params { // lambdas: parameter types from what is already bound, result type bound afterwards
		if lam, open := isOpenLambda(x.Args[i]); open {
			wp, wr := c.lamWantGeneric(p.Type, params, bind)
			c.checkLambda(lam, wp, wr)
			c.unify(p.Type, lam.ty(), params, bind)
		}
	}
	if x.Want != nil && g.Ret != nil { // parameters only the result mentions: `let s: Set<Int> = set_new()`
		c.unify(*g.Ret, *x.Want, params, bind)
	}
	targs := c.bindArgs(g.TypeParams, bind, "`"+x.Name+"`", x.Start, x.End)
	if targs == nil {
		return
	}
	if !c.checkBounds(g, targs, x) {
		return
	}
	if !c.instLimit(x.Start, x.End) {
		return
	}
	fn := c.instFunc(g, targs)
	x.Fn, x.T = fn, fn.RetTy
	for i, p := range fn.Params {
		c.expectAssignable(x.Args[i], p.Ty, fmt.Sprintf("for argument `%s` of `%s`", p.Name, x.Name))
	}
}

// genericVariantCall handles `Some(5)`: infer the enum's type arguments from the payload.
func (c *Checker) genericVariantCall(x *Call, gv *genVariant) {
	ge := gv.enum
	v := ge.Variants[gv.tag]
	if len(x.Args) != len(v.Fields) {
		d := c.ds.add("E0231", "type", x.Start, x.End, fmt.Sprintf("variant `%s` takes %d argument(s), found %d", v.Name, len(v.Fields), len(x.Args)))
		d.Expected, d.Actual = fmt.Sprint(len(v.Fields)), fmt.Sprint(len(x.Args))
		return
	}
	params := setOf(ge.TypeParams)
	bind := map[string]Type{}
	for i, f := range v.Fields {
		c.unify(f, x.Args[i].ty(), params, bind)
	}
	targs := c.bindArgs(ge.TypeParams, bind, "variant `"+v.Name+"` of `"+ge.Name+"`", x.Start, x.End)
	if targs == nil {
		return
	}
	if !c.instLimit(x.Start, x.End) {
		return
	}
	inst := c.instEnum(ge, targs)
	iv := inst.Variants[gv.tag]
	x.Variant, x.T = iv, Type{Kind: TEnum, Name: inst.Name}
	for i := range iv.Fields {
		c.expectAssignable(x.Args[i], iv.Tys[i], fmt.Sprintf("for field %d of `%s`", i+1, v.Name))
	}
}

// genericStructLit infers `Pair { a: 1, b: "x" }` from its field values.
func (c *Checker) genericStructLit(x *StructLit, g *StructDecl) *StructDecl {
	params := setOf(g.TypeParams)
	bind := map[string]Type{}
	for _, f := range x.Fields {
		for _, gf := range g.Fields {
			if gf.Name == f.Name {
				c.unify(gf.Type, f.Value.ty(), params, bind)
			}
		}
	}
	if x.Want != nil { // type arguments the fields cannot show (`Set { m: {} }`) come from the expected type
		if info, ok := instInfos[x.Want.Name]; ok && info.base == g.Name && len(info.args) == len(g.TypeParams) {
			for i, p := range g.TypeParams {
				if got, done := bind[p]; !done || (got != info.args[i] && assignable(info.args[i], got)) {
					bind[p] = info.args[i] // e.g. a plain Int where the context wants an Int?
				}
			}
		}
	}
	targs := c.bindArgs(g.TypeParams, bind, "struct `"+g.Name+"`", x.Start, x.End)
	if targs == nil {
		return nil
	}
	if !c.instLimit(x.Start, x.End) {
		return nil
	}
	t := c.instStruct(g, targs)
	return c.structs[t.Name]
}

// checkTypeBounds verifies that the arguments of a generic struct or enum implement the traits its
// parameters are bounded by (`struct Sorted<T: Ord>`). It reports at c.instAt, the span of the use.
func (c *Checker) checkTypeBounds(name string, params []string, bounds map[string][]string, args []Type) {
	for i, p := range params {
		if i >= len(args) || args[i].Kind == TErr {
			continue
		}
		for _, b := range bounds[p] {
			if c.traits[b] == nil {
				c.ds.add("E0320", "name", c.instAt[0], c.instAt[1], fmt.Sprintf("unknown trait `%s` in a bound of `%s`", b, name))
				continue
			}
			if c.impls[typeKey(args[i])][b] {
				continue
			}
			d := c.ds.add("E0322", "type", c.instAt[0], c.instAt[1], fmt.Sprintf("`%s` does not implement trait `%s`, required by `%s` for `%s`", args[i], b, name, p))
			d.Help = fmt.Sprintf("add `impl %s for %s { ... }`", b, args[i])
		}
	}
}
