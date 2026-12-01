package compiler

import "fmt"

type parser struct {
	toks        []Token
	p           int
	ds          *Diagnostics
	noStructLit bool
	dyn         []DynUse // `dyn Trait` types seen, so check can build their dispatch enums
	extra       []Stmt   // statements a desugared construct (tuple destructuring) adds after the one parseStmt returned
}

// tupleName is the generic struct that stands for an n-element tuple (declared in rt/tuple.sb).
// dynName is the enum that stands for `dyn Trait` (built by lowerDyn).
func dynName(trait string) string { return "dyn__" + trait }

func tupleName(n int) string { return fmt.Sprintf("Tuple%d", n) }

// Parse parses a source file into an AST. It reports syntax errors (E01xx) and
// recovers at declaration boundaries.
func Parse(toks []Token, ds *Diagnostics) *File {
	ps := &parser{toks: toks, ds: ds}
	f := &File{}
	for ps.cur().Kind != EOF {
		ps.skipSemis()
		switch ps.cur().Kind {
		case KW_FN:
			if fn := ps.parseFunc(); fn != nil {
				f.Funcs = append(f.Funcs, fn)
			}
		case KW_STRUCT:
			if s := ps.parseStruct(); s != nil {
				f.Structs = append(f.Structs, s)
			}
		case KW_CONST:
			ct := ps.next()
			n, ok := ps.expect(IDENT, "a constant name")
			if !ok {
				ps.syncTop()
				break
			}
			if _, ok := ps.expect(ASSIGN, "`=`"); !ok {
				ps.syncTop()
				break
			}
			x := ps.parseExpr()
			if x == nil {
				ps.syncTop()
				break
			}
			_, e := x.span()
			f.Consts = append(f.Consts, &ConstDecl{Name: n.Text, X: x, Start: ct.Start, End: e, NameStart: n.Start, NameEnd: n.End})
		case KW_IMPORT:
			it := ps.next()
			if p, ok := ps.expect(STRING, "a quoted file path after `import`"); ok {
				f.Imports = append(f.Imports, ImportDecl{Path: p.Text, Start: it.Start, End: p.End})
			}
		case KW_ENUM:
			if e := ps.parseEnum(); e != nil {
				f.Enums = append(f.Enums, e)
			}
		case KW_TRAIT:
			if t := ps.parseTrait(); t != nil {
				f.Traits = append(f.Traits, t)
			}
		case KW_IMPL:
			if im := ps.parseImpl(); im != nil {
				f.Impls = append(f.Impls, im)
			}
		case EOF:
		default:
			t := ps.cur()
			ps.errTok("E0101", "expected `fn`, `struct`, `enum`, `trait`, `impl`, `const` or `import` at top level", t)
			ps.syncTop()
		}
	}
	f.Dyn = ps.dyn
	return f
}

func (ps *parser) cur() Token { return ps.toks[ps.p] }
func (ps *parser) prevEnd() Pos {
	if ps.p == 0 {
		return Pos{}
	}
	return ps.toks[ps.p-1].End
}
func (ps *parser) next() Token {
	t := ps.toks[ps.p]
	if t.Kind != EOF {
		ps.p++
	}
	return t
}
func (ps *parser) skipSemis() {
	for ps.cur().Kind == SEMI {
		ps.next()
	}
}
func (ps *parser) errTok(code, msg string, t Token) *Diagnostic {
	return ps.ds.add(code, "syntax", t.Start, t.End, msg)
}

func describe(t Token) string {
	switch t.Kind {
	case EOF:
		return "end of file"
	case SEMI:
		return "end of line"
	case IDENT:
		return "`" + t.Text + "`"
	case INT:
		return "number " + t.Text
	case STRING:
		return "string literal"
	}
	if t.Text != "" {
		return "`" + t.Text + "`"
	}
	return fmt.Sprintf("token %d", t.Kind)
}

func (ps *parser) expect(k TokKind, what string) (Token, bool) {
	t := ps.cur()
	if t.Kind != k {
		d := ps.errTok("E0102", fmt.Sprintf("expected %s, found %s", what, describe(t)), t)
		d.Expected, d.Actual = what, describe(t)
		return t, false
	}
	return ps.next(), true
}

// syncTop skips tokens until the next top-level declaration.
func (ps *parser) syncTop() {
	depth := 0
	for ps.cur().Kind != EOF {
		switch ps.cur().Kind {
		case LBRACE:
			depth++
		case RBRACE:
			depth--
		case KW_FN, KW_STRUCT, KW_ENUM, KW_IMPORT, KW_CONST:
			if depth <= 0 {
				return
			}
		}
		ps.next()
	}
}

func (ps *parser) parseType() (TypeRef, bool) {
	var tr TypeRef
	if ps.cur().Kind == LPAREN { // tuple type (A, B) = Tuple2<A, B>
		lp := ps.next()
		tr = TypeRef{Start: lp.Start}
		for ps.cur().Kind != RPAREN && ps.cur().Kind != EOF {
			a, ok := ps.parseType()
			if !ok {
				return TypeRef{}, false
			}
			tr.Args = append(tr.Args, a)
			if ps.cur().Kind == COMMA {
				ps.next()
			} else {
				break
			}
		}
		rp, ok := ps.expect(RPAREN, "`)`")
		if !ok {
			return TypeRef{}, false
		}
		if len(tr.Args) < 2 || len(tr.Args) > 4 {
			ps.errTok("E0317", "a tuple type needs 2 to 4 element types", lp)
			return TypeRef{}, false
		}
		tr.Name = tupleName(len(tr.Args))
		tr.End = rp.End
	} else if ps.cur().Kind == KW_FN { // function type: fn(A, B) -> R
		ft := ps.next()
		if _, ok := ps.expect(LPAREN, "`(`"); !ok {
			return TypeRef{}, false
		}
		tr = TypeRef{Name: "fn", IsFn: true, Start: ft.Start}
		for ps.cur().Kind != RPAREN && ps.cur().Kind != EOF {
			a, ok := ps.parseType()
			if !ok {
				return TypeRef{}, false
			}
			tr.FnParams = append(tr.FnParams, a)
			if ps.cur().Kind == COMMA {
				ps.next()
			} else {
				break
			}
		}
		rp, ok := ps.expect(RPAREN, "`)`")
		if !ok {
			return TypeRef{}, false
		}
		tr.End = rp.End
		if ps.cur().Kind == ARROW {
			ps.next()
			r, ok := ps.parseType()
			if !ok {
				return TypeRef{}, false
			}
			tr.FnRet = &r
			tr.End = r.End
		}
	} else if ps.cur().Kind == LBRACE {
		lb := ps.next()
		k, ok := ps.parseType()
		if !ok {
			return TypeRef{}, false
		}
		if _, ok := ps.expect(COLON, "`:` in map type"); !ok {
			return TypeRef{}, false
		}
		v, ok := ps.parseType()
		if !ok {
			return TypeRef{}, false
		}
		rb, ok := ps.expect(RBRACE, "`}`")
		if !ok {
			return TypeRef{}, false
		}
		tr = TypeRef{Name: "{}", Key: &k, Elem: &v, Start: lb.Start, End: rb.End}
	} else if ps.cur().Kind == LBRACKET {
		lb := ps.next()
		el, ok := ps.parseType()
		if !ok {
			return TypeRef{}, false
		}
		rb, ok := ps.expect(RBRACKET, "`]`")
		if !ok {
			return TypeRef{}, false
		}
		tr = TypeRef{Name: "[]", Elem: &el, Start: lb.Start, End: rb.End}
	} else {
		t, ok := ps.expect(IDENT, "a type name")
		if !ok {
			return TypeRef{}, false
		}
		tr = TypeRef{Name: t.Text, Start: t.Start, End: t.End}
		if t.Text == "dyn" && ps.cur().Kind == IDENT { // `dyn Trait`: a value of any type that implements Trait
			tn := ps.next()
			tr.Name, tr.End = dynName(tn.Text), tn.End
			ps.dyn = append(ps.dyn, DynUse{Trait: tn.Text, Start: t.Start, End: tn.End})
		}
		if ps.cur().Kind == LT { // generic instance: Name<A, B>
			ps.next()
			for ps.cur().Kind != GT && ps.cur().Kind != SHR && ps.cur().Kind != EOF {
				a, ok := ps.parseType()
				if !ok {
					return TypeRef{}, false
				}
				tr.Args = append(tr.Args, a)
				if ps.cur().Kind == COMMA {
					ps.next()
				} else {
					break
				}
			}
			endTok := ps.cur()
			if !ps.closeAngle() {
				return TypeRef{}, false
			}
			tr.End = endTok.End
		}
	}
	if ps.cur().Kind == QUESTION {
		tr.Opt = true
		tr.End = ps.next().End
	}
	if ps.cur().Kind == BANG { // `T!` and `T?!` (a result whose value may be none)
		tr.Bang = true
		tr.End = ps.next().End
	}
	return tr, true
}

func (ps *parser) parseStruct() *StructDecl {
	start := ps.next().Start
	name, ok := ps.expect(IDENT, "a struct name")
	if !ok {
		ps.syncTop()
		return nil
	}
	sd := &StructDecl{Name: name.Text, Start: start, NameStart: name.Start, NameEnd: name.End}
	sd.TypeParams, sd.Bounds = ps.parseTypeParamsB()
	if _, ok := ps.expect(LBRACE, "`{`"); !ok {
		ps.syncTop()
		return nil
	}
	for {
		ps.skipSemis()
		if ps.cur().Kind == RBRACE || ps.cur().Kind == EOF {
			break
		}
		f := &Field{Start: ps.cur().Start}
		if ps.cur().Kind == KW_VAR {
			f.Mutable = true
			ps.next()
		}
		n, ok := ps.expect(IDENT, "a field name")
		if !ok {
			ps.syncTop()
			return nil
		}
		f.Name = n.Text
		if _, ok := ps.expect(COLON, "`:` after field name"); !ok {
			ps.syncTop()
			return nil
		}
		tr, ok := ps.parseType()
		if !ok {
			ps.syncTop()
			return nil
		}
		f.Type, f.End = tr, tr.End
		f.Index = len(sd.Fields)
		sd.Fields = append(sd.Fields, f)
		if ps.cur().Kind == COMMA || ps.cur().Kind == SEMI {
			ps.next()
		}
	}
	end, _ := ps.expect(RBRACE, "`}`")
	sd.End = end.End
	return sd
}

func (ps *parser) parseFunc() *FuncDecl { return ps.parseFuncDecl(false) }

// parseFuncDecl parses a function; with noBody (inside a trait) the body may be left out.
func (ps *parser) parseFuncDecl(noBody bool) *FuncDecl {
	start := ps.next().Start
	name, ok := ps.expect(IDENT, "a function name")
	if !ok {
		ps.syncTop()
		return nil
	}
	fn := &FuncDecl{Name: name.Text, Start: start, NameStart: name.Start, NameEnd: name.End}
	fn.TypeParams, fn.Bounds = ps.parseTypeParamsB()
	if _, ok := ps.expect(LPAREN, "`(`"); !ok {
		ps.syncTop()
		return nil
	}
	for ps.cur().Kind != RPAREN && ps.cur().Kind != EOF {
		pn, ok := ps.expect(IDENT, "a parameter name")
		if !ok {
			ps.syncTop()
			return nil
		}
		if pn.Text == "self" && len(fn.Params) == 0 && ps.cur().Kind != COLON { // `self` takes the type of the impl
			fn.Params = append(fn.Params, &Param{Name: "self", Type: TypeRef{Name: "Self", Start: pn.Start, End: pn.End}, Start: pn.Start, End: pn.End})
			if ps.cur().Kind == COMMA {
				ps.next()
				continue
			}
			break
		}
		if _, ok := ps.expect(COLON, "`:` after parameter name"); !ok {
			ps.syncTop()
			return nil
		}
		tr, ok := ps.parseType()
		if !ok {
			ps.syncTop()
			return nil
		}
		fn.Params = append(fn.Params, &Param{Name: pn.Text, Type: tr, Start: pn.Start, End: tr.End})
		if ps.cur().Kind == COMMA {
			ps.next()
		} else {
			break
		}
	}
	if _, ok := ps.expect(RPAREN, "`)`"); !ok {
		ps.syncTop()
		return nil
	}
	if ps.cur().Kind == ARROW {
		ps.next()
		tr, ok := ps.parseType()
		if !ok {
			ps.syncTop()
			return nil
		}
		fn.Ret = &tr
	}
	if noBody && ps.cur().Kind != LBRACE && ps.cur().Kind != ASSIGN {
		fn.End = ps.toks[ps.p-1].End
		return fn
	}
	var body *Block
	if ps.cur().Kind == ASSIGN { // expression-bodied: fn f(x: Int) -> Int = x * x
		eq := ps.next()
		x := ps.parseExpr()
		if x == nil {
			ps.syncTop()
			return nil
		}
		s, e := x.span()
		body = &Block{Start: eq.Start, End: e, Stmts: []Stmt{&ExprStmt{X: x, Start: s, End: e}}}
	} else {
		body = ps.parseBlock()
	}
	if body == nil {
		ps.syncTop()
		return nil
	}
	fn.Body, fn.End = body, body.End
	return fn
}

func (ps *parser) parseBlock() *Block {
	lb, ok := ps.expect(LBRACE, "`{`")
	if !ok {
		return nil
	}
	b := &Block{Start: lb.Start}
	saved := ps.noStructLit
	ps.noStructLit = false
	defer func() { ps.noStructLit = saved }()
	for {
		ps.skipSemis()
		if ps.cur().Kind == RBRACE || ps.cur().Kind == EOF {
			break
		}
		before := ps.p
		s := ps.parseStmt()
		if s != nil {
			b.Stmts = append(b.Stmts, s)
			b.Stmts = append(b.Stmts, ps.extra...)
		}
		ps.extra = nil
		if s == nil {
			ps.recoverStmt() // error already reported; skip without cascading
		}
		if ps.cur().Kind == SEMI {
			ps.next()
		} else if ps.cur().Kind != RBRACE && ps.cur().Kind != EOF {
			t := ps.cur()
			d := ps.errTok("E0103", "expected end of statement, found "+describe(t), t)
			d.Help = "put each statement on its own line or separate with `;`"
			ps.recoverStmt()
		}
		if ps.p == before {
			ps.next()
		}
	}
	rb, ok := ps.expect(RBRACE, "`}`")
	if !ok {
		return nil
	}
	b.End = rb.End
	return b
}

// recoverStmt skips to the next statement boundary inside a block.
func (ps *parser) recoverStmt() {
	depth := 0
	for ps.cur().Kind != EOF {
		switch ps.cur().Kind {
		case LBRACE:
			depth++
		case RBRACE:
			if depth == 0 {
				return
			}
			depth--
		case SEMI:
			if depth == 0 {
				return
			}
		}
		ps.next()
	}
}

func (ps *parser) parseStmt() Stmt {
	t := ps.cur()
	switch t.Kind {
	case KW_LET, KW_VAR:
		return ps.parseLet()
	case KW_RETURN:
		ps.next()
		r := &ReturnStmt{Start: t.Start, End: t.End}
		if ps.cur().Kind != SEMI && ps.cur().Kind != RBRACE {
			r.Value = ps.parseExpr()
			if r.Value != nil {
				_, r.End = r.Value.span()
			}
		}
		return r
	case KW_DEFER:
		ps.next()
		d := &DeferStmt{Start: t.Start, End: t.End}
		d.Call = ps.parseExpr()
		if d.Call == nil {
			return nil
		}
		_, d.End = d.Call.span()
		return d
	case KW_IF:
		return ps.parseIf()
	case KW_WHILE:
		ps.next()
		bindName, bindStart := "", Pos{}
		if ps.cur().Kind == KW_LET {
			ps.next()
			n, ok := ps.expect(IDENT, "a binding name")
			if !ok {
				return nil
			}
			bindName, bindStart = n.Text, n.Start
			if _, ok := ps.expect(ASSIGN, "`=`"); !ok {
				return nil
			}
		}
		ps.noStructLit = true
		cond := ps.parseExpr()
		ps.noStructLit = false
		body := ps.parseBlock()
		if cond == nil || body == nil {
			return nil
		}
		return &WhileStmt{Cond: cond, Body: body, BindName: bindName, BindStart: bindStart, Start: t.Start, End: body.End}
	case KW_FOR:
		ps.next()
		v, ok := ps.expect(IDENT, "a loop variable name")
		if !ok {
			return nil
		}
		fs := &ForStmt{Var: v.Text, VarStart: v.Start, Start: t.Start}
		if ps.cur().Kind == COMMA { // for i, x in xs
			ps.next()
			v2, ok := ps.expect(IDENT, "the element variable name")
			if !ok {
				return nil
			}
			fs.IdxVar, fs.IdxStart = v.Text, v.Start
			fs.Var, fs.VarStart = v2.Text, v2.Start
		}
		if _, ok := ps.expect(KW_IN, "`in`"); !ok {
			return nil
		}
		ps.noStructLit = true
		first := ps.parseExpr()
		if first != nil && ps.cur().Kind == DOTDOT {
			ps.next()
			fs.Lo = first
			fs.Hi = ps.parseExpr()
			if fs.Hi == nil {
				ps.noStructLit = false
				return nil
			}
		} else {
			fs.Iter = first
		}
		ps.noStructLit = false
		if first == nil {
			return nil
		}
		fs.Body = ps.parseBlock()
		if fs.Body == nil {
			return nil
		}
		fs.End = fs.Body.End
		return fs
	case KW_BREAK, KW_CONTINUE:
		ps.next()
		return &BranchStmt{Break: t.Kind == KW_BREAK, Start: t.Start, End: t.End}
	case LBRACE:
		return ps.parseBlock()
	case KW_MATCH:
		return ps.parseMatch()
	}
	x := ps.parseExpr()
	if x == nil {
		ps.recoverStmt()
		return nil
	}
	s, e := x.span()
	if op, ok := map[TokKind]TokKind{PLUSEQ: PLUS, MINUSEQ: MINUS, STAREQ: STAR, SLASHEQ: SLASH, PERCENTEQ: PERCENT}[ps.cur().Kind]; ok {
		opTok := ps.next()
		v := ps.parseExpr()
		if v == nil {
			return nil
		}
		if !pureTarget(x) {
			ps.errTok("E0223", "left side of a compound assignment must be a variable, field or simple index (it is evaluated once)", opTok)
			return nil
		}
		_, e = v.span()
		vs, _ := v.span()
		bin := &Binary{exprBase: exprBase{Start: vs, End: e}, Op: op, L: x, R: v}
		return &AssignStmt{Target: x, Value: bin, Start: s, End: e}
	}
	if ps.cur().Kind == ASSIGN {
		ps.next()
		v := ps.parseExpr()
		if v == nil {
			return nil
		}
		_, e = v.span()
		return &AssignStmt{Target: x, Value: v, Start: s, End: e}
	}
	return &ExprStmt{X: x, Start: s, End: e}
}

// parseTupleLet parses `let (a, b) = expr` (names or `_`) and desugars it to a hidden variable plus one `let` per name:
// `let _t12 = expr; let a = _t12._0; let b = _t12._1`.
func (ps *parser) parseTupleLet(kw Token) Stmt {
	lp := ps.next() // (
	type pat struct {
		name string
		tok  Token
	}
	var pats []pat
	for ps.cur().Kind != RPAREN && ps.cur().Kind != EOF {
		n, ok := ps.expect(IDENT, "a variable name or `_`")
		if !ok {
			return nil
		}
		pats = append(pats, pat{n.Text, n})
		if ps.cur().Kind == COMMA {
			ps.next()
		} else {
			break
		}
	}
	if _, ok := ps.expect(RPAREN, "`)`"); !ok {
		return nil
	}
	if len(pats) < 2 || len(pats) > 4 {
		ps.errTok("E0317", "a tuple pattern needs 2 to 4 names", lp)
		return nil
	}
	if _, ok := ps.expect(ASSIGN, "`=` (variables must be initialised)"); !ok {
		return nil
	}
	init := ps.parseExpr()
	if init == nil {
		return nil
	}
	_, end := init.span()
	hidden := fmt.Sprintf("_t%d", lp.Start.Off)
	first := &LetStmt{Name: hidden, Init: init, Start: kw.Start, End: end, NameStart: lp.Start}
	for i, p := range pats {
		if p.name == "_" {
			continue
		}
		ref := &FieldExpr{exprBase: exprBase{Start: p.tok.Start, End: p.tok.End}, X: &Ident{exprBase: exprBase{Start: p.tok.Start, End: p.tok.End}, Name: hidden}, Name: fmt.Sprintf("_%d", i), NameStart: p.tok.Start}
		ps.extra = append(ps.extra, &LetStmt{Name: p.name, Mutable: kw.Kind == KW_VAR, Init: ref, Start: p.tok.Start, End: p.tok.End, NameStart: p.tok.Start})
	}
	return first
}

func (ps *parser) parseLet() Stmt {
	kw := ps.next()
	if ps.cur().Kind == LPAREN {
		return ps.parseTupleLet(kw)
	}
	n, ok := ps.expect(IDENT, "a variable name")
	if !ok {
		return nil
	}
	ls := &LetStmt{Name: n.Text, Mutable: kw.Kind == KW_VAR, Start: kw.Start, NameStart: n.Start}
	if ps.cur().Kind == COLON {
		ps.next()
		tr, ok := ps.parseType()
		if !ok {
			return nil
		}
		ls.TypeAnn = &tr
	}
	if _, ok := ps.expect(ASSIGN, "`=` (variables must be initialised)"); !ok {
		return nil
	}
	ls.Init = ps.parseExpr()
	if ls.Init == nil {
		return nil
	}
	_, ls.End = ls.Init.span()
	return ls
}

func (ps *parser) parseIf() Stmt {
	t := ps.next()
	is := &IfStmt{Start: t.Start}
	if ps.cur().Kind == KW_LET {
		ps.next()
		n, ok := ps.expect(IDENT, "a binding name")
		if !ok {
			return nil
		}
		is.BindName, is.BindStart = n.Text, n.Start
		if _, ok := ps.expect(ASSIGN, "`=`"); !ok {
			return nil
		}
	}
	ps.noStructLit = true
	is.Cond = ps.parseExpr()
	ps.noStructLit = false
	if is.Cond == nil {
		return nil
	}
	is.Then = ps.parseBlock()
	if is.Then == nil {
		return nil
	}
	is.End = is.Then.End
	if ps.cur().Kind == KW_ELSE {
		ps.next()
		if ps.cur().Kind == KW_IF {
			is.Else = ps.parseIf()
		} else {
			if ps.cur().Kind == IDENT {
				b := ps.next()
				is.ElseBind, is.ElseStart = b.Text, b.Start
			}
			b := ps.parseBlock()
			if b == nil {
				return nil
			}
			is.Else = b
		}
		if is.Else != nil {
			_, is.End = is.Else.pos()
		}
	}
	return is
}

// ---- expressions (precedence climbing) ----

var binPrec = map[TokKind]int{
	COALESCE: 1, OROR: 2, ANDAND: 3,
	EQ: 4, NE: 4, LT: 5, LE: 5, GT: 5, GE: 5,
	PLUS: 6, MINUS: 6, PIPE: 6, CARET: 6, STAR: 7, SLASH: 7, PERCENT: 7, AMP: 7, SHL: 7, SHR: 7,
}

func (ps *parser) parseExpr() Expr { return ps.parseBin(1) }

func (ps *parser) parseBin(minPrec int) Expr {
	l := ps.parseUnary()
	if l == nil {
		return nil
	}
	for {
		op := ps.cur()
		prec, ok := binPrec[op.Kind]
		if !ok || prec < minPrec {
			return l
		}
		ps.next()
		r := ps.parseBin(prec + 1)
		if r == nil {
			return nil
		}
		s, _ := l.span()
		_, e := r.span()
		l = &Binary{exprBase: exprBase{Start: s, End: e}, Op: op.Kind, L: l, R: r}
	}
}

func (ps *parser) parseUnary() Expr {
	t := ps.cur()
	if t.Kind == MINUS || t.Kind == BANG {
		ps.next()
		x := ps.parseUnary()
		if x == nil {
			return nil
		}
		_, e := x.span()
		return &Unary{exprBase: exprBase{Start: t.Start, End: e}, Op: t.Kind, X: x}
	}
	return ps.parsePostfix()
}

func (ps *parser) parsePostfix() Expr {
	x := ps.parsePrimary()
	if x == nil {
		return nil
	}
	for ps.cur().Kind == DOT || ps.cur().Kind == LBRACKET || ps.cur().Kind == QUESTION || ps.cur().Kind == LPAREN {
		if ps.cur().Kind == LPAREN {
			ps.next()
			saved := ps.noStructLit
			ps.noStructLit = false
			var args []Expr
			for ps.cur().Kind != RPAREN && ps.cur().Kind != EOF {
				a := ps.parseExpr()
				if a == nil {
					ps.noStructLit = saved
					return nil
				}
				args = append(args, a)
				if ps.cur().Kind == COMMA {
					ps.next()
				} else {
					break
				}
			}
			ps.noStructLit = saved
			rp, ok := ps.expect(RPAREN, "`)`")
			if !ok {
				return nil
			}
			s, _ := x.span()
			x = &CallValue{exprBase: exprBase{Start: s, End: rp.End}, Fn: x, Args: args}
			continue
		}
		if ps.cur().Kind == QUESTION {
			q := ps.next()
			s, _ := x.span()
			x = &TryExpr{exprBase: exprBase{Start: s, End: q.End}, X: x}
			continue
		}
		if ps.cur().Kind == LBRACKET {
			ps.next()
			saved := ps.noStructLit
			ps.noStructLit = false
			var idx Expr
			if ps.cur().Kind != COLON {
				if idx = ps.parseExpr(); idx == nil {
					ps.noStructLit = saved
					return nil
				}
			}
			if ps.cur().Kind == COLON { // slice: x[lo:hi], x[lo:], x[:hi], x[:]
				colon := ps.next()
				var hi Expr
				if ps.cur().Kind != RBRACKET {
					if hi = ps.parseExpr(); hi == nil {
						ps.noStructLit = saved
						return nil
					}
				}
				ps.noStructLit = saved
				rb, ok := ps.expect(RBRACKET, "`]`")
				if !ok {
					return nil
				}
				s, _ := x.span()
				base := exprBase{Start: s, End: rb.End}
				if idx == nil {
					idx = &IntLit{exprBase: exprBase{Start: colon.Start, End: colon.Start}, Val: 0}
				}
				call := &Call{exprBase: base, Name: "__slice", NameStart: s, NameEnd: s, Args: []Expr{x, idx}}
				if hi != nil {
					call.Args = append(call.Args, hi)
				} else {
					call.Name = "__slice_from"
				}
				x = call
				continue
			}
			ps.noStructLit = saved
			rb, ok := ps.expect(RBRACKET, "`]`")
			if !ok {
				return nil
			}
			s, _ := x.span()
			x = &IndexExpr{exprBase: exprBase{Start: s, End: rb.End}, X: x, Index: idx}
			continue
		}
		ps.next()
		if ps.cur().Kind == INT { // tuple element: t.0 is the field _0
			n := ps.next()
			s, _ := x.span()
			x = &FieldExpr{exprBase: exprBase{Start: s, End: n.End}, X: x, Name: "_" + n.Text, NameStart: n.Start}
			continue
		}
		n, ok := ps.expect(IDENT, "a field name")
		if !ok {
			return nil
		}
		s, _ := x.span()
		x = &FieldExpr{exprBase: exprBase{Start: s, End: n.End}, X: x, Name: n.Text, NameStart: n.Start}
	}
	return x
}

// parseIfExpr parses an `if` / `if let` chain in expression position (every branch needs an `else`).
func (ps *parser) parseIfExpr() Expr {
	tok := ps.cur()
	st := ps.parseIf()
	if st == nil {
		return nil
	}
	is := st.(*IfStmt)
	for cur := is; cur != nil; {
		if cur.Else == nil {
			ps.errTok("E0109", "an `if` used as a value needs an `else` branch", tok)
			return nil
		}
		next, _ := cur.Else.(*IfStmt)
		cur = next
	}
	return &IfExpr{exprBase: exprBase{Start: is.Start, End: is.End}, S: is}
}

// parseLambda parses `fn(a: A, b) -> R { ... }` or `fn(a) = expr` in expression position.
func (ps *parser) parseLambda() Expr {
	ft := ps.next()
	lam := &Lambda{exprBase: exprBase{Start: ft.Start}}
	if _, ok := ps.expect(LPAREN, "`(`"); !ok {
		return nil
	}
	for ps.cur().Kind != RPAREN && ps.cur().Kind != EOF {
		pn, ok := ps.expect(IDENT, "a parameter name")
		if !ok {
			return nil
		}
		prm := &Param{Name: pn.Text, Start: pn.Start, End: pn.End}
		if ps.cur().Kind == COLON {
			ps.next()
			tr, ok := ps.parseType()
			if !ok {
				return nil
			}
			prm.Type, prm.End = tr, tr.End
		}
		lam.Params = append(lam.Params, prm)
		if ps.cur().Kind == COMMA {
			ps.next()
		} else {
			break
		}
	}
	if _, ok := ps.expect(RPAREN, "`)`"); !ok {
		return nil
	}
	if ps.cur().Kind == ARROW {
		ps.next()
		tr, ok := ps.parseType()
		if !ok {
			return nil
		}
		lam.Ret = &tr
	}
	if ps.cur().Kind == ASSIGN {
		eq := ps.next()
		saved := ps.noStructLit
		ps.noStructLit = false
		x := ps.parseExpr()
		ps.noStructLit = saved
		if x == nil {
			return nil
		}
		s, e := x.span()
		lam.Body = &Block{Start: eq.Start, End: e, Stmts: []Stmt{&ExprStmt{X: x, Start: s, End: e}}}
		lam.ExprBody = true
	} else {
		lam.Body = ps.parseBlock()
		if lam.Body == nil {
			return nil
		}
	}
	lam.End = lam.Body.End
	return lam
}

func (ps *parser) parsePrimary() Expr {
	t := ps.cur()
	b := exprBase{Start: t.Start, End: t.End}
	switch t.Kind {
	case KW_FN:
		return ps.parseLambda()
	case KW_IF:
		return ps.parseIfExpr()
	case KW_MATCH:
		m := ps.parseMatch()
		if m == nil {
			return nil
		}
		ms := m.(*MatchStmt)
		return &MatchExpr{exprBase: exprBase{Start: ms.Start, End: ms.End}, M: ms}
	case INT:
		ps.next()
		return &IntLit{exprBase: b, Val: t.Int}
	case FLOAT:
		ps.next()
		return &FloatLit{exprBase: b, Val: t.F}
	case STRING:
		ps.next()
		return &StringLit{exprBase: b, Val: t.Text}
	case INTERP:
		ps.next()
		return ps.parseInterp(t)
	case KW_TRUE, KW_FALSE:
		ps.next()
		return &BoolLit{exprBase: b, Val: t.Kind == KW_TRUE}
	case KW_NONE:
		ps.next()
		return &NoneLit{exprBase: b}
	case LBRACE:
		ps.next()
		ml := &MapLit{}
		saved := ps.noStructLit
		ps.noStructLit = false
		for {
			ps.skipSemis()
			if ps.cur().Kind == RBRACE || ps.cur().Kind == EOF {
				break
			}
			k := ps.parseExpr()
			if k == nil {
				ps.noStructLit = saved
				return nil
			}
			if _, ok := ps.expect(COLON, "`:` between key and value"); !ok {
				ps.noStructLit = saved
				return nil
			}
			v := ps.parseExpr()
			if v == nil {
				ps.noStructLit = saved
				return nil
			}
			ml.Keys = append(ml.Keys, k)
			ml.Vals = append(ml.Vals, v)
			if ps.cur().Kind == COMMA || ps.cur().Kind == SEMI {
				ps.next()
			}
		}
		ps.noStructLit = saved
		rb, ok := ps.expect(RBRACE, "`}`")
		if !ok {
			return nil
		}
		ml.Start, ml.End = t.Start, rb.End
		return ml
	case LBRACKET:
		ps.next()
		al := &ArrayLit{}
		saved := ps.noStructLit
		ps.noStructLit = false
		for ps.cur().Kind != RBRACKET && ps.cur().Kind != EOF {
			el := ps.parseExpr()
			if el == nil {
				ps.noStructLit = saved
				return nil
			}
			al.Elems = append(al.Elems, el)
			if ps.cur().Kind == COMMA {
				ps.next()
			} else {
				break
			}
		}
		ps.noStructLit = saved
		rb, ok := ps.expect(RBRACKET, "`]`")
		if !ok {
			return nil
		}
		al.Start, al.End = t.Start, rb.End
		return al
	case LPAREN:
		ps.next()
		saved := ps.noStructLit
		ps.noStructLit = false
		x := ps.parseExpr()
		if x != nil && ps.cur().Kind == COMMA { // tuple literal (a, b) = Tuple2 { _0: a, _1: b }
			elems := []Expr{x}
			for ps.cur().Kind == COMMA {
				ps.next()
				e := ps.parseExpr()
				if e == nil {
					ps.noStructLit = saved
					return nil
				}
				elems = append(elems, e)
			}
			ps.noStructLit = saved
			rp, ok := ps.expect(RPAREN, "`)`")
			if !ok {
				return nil
			}
			if len(elems) > 4 {
				ps.errTok("E0317", "tuples have 2 to 4 elements", t)
				return nil
			}
			sl := &StructLit{Name: tupleName(len(elems))}
			for i, e := range elems {
				s, en := e.span()
				sl.Fields = append(sl.Fields, &FieldInit{Name: fmt.Sprintf("_%d", i), Value: e, Start: s, End: en})
			}
			sl.Start, sl.End = t.Start, rp.End
			return sl
		}
		ps.noStructLit = saved
		if x == nil {
			return nil
		}
		if _, ok := ps.expect(RPAREN, "`)`"); !ok {
			return nil
		}
		return x
	case IDENT:
		ps.next()
		if ps.cur().Kind == LPAREN {
			return ps.parseCall(t)
		}
		if ps.cur().Kind == LBRACE && !ps.noStructLit && t.Text[0] >= 'A' && t.Text[0] <= 'Z' {
			return ps.parseStructLit(t)
		}
		return &Ident{exprBase: b, Name: t.Text}
	}
	d := ps.errTok("E0104", "expected an expression, found "+describe(t), t)
	d.Expected, d.Actual = "expression", describe(t)
	return nil
}

func (ps *parser) parseCall(name Token) Expr {
	ps.next() // (
	c := &Call{Name: name.Text, NameStart: name.Start, NameEnd: name.End}
	saved := ps.noStructLit
	ps.noStructLit = false
	defer func() { ps.noStructLit = saved }()
	for ps.cur().Kind != RPAREN && ps.cur().Kind != EOF {
		a := ps.parseExpr()
		if a == nil {
			return nil
		}
		c.Args = append(c.Args, a)
		if ps.cur().Kind == COMMA {
			ps.next()
		} else {
			break
		}
	}
	rp, ok := ps.expect(RPAREN, "`)`")
	if !ok {
		return nil
	}
	c.Start, c.End = name.Start, rp.End
	return c
}

func (ps *parser) parseStructLit(name Token) Expr {
	ps.next() // {
	sl := &StructLit{Name: name.Text}
	saved := ps.noStructLit
	ps.noStructLit = false
	defer func() { ps.noStructLit = saved }()
	ps.skipSemis()
	if ps.cur().Kind == DOTDOT { // struct update: `P { ..base, x: 1 }`
		ps.next()
		sl.Base = ps.parseExpr()
		if sl.Base == nil {
			return nil
		}
		if ps.cur().Kind == COMMA || ps.cur().Kind == SEMI {
			ps.next()
		}
	}
	for {
		ps.skipSemis()
		if ps.cur().Kind == RBRACE || ps.cur().Kind == EOF {
			break
		}
		fn, ok := ps.expect(IDENT, "a field name")
		if !ok {
			return nil
		}
		var v Expr
		if k := ps.cur().Kind; k == COMMA || k == SEMI || k == RBRACE { // shorthand `P { x, y }`
			v = &Ident{exprBase: exprBase{Start: fn.Start, End: fn.End}, Name: fn.Text}
		} else {
			if _, ok := ps.expect(COLON, "`:` after field name"); !ok {
				return nil
			}
			v = ps.parseExpr()
			if v == nil {
				return nil
			}
		}
		_, e := v.span()
		sl.Fields = append(sl.Fields, &FieldInit{Name: fn.Text, Value: v, Start: fn.Start, End: e})
		if ps.cur().Kind == COMMA || ps.cur().Kind == SEMI {
			ps.next()
		}
	}
	rb, ok := ps.expect(RBRACE, "`}`")
	if !ok {
		return nil
	}
	sl.Start, sl.End = name.Start, rb.End
	return sl
}

func (ps *parser) parseEnum() *EnumDecl {
	start := ps.next().Start
	name, ok := ps.expect(IDENT, "an enum name")
	if !ok {
		ps.syncTop()
		return nil
	}
	ed := &EnumDecl{Name: name.Text, Start: start, NameStart: name.Start, NameEnd: name.End}
	ed.TypeParams, ed.Bounds = ps.parseTypeParamsB()
	if _, ok := ps.expect(LBRACE, "`{`"); !ok {
		ps.syncTop()
		return nil
	}
	for {
		ps.skipSemis()
		if ps.cur().Kind == RBRACE || ps.cur().Kind == EOF {
			break
		}
		vn, ok := ps.expect(IDENT, "a variant name")
		if !ok {
			ps.syncTop()
			return nil
		}
		v := &Variant{Name: vn.Text, Tag: len(ed.Variants), Enum: ed, Start: vn.Start, End: vn.End}
		if ps.cur().Kind == LPAREN {
			ps.next()
			for ps.cur().Kind != RPAREN && ps.cur().Kind != EOF {
				tr, ok := ps.parseType()
				if !ok {
					ps.syncTop()
					return nil
				}
				v.Fields = append(v.Fields, tr)
				if ps.cur().Kind == COMMA {
					ps.next()
				} else {
					break
				}
			}
			rp, ok := ps.expect(RPAREN, "`)`")
			if !ok {
				ps.syncTop()
				return nil
			}
			v.End = rp.End
		}
		ed.Variants = append(ed.Variants, v)
		if ps.cur().Kind == COMMA || ps.cur().Kind == SEMI {
			ps.next()
		}
	}
	end, _ := ps.expect(RBRACE, "`}`")
	ed.End = end.End
	return ed
}

// parsePatLit parses an Int, String or Bool literal pattern (negative ints allowed); nil if the token is not one.
func (ps *parser) parsePatLit() Expr {
	t := ps.cur()
	b := exprBase{Start: t.Start, End: t.End}
	switch t.Kind {
	case INT:
		ps.next()
		return &IntLit{exprBase: b, Val: t.Int}
	case MINUS:
		if ps.toks[ps.p+1].Kind == INT {
			ps.next()
			n := ps.next()
			return &IntLit{exprBase: exprBase{Start: t.Start, End: n.End}, Val: -n.Int}
		}
	case STRING:
		ps.next()
		return &StringLit{exprBase: b, Val: t.Text}
	case KW_TRUE, KW_FALSE:
		ps.next()
		return &BoolLit{exprBase: b, Val: t.Kind == KW_TRUE}
	}
	return nil
}

// parseSubPat parses a pattern nested in `Variant( ... )`.
func (ps *parser) parseSubPat() *Pat {
	if lit := ps.parsePatLit(); lit != nil {
		a, b := lit.span()
		return &Pat{Lit: lit, Start: a, End: b}
	}
	id, ok := ps.expect(IDENT, "a binding name, a literal or a variant pattern")
	if !ok {
		return nil
	}
	p := &Pat{Name: id.Text, Start: id.Start, End: id.End}
	if id.Text == "_" {
		p.Wildcard, p.Name = true, ""
		return p
	}
	if ps.cur().Kind == DOT {
		ps.next()
		vn, ok := ps.expect(IDENT, "a variant name after `.`")
		if !ok {
			return nil
		}
		p.Qual, p.Name, p.IsVariant, p.End = id.Text, vn.Text, true, vn.End
	}
	if ps.cur().Kind == LPAREN {
		ps.next()
		p.IsVariant = true
		for ps.cur().Kind != RPAREN && ps.cur().Kind != EOF {
			sp := ps.parseSubPat()
			if sp == nil {
				return nil
			}
			p.Subs = append(p.Subs, sp)
			if ps.cur().Kind == COMMA {
				ps.next()
			} else {
				break
			}
		}
		rp, ok := ps.expect(RPAREN, "`)`")
		if !ok {
			return nil
		}
		p.End = rp.End
	}
	return p
}

func (ps *parser) parseMatch() Stmt {
	t := ps.next()
	ps.noStructLit = true
	x := ps.parseExpr()
	ps.noStructLit = false
	if x == nil {
		return nil
	}
	if _, ok := ps.expect(LBRACE, "`{`"); !ok {
		return nil
	}
	ms := &MatchStmt{X: x, Start: t.Start}
	for {
		ps.skipSemis()
		if ps.cur().Kind == RBRACE || ps.cur().Kind == EOF {
			break
		}
		arm := &MatchArm{Start: ps.cur().Start}
		if lit := ps.parsePatLit(); lit != nil {
			arm.Lits = append(arm.Lits, lit)
			for ps.cur().Kind == PIPE {
				ps.next()
				l2 := ps.parsePatLit()
				if l2 == nil {
					ps.errTok("E0110", "expected a literal pattern after `|`", ps.cur())
					return nil
				}
				arm.Lits = append(arm.Lits, l2)
			}
		} else {
			pn, ok := ps.expect(IDENT, "a variant name, a literal or `_`")
			if !ok {
				return nil
			}
			arm.Variant, arm.Wildcard = pn.Text, pn.Text == "_"
			if ps.cur().Kind == DOT && !arm.Wildcard {
				ps.next()
				vn, ok := ps.expect(IDENT, "a variant name after `.`")
				if !ok {
					return nil
				}
				arm.Qual, arm.Variant = pn.Text, vn.Text
			}
			if ps.cur().Kind == LPAREN {
				ps.next()
				for ps.cur().Kind != RPAREN && ps.cur().Kind != EOF {
					p := ps.parseSubPat()
					if p == nil {
						return nil
					}
					arm.Args = append(arm.Args, p)
					if ps.cur().Kind == COMMA {
						ps.next()
					} else {
						break
					}
				}
				if _, ok := ps.expect(RPAREN, "`)`"); !ok {
					return nil
				}
			}
		}
		if ps.cur().Kind == KW_IF {
			ps.next()
			if arm.Guard = ps.parseExpr(); arm.Guard == nil {
				return nil
			}
		}
		fat, ok := ps.expect(FATARROW, "`=>`")
		if !ok {
			return nil
		}
		switch ps.cur().Kind {
		case LBRACE:
			arm.Body = ps.parseBlock()
		case KW_RETURN, KW_BREAK, KW_CONTINUE:
			st := ps.parseStmt()
			if st != nil {
				a, b := st.pos()
				arm.Body = &Block{Start: a, End: b, Stmts: []Stmt{st}}
			}
		default: // `Pattern => expr`
			x := ps.parseExpr()
			if x != nil {
				a, b := x.span()
				arm.Body = &Block{Start: fat.Start, End: b, Stmts: []Stmt{&ExprStmt{X: x, Start: a, End: b}}}
			}
		}
		if arm.Body == nil {
			return nil
		}
		if ps.cur().Kind == COMMA {
			ps.next()
		}
		arm.End = arm.Body.End
		ms.Arms = append(ms.Arms, arm)
	}
	rb, ok := ps.expect(RBRACE, "`}`")
	if !ok {
		return nil
	}
	ms.End = rb.End
	return ms
}

// pureTarget reports whether evaluating x twice has no side effects (no calls), so
// `x op= e` can be rewritten as `x = x op e`.
func pureTarget(x Expr) bool {
	switch t := x.(type) {
	case *Ident, *IntLit, *StringLit, *BoolLit, *FloatLit:
		return true
	case *FieldExpr:
		return pureTarget(t.X)
	case *IndexExpr:
		return pureTarget(t.X) && pureTarget(t.Index)
	case *Unary:
		return pureTarget(t.X)
	case *Binary:
		return pureTarget(t.L) && pureTarget(t.R)
	}
	return false
}

// parseInterp parses the expression pieces of an interpolated string.
func (ps *parser) parseInterp(t Token) Expr {
	ie := &InterpExpr{exprBase: exprBase{Start: t.Start, End: t.End}}
	for _, p := range t.Parts {
		if !p.IsEx {
			ie.Parts = append(ie.Parts, &StringLit{exprBase: exprBase{Start: t.Start, End: t.End}, Val: p.Lit})
			continue
		}
		sub := &Diagnostics{File: ps.ds.File}
		toks := Lex(p.Src, sub)
		for i := range toks { // map sub-lexer positions back into the file
			for _, pp := range []*Pos{&toks[i].Start, &toks[i].End} {
				if pp.Line == 1 {
					pp.Col += p.Off.Col - 1
				}
				pp.Line += p.Off.Line - 1
				pp.Off += p.Off.Off
			}
		}
		ps.ds.List = append(ps.ds.List, sub.List...)
		sp := &parser{toks: toks, ds: ps.ds}
		x := sp.parseExpr()
		if x == nil {
			return nil
		}
		for sp.cur().Kind == SEMI {
			sp.next()
		}
		if sp.cur().Kind != EOF {
			ps.errTok("E0105", "unexpected "+describe(sp.cur())+" in `${...}`", sp.cur())
			return nil
		}
		ie.Parts = append(ie.Parts, x)
	}
	return ie
}

// parseTypeParamsB parses `<T, U: Trait + Other>` and returns the names and the bounds per name.
func (ps *parser) parseTypeParamsB() ([]string, map[string][]string) {
	if ps.cur().Kind != LT {
		return nil, nil
	}
	ps.next()
	var names []string
	var bounds map[string][]string
	for ps.cur().Kind != GT && ps.cur().Kind != EOF {
		n, ok := ps.expect(IDENT, "a type parameter name")
		if !ok {
			return names, bounds
		}
		names = append(names, n.Text)
		if ps.cur().Kind == COLON {
			ps.next()
			for {
				b, ok := ps.expect(IDENT, "a trait name")
				if !ok {
					return names, bounds
				}
				if bounds == nil {
					bounds = map[string][]string{}
				}
				bounds[n.Text] = append(bounds[n.Text], b.Text)
				if ps.cur().Kind != PLUS {
					break
				}
				ps.next()
			}
		}
		if ps.cur().Kind == COMMA {
			ps.next()
		} else {
			break
		}
	}
	ps.expect(GT, "`>`")
	return names, bounds
}

// parseTrait parses `trait Name { fn m(self) -> T ... }`; a method without a body is required.
func (ps *parser) parseTrait() *TraitDecl {
	start := ps.next().Start
	name, ok := ps.expect(IDENT, "a trait name")
	if !ok {
		ps.syncTop()
		return nil
	}
	td := &TraitDecl{Name: name.Text, Start: start, NameStart: name.Start, NameEnd: name.End}
	if _, ok := ps.expect(LBRACE, "`{`"); !ok {
		ps.syncTop()
		return nil
	}
	for {
		ps.skipSemis()
		if ps.cur().Kind == RBRACE || ps.cur().Kind == EOF {
			break
		}
		if ps.cur().Kind != KW_FN {
			ps.errTok("E0101", "expected `fn` in a trait", ps.cur())
			ps.syncTop()
			return nil
		}
		fn := ps.parseFuncDecl(true)
		if fn == nil {
			return nil
		}
		td.Methods = append(td.Methods, fn)
	}
	rb, ok := ps.expect(RBRACE, "`}`")
	if !ok {
		return nil
	}
	td.End = rb.End
	return td
}

// parseImpl parses `impl Trait for Type { ... }` or `impl Type { ... }`.
func (ps *parser) parseImpl() *ImplDecl {
	start := ps.next().Start
	tparams, bounds := ps.parseTypeParamsB()
	first, ok := ps.expect(IDENT, "a trait or type name")
	if !ok {
		ps.syncTop()
		return nil
	}
	im := &ImplDecl{Type: first.Text, Start: start, TypeStart: first.Start, TypeEnd: first.End, TypeParams: tparams, Bounds: bounds}
	if ps.cur().Kind == KW_FOR {
		ps.next()
		tr, ok := ps.parseType()
		if !ok {
			ps.syncTop()
			return nil
		}
		im.Trait, im.Type, im.TypeStart, im.TypeEnd, im.TypeArgs = first.Text, tr.Name, tr.Start, tr.End, tr.Args
	} else if ps.cur().Kind == LT { // `impl Box<T> { ... }`
		ps.p--
		tr, ok := ps.parseType()
		if !ok {
			ps.syncTop()
			return nil
		}
		im.TypeEnd, im.TypeArgs = tr.End, tr.Args
	}
	if _, ok := ps.expect(LBRACE, "`{`"); !ok {
		ps.syncTop()
		return nil
	}
	for {
		ps.skipSemis()
		if ps.cur().Kind == RBRACE || ps.cur().Kind == EOF {
			break
		}
		if ps.cur().Kind != KW_FN {
			ps.errTok("E0101", "expected `fn` in an impl", ps.cur())
			ps.syncTop()
			return nil
		}
		fn := ps.parseFunc()
		if fn == nil {
			return nil
		}
		im.Methods = append(im.Methods, fn)
	}
	rb, ok := ps.expect(RBRACE, "`}`")
	if !ok {
		return nil
	}
	im.End = rb.End
	return im
}

// closeAngle consumes one `>`, splitting a `>>` token so `Box<Box<Int>>` parses.
func (ps *parser) closeAngle() bool {
	switch ps.cur().Kind {
	case GT:
		ps.next()
		return true
	case SHR:
		ps.toks[ps.p].Kind = GT
		ps.toks[ps.p].Text = ">"
		ps.toks[ps.p].Start.Off++
		ps.toks[ps.p].Start.Col++
		return true
	}
	t := ps.cur()
	d := ps.errTok("E0102", "expected `>`, found "+describe(t), t)
	d.Expected, d.Actual = "`>`", describe(t)
	return false
}
