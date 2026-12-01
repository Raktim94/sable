package compiler

// Inliner: replaces calls to tiny single-expression functions with the (cloned) body
// expression, parameters substituted. Conservative on purpose:
//   - callee body is one `return E` / one expression statement, <= 14 AST nodes, no `?`, not recursive
//   - every argument is side-effect-free, except at most one argument whose parameter is used exactly once
//   - callee must live in the runtime (rt/) or the build must not be a -g build (traces keep every frame)

type inlineInfo struct {
	fn     *FuncDecl
	body   Expr
	uses   map[*Symbol]int
	params []*Symbol
}

func exprSize(e Expr) int {
	switch x := e.(type) {
	case nil:
		return 0
	case *Unary:
		return 1 + exprSize(x.X)
	case *Binary:
		return 1 + exprSize(x.L) + exprSize(x.R)
	case *Call:
		if x.Lowered != nil {
			return 1000
		}
		n := 1
		for _, a := range x.Args {
			n += exprSize(a)
		}
		return n
	case *FieldExpr:
		return 1 + exprSize(x.X)
	case *IndexExpr:
		return 1 + exprSize(x.X) + exprSize(x.Index)
	case *IntLit, *BoolLit, *StringLit, *Ident, *NoneLit:
		return 1
	}
	return 1000 // anything else (struct literals, interpolation, try, ...) is not inlined
}

func countUses(e Expr, uses map[*Symbol]int) {
	switch x := e.(type) {
	case *Ident:
		if x.Sym != nil {
			uses[x.Sym]++
		}
	case *Unary:
		countUses(x.X, uses)
	case *Binary:
		countUses(x.L, uses)
		countUses(x.R, uses)
	case *Call:
		for _, a := range x.Args {
			countUses(a, uses)
		}
	case *FieldExpr:
		countUses(x.X, uses)
	case *IndexExpr:
		countUses(x.X, uses)
		countUses(x.Index, uses)
	}
}

func callsName(e Expr, name string) bool {
	switch x := e.(type) {
	case *Unary:
		return callsName(x.X, name)
	case *Binary:
		return callsName(x.L, name) || callsName(x.R, name)
	case *Call:
		if x.Name == name {
			return true
		}
		for _, a := range x.Args {
			if callsName(a, name) {
				return true
			}
		}
	case *FieldExpr:
		return callsName(x.X, name)
	case *IndexExpr:
		return callsName(x.X, name) || callsName(x.Index, name)
	}
	return false
}

func candidate(fn *FuncDecl) *inlineInfo {
	if fn.Name == "main" || len(fn.Body.Stmts) != 1 || fn.RetTy.Kind == TResult || fn.RetTy.Kind == TErr {
		return nil
	}
	var body Expr
	switch s := fn.Body.Stmts[0].(type) {
	case *ReturnStmt:
		body = s.Value
	case *ExprStmt:
		if fn.RetTy.Kind == TUnit {
			body = s.X
		}
	}
	if body == nil || body.wrapped() || exprSize(body) > 14 || callsName(body, fn.Name) {
		return nil
	}
	info := &inlineInfo{fn: fn, body: body, uses: map[*Symbol]int{}}
	countUses(body, info.uses)
	for _, p := range fn.Params {
		info.params = append(info.params, p.Sym)
	}
	return info
}

func pure(e Expr) bool {
	if e.wrapped() {
		return false
	}
	switch x := e.(type) {
	case *IntLit, *BoolLit, *StringLit, *NoneLit:
		return true
	case *Ident:
		return x.Sym != nil || x.Const != nil
	case *Unary:
		return pure(x.X)
	case *Binary:
		return pure(x.L) && pure(x.R) && x.Op != SLASH && x.Op != PERCENT // may trap
	case *Call:
		return x.Builtin == "state_addr" && x.Fn == nil
	}
	return false
}

func clone(e Expr, sub map[*Symbol]Expr) Expr {
	switch x := e.(type) {
	case *IntLit:
		c := *x
		return &c
	case *BoolLit:
		c := *x
		return &c
	case *StringLit:
		c := *x
		return &c
	case *NoneLit:
		c := *x
		return &c
	case *Ident:
		if r, ok := sub[x.Sym]; ok && x.Sym != nil {
			return clone(r, nil)
		}
		c := *x
		return &c
	case *Unary:
		c := *x
		c.X = clone(x.X, sub)
		return &c
	case *Binary:
		c := *x
		c.L, c.R = clone(x.L, sub), clone(x.R, sub)
		return &c
	case *Call:
		c := *x
		c.Args = make([]Expr, len(x.Args))
		for i, a := range x.Args {
			c.Args[i] = clone(a, sub)
		}
		return &c
	case *FieldExpr:
		c := *x
		c.X = clone(x.X, sub)
		return &c
	case *IndexExpr:
		c := *x
		c.X, c.Index = clone(x.X, sub), clone(x.Index, sub)
		return &c
	}
	return e
}

type inliner struct {
	cands map[*FuncDecl]*inlineInfo
	debug bool
}

// InlineSmall rewrites f in place.
func InlineSmall(f *File, debug bool) {
	in := &inliner{cands: map[*FuncDecl]*inlineInfo{}, debug: debug}
	for _, fn := range f.Funcs {
		if c := candidate(fn); c != nil && (isRT(fn.File) || !debug) {
			in.cands[fn] = c
		}
	}
	for round := 0; round < 3; round++ { // inlined bodies may contain further inlinable calls
		for _, fn := range f.Funcs {
			in.block(fn.Body)
		}
	}
}

func (in *inliner) block(b *Block) {
	for _, s := range b.Stmts {
		in.stmt(s)
	}
}

func (in *inliner) stmt(st Stmt) {
	switch s := st.(type) {
	case *Block:
		in.block(s)
	case *LetStmt:
		s.Init = in.expr(s.Init)
	case *AssignStmt:
		s.Target, s.Value = in.expr(s.Target), in.expr(s.Value)
	case *ExprStmt:
		s.X = in.expr(s.X)
	case *DeferStmt:
		s.Call = in.expr(s.Call)
	case *ReturnStmt:
		if s.Value != nil {
			s.Value = in.expr(s.Value)
		}
	case *IfStmt:
		s.Cond = in.expr(s.Cond)
		in.block(s.Then)
		if s.Else != nil {
			in.stmt(s.Else)
		}
	case *WhileStmt:
		s.Cond = in.expr(s.Cond)
		in.block(s.Body)
	case *ForStmt:
		if s.Hi != nil {
			s.Lo, s.Hi = in.expr(s.Lo), in.expr(s.Hi)
		} else {
			s.Iter = in.expr(s.Iter)
		}
		in.block(s.Body)
	case *MatchStmt:
		s.X = in.expr(s.X)
		for _, a := range s.Arms {
			if a.Guard != nil {
				a.Guard = in.expr(a.Guard)
			}
			in.block(a.Body)
		}
	}
}

func (in *inliner) expr(e Expr) Expr {
	switch x := e.(type) {
	case *Unary:
		x.X = in.expr(x.X)
	case *Binary:
		x.L, x.R = in.expr(x.L), in.expr(x.R)
	case *FieldExpr:
		x.X = in.expr(x.X)
	case *IndexExpr:
		x.X, x.Index = in.expr(x.X), in.expr(x.Index)
	case *CallValue:
		if x.UFCS != nil {
			wrap := x.Wrap || x.Box || x.Dyn != nil
			x.UFCS.Wrap = wrap // a wrapped call is never replaced by its body
			r := in.expr(x.UFCS)
			x.UFCS.Wrap = false
			if wrap {
				return x
			}
			return r
		}
		x.Fn = in.expr(x.Fn)
		for i := range x.Args {
			x.Args[i] = in.expr(x.Args[i])
		}
	case *IfExpr:
		in.stmt(x.S)
	case *MatchExpr:
		x.M.X = in.expr(x.M.X)
		for _, a := range x.M.Arms {
			if a.Guard != nil {
				a.Guard = in.expr(a.Guard)
			}
			in.block(a.Body)
		}
	case *TryExpr:
		x.X = in.expr(x.X)
	case *InterpExpr:
		for i := range x.Parts {
			x.Parts[i] = in.expr(x.Parts[i])
		}
	case *ArrayLit:
		for i := range x.Elems {
			x.Elems[i] = in.expr(x.Elems[i])
		}
	case *StructLit:
		if x.Base != nil {
			x.Base = in.expr(x.Base)
		}
		for _, f := range x.Fields {
			f.Value = in.expr(f.Value)
		}
	case *Call:
		if x.Lowered != nil {
			x.Lowered = in.expr(x.Lowered)
			return x
		}
		for i := range x.Args {
			x.Args[i] = in.expr(x.Args[i])
		}
		if x.Fn != nil && !x.Wrap && !x.Box && x.Dyn == nil {
			if c, ok := in.cands[x.Fn]; ok && in.canInline(c, x) {
				sub := map[*Symbol]Expr{}
				for i, p := range c.params {
					sub[p] = x.Args[i]
				}
				r := clone(c.body, sub)
				return r
			}
		}
	}
	return e
}

// trivial arguments can neither trap nor have effects: dropping or skipping them is unobservable.
func trivial(e Expr) bool {
	switch x := e.(type) {
	case *IntLit, *BoolLit, *StringLit, *NoneLit, *FloatLit:
		return true
	case *Ident:
		return x.Sym != nil || x.Const != nil
	}
	return false
}

// hasShortCircuit reports whether e contains && or ||, which may skip evaluating an operand.
func hasShortCircuit(e Expr) bool {
	switch x := e.(type) {
	case *Unary:
		return hasShortCircuit(x.X)
	case *Binary:
		return x.Op == ANDAND || x.Op == OROR || x.Op == COALESCE || hasShortCircuit(x.L) || hasShortCircuit(x.R)
	case *Call:
		for _, a := range x.Args {
			if hasShortCircuit(a) {
				return true
			}
		}
	case *FieldExpr:
		return hasShortCircuit(x.X)
	case *IndexExpr:
		return hasShortCircuit(x.X) || hasShortCircuit(x.Index)
	}
	return false
}

func (in *inliner) canInline(c *inlineInfo, call *Call) bool {
	if len(call.Args) != len(c.params) {
		return false
	}
	impure := 0
	for i, a := range call.Args {
		if a.wrapped() {
			return false
		}
		// An argument that can trap (overflow) must still be evaluated exactly once, unconditionally.
		if !trivial(a) && (c.uses[c.params[i]] == 0 || hasShortCircuit(c.body)) {
			return false
		}
		if !pure(a) {
			impure++
			if c.uses[c.params[i]] != 1 {
				return false
			}
		}
	}
	return impure <= 1
}
