package compiler

// Deep cloning of *unchecked* declarations for generic instantiation. Generic functions are never
// checked themselves; each instance gets a fresh copy whose type-parameter names are replaced by
// concrete, pre-resolved types (TypeRef.Fixed). Checker annotations are therefore always empty here.

func substRef(tr TypeRef, subst map[string]Type) TypeRef {
	out := tr
	if tr.Elem != nil {
		e := substRef(*tr.Elem, subst)
		out.Elem = &e
	}
	if tr.Key != nil {
		k := substRef(*tr.Key, subst)
		out.Key = &k
	}
	if tr.IsFn {
		out.FnParams = make([]TypeRef, len(tr.FnParams))
		for i, a := range tr.FnParams {
			out.FnParams[i] = substRef(a, subst)
		}
		out.FnRet = substRefPtr(tr.FnRet, subst)
	}
	if len(tr.Args) > 0 {
		out.Args = make([]TypeRef, len(tr.Args))
		for i, a := range tr.Args {
			out.Args[i] = substRef(a, subst)
		}
	}
	if tr.Elem == nil && tr.Key == nil && len(tr.Args) == 0 && tr.Fixed == nil && !tr.IsFn {
		if t, ok := subst[tr.Name]; ok {
			tt := t
			out.Fixed = &tt
		}
	}
	return out
}

func substRefPtr(tr *TypeRef, subst map[string]Type) *TypeRef {
	if tr == nil {
		return nil
	}
	r := substRef(*tr, subst)
	return &r
}

func cloneFuncDecl(g *FuncDecl, subst map[string]Type) *FuncDecl {
	fn := &FuncDecl{Name: g.Name, File: g.File, Start: g.Start, End: g.End, NameStart: g.NameStart, NameEnd: g.NameEnd}
	for _, p := range g.Params {
		fn.Params = append(fn.Params, &Param{Name: p.Name, Type: substRef(p.Type, subst), Start: p.Start, End: p.End})
	}
	fn.Ret = substRefPtr(g.Ret, subst)
	fn.Body = cloneBlock(g.Body, subst)
	return fn
}

func cloneBlock(b *Block, subst map[string]Type) *Block {
	if b == nil {
		return nil
	}
	nb := &Block{Start: b.Start, End: b.End}
	for _, s := range b.Stmts {
		nb.Stmts = append(nb.Stmts, cloneStmt(s, subst))
	}
	return nb
}

func cloneStmt(st Stmt, sb map[string]Type) Stmt {
	switch s := st.(type) {
	case *Block:
		return cloneBlock(s, sb)
	case *LetStmt:
		return &LetStmt{Name: s.Name, Mutable: s.Mutable, TypeAnn: substRefPtr(s.TypeAnn, sb), Init: cloneExpr(s.Init, sb), Start: s.Start, End: s.End, NameStart: s.NameStart}
	case *AssignStmt:
		return &AssignStmt{Target: cloneExpr(s.Target, sb), Value: cloneExpr(s.Value, sb), Start: s.Start, End: s.End}
	case *ExprStmt:
		return &ExprStmt{X: cloneExpr(s.X, sb), Start: s.Start, End: s.End}
	case *ReturnStmt:
		return &ReturnStmt{Value: cloneExpr(s.Value, sb), Start: s.Start, End: s.End}
	case *DeferStmt:
		return &DeferStmt{Call: cloneExpr(s.Call, sb), Start: s.Start, End: s.End}
	case *IfStmt:
		n := &IfStmt{Cond: cloneExpr(s.Cond, sb), BindName: s.BindName, BindStart: s.BindStart, Then: cloneBlock(s.Then, sb),
			ElseBind: s.ElseBind, ElseStart: s.ElseStart, Start: s.Start, End: s.End}
		if s.Else != nil {
			n.Else = cloneStmt(s.Else, sb)
		}
		return n
	case *WhileStmt:
		return &WhileStmt{Cond: cloneExpr(s.Cond, sb), BindName: s.BindName, BindStart: s.BindStart, Body: cloneBlock(s.Body, sb), Start: s.Start, End: s.End}
	case *ForStmt:
		return &ForStmt{Var: s.Var, VarStart: s.VarStart, IdxVar: s.IdxVar, IdxStart: s.IdxStart, Lo: cloneExpr(s.Lo, sb), Hi: cloneExpr(s.Hi, sb), Iter: cloneExpr(s.Iter, sb),
			Body: cloneBlock(s.Body, sb), Start: s.Start, End: s.End}
	case *MatchStmt:
		n := &MatchStmt{X: cloneExpr(s.X, sb), Start: s.Start, End: s.End}
		for _, a := range s.Arms {
			n.Arms = append(n.Arms, &MatchArm{Variant: a.Variant, Qual: a.Qual, Guard: cloneExpr(a.Guard, sb), Wildcard: a.Wildcard, Lits: cloneExprs(a.Lits, sb), Args: clonePats(a.Args, sb), Body: cloneBlock(a.Body, sb), Start: a.Start, End: a.End})
		}
		return n
	case *BranchStmt:
		c := *s
		return &c
	}
	return st
}

func cloneExprs(es []Expr, sb map[string]Type) []Expr {
	out := make([]Expr, len(es))
	for i, e := range es {
		out[i] = cloneExpr(e, sb)
	}
	return out
}

func cloneExpr(e Expr, sb map[string]Type) Expr {
	if e == nil {
		return nil
	}
	base := func(x Expr) exprBase {
		s, en := x.span()
		return exprBase{Start: s, End: en}
	}
	switch x := e.(type) {
	case *IntLit:
		return &IntLit{exprBase: base(x), Val: x.Val}
	case *FloatLit:
		return &FloatLit{exprBase: base(x), Val: x.Val}
	case *BoolLit:
		return &BoolLit{exprBase: base(x), Val: x.Val}
	case *StringLit:
		return &StringLit{exprBase: base(x), Val: x.Val}
	case *NoneLit:
		return &NoneLit{exprBase: base(x)}
	case *Ident:
		return &Ident{exprBase: base(x), Name: x.Name}
	case *Unary:
		return &Unary{exprBase: base(x), Op: x.Op, X: cloneExpr(x.X, sb)}
	case *Binary:
		return &Binary{exprBase: base(x), Op: x.Op, L: cloneExpr(x.L, sb), R: cloneExpr(x.R, sb)}
	case *Call:
		return &Call{exprBase: base(x), Name: x.Name, NameStart: x.NameStart, NameEnd: x.NameEnd, Args: cloneExprs(x.Args, sb), Want: x.Want}
	case *StructLit:
		n := &StructLit{exprBase: base(x), Name: x.Name, Want: x.Want}
		if x.Base != nil {
			n.Base = cloneExpr(x.Base, sb)
		}
		for _, f := range x.Fields {
			n.Fields = append(n.Fields, &FieldInit{Name: f.Name, Value: cloneExpr(f.Value, sb), Start: f.Start, End: f.End})
		}
		return n
	case *FieldExpr:
		return &FieldExpr{exprBase: base(x), X: cloneExpr(x.X, sb), Name: x.Name, NameStart: x.NameStart}
	case *IndexExpr:
		return &IndexExpr{exprBase: base(x), X: cloneExpr(x.X, sb), Index: cloneExpr(x.Index, sb)}
	case *ArrayLit:
		return &ArrayLit{exprBase: base(x), Elems: cloneExprs(x.Elems, sb)}
	case *MapLit:
		return &MapLit{exprBase: base(x), Keys: cloneExprs(x.Keys, sb), Vals: cloneExprs(x.Vals, sb)}
	case *InterpExpr:
		return &InterpExpr{exprBase: base(x), Parts: cloneExprs(x.Parts, sb)}
	case *CallValue:
		return &CallValue{exprBase: base(x), Fn: cloneExpr(x.Fn, sb), Args: cloneExprs(x.Args, sb)}
	case *TryExpr:
		return &TryExpr{exprBase: base(x), X: cloneExpr(x.X, sb)}
	case *IfExpr:
		return &IfExpr{exprBase: base(x), S: cloneStmt(x.S, sb).(*IfStmt)}
	case *MatchExpr:
		return &MatchExpr{exprBase: base(x), M: cloneStmt(x.M, sb).(*MatchStmt)}
	case *Lambda:
		n := &Lambda{exprBase: base(x), Ret: substRefPtr(x.Ret, sb), Body: cloneBlock(x.Body, sb), ExprBody: x.ExprBody}
		for _, p := range x.Params {
			n.Params = append(n.Params, &Param{Name: p.Name, Type: substRef(p.Type, sb), Start: p.Start, End: p.End})
		}
		return n
	}
	return e
}

func clonePats(ps []*Pat, sb map[string]Type) []*Pat {
	var out []*Pat
	for _, p := range ps {
		out = append(out, &Pat{Name: p.Name, Qual: p.Qual, Wildcard: p.Wildcard, IsVariant: p.IsVariant, Lit: cloneExpr(p.Lit, sb),
			Subs: clonePats(p.Subs, sb), Start: p.Start, End: p.End})
	}
	return out
}
