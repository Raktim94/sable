package compiler

import "strings"

// TyKind is the kind of a Sable type.
type TyKind int

const (
	TErr TyKind = iota // poisoned type after an error; suppresses cascades
	TInt
	TBool
	TString
	TUnit
	TStruct
	TNone // type of the literal `none`
	TEnum
	TResult   // T! : success value or Error; Name = inner type string
	TError    // built-in Error value (message, trace, code)
	TFail     // type of fail(...) expressions; assignable to any T!
	TMap      // {K: V}; Name = "K|V" canonical key|value
	TEmptyMap // the literal {}
	TFloat    // 64-bit IEEE-754 double, carried as raw bits in general registers
	TFunc     // function value; Name = canonical "fn(A,B)->R" (no captures)
	TArray    // growable, bounds-checked; Name = canonical element type
	TEmptyArr // the literal []
)

// Type is a value-comparable type. An optional T? is a nullable pointer; for
// Int/Float/Bool it points at a one-word heap box.
type Type struct {
	Kind TyKind
	Name string // struct name for TStruct
	Opt  bool
}

var (
	tyErr    = Type{Kind: TErr}
	tyInt    = Type{Kind: TInt}
	tyBool   = Type{Kind: TBool}
	tyString = Type{Kind: TString}
	tyUnit   = Type{Kind: TUnit}
	tyNone   = Type{Kind: TNone}
)

func (t Type) String() string {
	var s string
	switch t.Kind {
	case TErr:
		return "<error>"
	case TInt:
		s = "Int"
		if t.Name != "" {
			s = t.Name // a sized integer: U8, U16, U32, I8, I16, I32
		}
	case TBool:
		s = "Bool"
	case TString:
		s = "String"
	case TFloat:
		s = "Float"
	case TUnit:
		s = "Unit"
	case TStruct, TEnum:
		s = t.Name
		if strings.HasPrefix(s, "dyn__") && !strings.Contains(s[5:], "__") {
			s = "dyn " + s[5:]
		}
	case TFunc:
		s = t.Name
	case TArray:
		s = "[" + t.Name + "]"
	case TMap:
		k, v := t.kv()
		s = "{" + k.String() + ": " + v.String() + "}"
	case TEmptyMap:
		return "{}"
	case TResult:
		s = t.Name + "!"
	case TError:
		s = "Error"
	case TFail:
		return "fail(...)"
	case TEmptyArr:
		return "[]"
	case TNone:
		return "none"
	}
	if t.Opt {
		s += "?"
	}
	return s
}

// IsRef reports whether values of the type are GC-managed pointers.
func (t Type) IsRef() bool {
	return t.Opt || t.Kind == TFunc || t.Kind == TString || t.Kind == TStruct || t.Kind == TNone || t.Kind == TEnum || t.Kind == TArray || t.Kind == TEmptyArr || t.Kind == TMap || t.Kind == TEmptyMap || t.Kind == TResult || t.Kind == TError || t.Kind == TFail
}

// arrElems maps an array type's canonical name to its element type.
var arrElems = map[string]Type{}

func (t Type) elem() Type { return arrElems[t.Name] }

// funcSigs maps a function type's canonical name to its parameter and result types.
var funcSigs = map[string]struct {
	params []Type
	ret    Type
}{}

// mapElems maps a map type's canonical name to its key and value types.
var mapElems = map[string][2]Type{}

func (t Type) kv() (Type, Type) { e := mapElems[t.Name]; return e[0], e[1] }

// resElems maps a result type's canonical name to its success type.
var resElems = map[string]Type{}

func (t Type) inner() Type { return resElems[t.Name] }

func isUnitResult(t Type) bool { return t.Kind == TResult && t.inner().Kind == TUnit }

func (t Type) nonOpt() Type { t.Opt = false; return t }

// ---- declarations ----

type TypeRef struct {
	Name       string
	Elem       *TypeRef  // non-nil for [T] and for the value type of {K: V}
	Key        *TypeRef  // non-nil for {K: V}
	Args       []TypeRef // type arguments: Name<A, B>
	IsFn       bool      // fn(A, B) -> R
	FnParams   []TypeRef
	FnRet      *TypeRef
	Fixed      *Type // pre-resolved type (set when a type parameter is substituted)
	Bang       bool  // T!
	Opt        bool
	Start, End Pos
}

type Field struct {
	Name       string
	Mutable    bool
	Type       TypeRef
	Ty         Type
	Index      int
	Start, End Pos
}

type StructDecl struct {
	File       string              // defining source file (for diagnostics)
	TypeParams []string            // generic type parameters: fn f<T, U>
	Bounds     map[string][]string // trait bounds: struct Sorted<T: Ord>
	Name       string
	Fields     []*Field
	Start, End Pos
	NameStart  Pos
	NameEnd    Pos
}

func (s *StructDecl) field(name string) *Field {
	for _, f := range s.Fields {
		if f.Name == name {
			return f
		}
	}
	return nil
}

type Param struct {
	Name       string
	Type       TypeRef
	Ty         Type
	Sym        *Symbol
	Start, End Pos
}

type FuncDecl struct {
	Sym        string              // assembler symbol suffix for generic instances
	File       string              // defining source file (for diagnostics)
	TypeParams []string            // generic type parameters: fn f<T, U>
	Bounds     map[string][]string // trait bounds per type parameter: fn f<T: Show + Eq>
	Name       string
	Params     []*Param
	Ret        *TypeRef
	RetTy      Type
	Body       *Block
	Start, End Pos
	NameStart  Pos
	NameEnd    Pos
	Caps       []lamCap // lambdas: variables copied out of the closure object on entry
	IsLambda   bool
}

type ImportDecl struct {
	Path       string
	Start, End Pos
}

// ConstDecl is `const NAME = <constant Int expression>`.
type ConstDecl struct {
	Name       string
	X          Expr
	File       string
	Val        int64
	IsStr      bool // `const NAME = "literal"`
	Str        string
	state      int // 0 unresolved, 1 resolving, 2 done
	Start, End Pos
	NameStart  Pos
	NameEnd    Pos
}

type File struct {
	Consts  []*ConstDecl
	Imports []ImportDecl
	Enums   []*EnumDecl
	Structs []*StructDecl
	Funcs   []*FuncDecl
	Traits  []*TraitDecl
	Impls   []*ImplDecl
	Dyn     []DynUse
	Lets    []LetRec // every checked `let`/`var` binding (for editor tooling)
}

// LetRec records one local variable declaration for the language server index.
type LetRec struct {
	Sym        *Symbol
	File       string
	Start, End Pos
}

// DynUse records one `dyn Trait` written in the source.
type DynUse struct {
	Trait      string
	File       string
	Start, End Pos
}

// TraitDecl is `trait Name { fn m(self) -> T  fn d(self) -> T { default body } }`.
// Traits are checked statically: an `impl` adds methods named Type__m that
// `x.m()` resolves to, and a bound `<T: Name>` is checked when a generic is instantiated.
type TraitDecl struct {
	Name       string
	Methods    []*FuncDecl // Body == nil for a required method
	File       string
	Start, End Pos
	NameStart  Pos
	NameEnd    Pos
}

// ImplDecl is `impl Trait for Type { ... }` or, with Trait == "", `impl Type { ... }`.
type ImplDecl struct {
	Trait      string
	Type       string
	TypeParams []string            // impl<T, U: Show> ...
	Bounds     map[string][]string // bounds on those parameters
	TypeArgs   []TypeRef           // the written arguments of a generic target: Box<T>
	Methods    []*FuncDecl
	File       string
	Start, End Pos
	TypeStart  Pos
	TypeEnd    Pos
}

// Variant is one case of an enum. Heap layout: field 0 = tag, then payload.
type Variant struct {
	Name       string
	Fields     []TypeRef
	Tys        []Type
	Tag        int
	Enum       *EnumDecl
	Start, End Pos
}

type EnumDecl struct {
	File       string              // defining source file (for diagnostics)
	TypeParams []string            // generic type parameters: fn f<T, U>
	Bounds     map[string][]string // trait bounds: enum Tree<T: Ord>
	Name       string
	Variants   []*Variant
	Start, End Pos
	NameStart  Pos
	NameEnd    Pos
}

type MatchArm struct {
	Variant    string
	Wildcard   bool
	Args       []*Pat // patterns for the variant's fields: `Circle(r)`, `Some(Circle(0))`, `Rect(_, h)`
	Body       *Block
	V          *Variant
	Lits       []Expr // literal patterns (Int, String, Bool): `1 | 2 =>`
	Qual       string // `Enum.Variant(..)`: the enum name written before the variant
	Guard      Expr   // `pattern if cond =>`: the arm matches only when cond is true
	Start, End Pos
}

// Pat is a pattern inside a variant pattern's parentheses: `_`, a binding
// name, a literal, or a nested variant pattern (`Circle(r)`, `Shape.Empty`).
// A bare name that is a variant of the expected enum (`Some(Red)`) is a
// variant pattern; any other bare name binds the value.
type Pat struct {
	Name       string // binding name, or the variant name when IsVariant / resolved to V
	Qual       string // `Enum.` written before the variant
	Wildcard   bool
	IsVariant  bool // written with parentheses or a qualifier
	Lit        Expr
	Subs       []*Pat
	V          *Variant // resolved variant (nil for bindings, literals and wildcards)
	Sym        *Symbol  // binding symbol
	Start, End Pos
}

// irrefutable reports whether the pattern matches every value (it binds or ignores).
func (p *Pat) irrefutable() bool {
	return p.Wildcard || (p.Lit == nil && p.V == nil && !p.IsVariant)
}

type MatchStmt struct {
	X          Expr
	Arms       []*MatchArm
	Start, End Pos
}

func (s *MatchStmt) pos() (Pos, Pos) { return s.Start, s.End }

// ---- statements ----

type Stmt interface{ pos() (Pos, Pos) }

type Block struct {
	Stmts      []Stmt
	Start, End Pos
}

type LetStmt struct {
	Name       string
	Mutable    bool
	TypeAnn    *TypeRef
	Init       Expr
	Start, End Pos
	NameStart  Pos
	Sym        *Symbol
}

type AssignStmt struct {
	Target     Expr // *Ident or *FieldExpr
	Value      Expr
	Start, End Pos
}

type ExprStmt struct {
	X          Expr
	Start, End Pos
}

type ReturnStmt struct {
	Value      Expr
	Start, End Pos
}

// DeferStmt: `defer call(...)` runs the call when the enclosing block exits,
// on every path (fall through, return, `?`, break, continue). Defers in a
// block run last-in first-out.
type DeferStmt struct {
	Call       Expr
	Start, End Pos
}

type IfStmt struct {
	Cond       Expr
	BindName   string // `if let name = Cond`
	BindStart  Pos
	BindSym    *Symbol
	Then       *Block
	Else       Stmt   // *Block or *IfStmt or nil
	ElseBind   string // `else name {` binds the Error of a failed T!
	ElseStart  Pos
	ElseSym    *Symbol
	Start, End Pos
}

type WhileStmt struct {
	Cond       Expr
	BindName   string // `while let name = Cond`
	BindStart  Pos
	BindSym    *Symbol
	Body       *Block
	Start, End Pos
}

// ForStmt: `for v in lo..hi { }` (Hi != nil) or `for v in array { }`.
type ForStmt struct {
	Var        string
	VarStart   Pos
	IdxVar     string // `for i, x in xs`: the index variable
	IdxStart   Pos
	IdxSym     *Symbol
	Lo, Hi     Expr
	Iter       Expr // array form
	Body       *Block
	Sym        *Symbol
	Start, End Pos
}

func (s *ForStmt) pos() (Pos, Pos) { return s.Start, s.End }

type BranchStmt struct { // break / continue
	Break      bool
	Start, End Pos
}

func (s *Block) pos() (Pos, Pos)      { return s.Start, s.End }
func (s *LetStmt) pos() (Pos, Pos)    { return s.Start, s.End }
func (s *AssignStmt) pos() (Pos, Pos) { return s.Start, s.End }
func (s *ExprStmt) pos() (Pos, Pos)   { return s.Start, s.End }
func (s *ReturnStmt) pos() (Pos, Pos) { return s.Start, s.End }
func (s *DeferStmt) pos() (Pos, Pos)  { return s.Start, s.End }
func (s *IfStmt) pos() (Pos, Pos)     { return s.Start, s.End }
func (s *WhileStmt) pos() (Pos, Pos)  { return s.Start, s.End }
func (s *BranchStmt) pos() (Pos, Pos) { return s.Start, s.End }

// ---- expressions ----

type Expr interface {
	span() (Pos, Pos)
	ty() Type
	setTy(Type)
	wrapped() bool
	setWrap()
	boxed() bool
	setDyn(*Variant)
	dynVariant() *Variant
	resultWrapped() bool
	setBox()
	isChecked() bool
	markChecked()
}

type exprBase struct {
	Start, End Pos
	T          Type
	Wrap       bool     // checker: wrap this T value into a T! success result
	Dyn        *Variant // checker: wrap this concrete value in the `dyn Trait` enum variant
	Box        bool     // checker: box this Int/Float/Bool value into an optional T? (before any Wrap)
	checked    bool     // checker has already annotated this node (checking is idempotent)
}

func (e *exprBase) isChecked() bool { return e.checked }
func (e *exprBase) markChecked()    { e.checked = true }

func (e *exprBase) wrapped() bool        { return e.Wrap || e.Box || e.Dyn != nil }
func (e *exprBase) setDyn(v *Variant)    { e.Dyn = v }
func (e *exprBase) dynVariant() *Variant { return e.Dyn }
func (e *exprBase) setWrap()             { e.Wrap = true }
func (e *exprBase) boxed() bool          { return e.Box }
func (e *exprBase) resultWrapped() bool  { return e.Wrap }
func (e *exprBase) setBox()              { e.Box = true }

func (e *exprBase) span() (Pos, Pos) { return e.Start, e.End }
func (e *exprBase) ty() Type         { return e.T }
func (e *exprBase) setTy(t Type)     { e.T = t }

type IntLit struct {
	exprBase
	Val int64
}
type BoolLit struct {
	exprBase
	Val bool
}
type FloatLit struct {
	exprBase
	Val float64
}
type StringLit struct {
	exprBase
	Val string
}
type NoneLit struct{ exprBase }
type Ident struct {
	exprBase
	Name    string
	Sym     *Symbol
	Variant *Variant // nullary enum variant used as a value
	Const   *ConstDecl
	FuncRef *FuncDecl // a named function used as a value
}
type Unary struct {
	exprBase
	Op TokKind
	X  Expr
}
type Binary struct {
	exprBase
	Op   TokKind
	L, R Expr
}
type Call struct {
	exprBase
	Name      string
	NameStart Pos
	NameEnd   Pos
	Args      []Expr
	Fn        *FuncDecl // nil for builtins
	Variant   *Variant  // enum constructor call
	CalleeSym *Symbol   // indirect call through a function-typed variable
	Builtin   string
	Lowered   Expr  // `format(...)`: the checker replaces the call by this string expression
	Want      *Type // the type the context expects (a `let` annotation, a parameter...); lets generics infer from the result
}

// TryExpr is `x?`: unwrap a T! or return its error from the enclosing function.
type TryExpr struct {
	exprBase
	X   Expr
	Loc string // "fn (file:line)" appended to the error trace on propagation
}

// InterpExpr is "a ${x} b": parts are string literals or expressions of type
// Int, Bool or String, concatenated.
type InterpExpr struct {
	exprBase
	Parts []Expr
}

// CallValue is a call whose callee is an arbitrary expression of function type: `op.run(10)`.
type CallValue struct {
	exprBase
	Fn   Expr
	Args []Expr
	UFCS *Call // `x.f(a)` rewritten by the checker to `f(x, a)` when `f` is a function, not a field
}
type IndexExpr struct {
	exprBase
	X, Index Expr
}
type MapLit struct {
	exprBase
	Keys, Vals []Expr
	Want       *Type // checker: the map type the context expects, so `{"k": none}` can be a {String: Int?}
}
type ArrayLit struct {
	exprBase
	Elems []Expr
	Want  *Type // checker: the array type the context expects, so `[a, b]` can be an [dyn T] or [Int?]
}
type FieldInit struct {
	Name       string
	Value      Expr
	Start, End Pos
}
type StructLit struct {
	exprBase
	Name   string
	Fields []*FieldInit
	Base   Expr  // `P { ..base, x: 1 }`: fields not listed are copied from base (nil when absent)
	Want   *Type // the type the context expects; lets `Set { m: {} }` infer its type arguments
	Decl   *StructDecl
}
type FieldExpr struct {
	exprBase
	X         Expr
	Name      string
	NameStart Pos
	Field     *Field
}

// IfExpr is an `if` / `if let` chain used as a value (every `if` has an `else`); each branch block's
// last expression is its value.
type IfExpr struct {
	exprBase
	S    *IfStmt
	Want *Type // result type demanded by the context, if any
}

// MatchExpr is a `match` used as a value; the arm blocks' last expressions are the values.
type MatchExpr struct {
	exprBase
	M    *MatchStmt
	Want *Type
}

// Symbol is a resolved local variable or parameter.
// Lambda is an anonymous function value: `fn(x: Int) -> Int { ... }` or `fn(x) = expr`.
// Captured immutable locals are copied into a heap closure object when the lambda is evaluated.
type Lambda struct {
	exprBase
	Params   []*Param // Type.Name == "" and !Type.IsFn: type to be inferred from context
	Ret      *TypeRef
	Body     *Block
	ExprBody bool
	Decl     *FuncDecl // synthesized function; Params[0] is the hidden closure pointer
	Caps     []lamCap
	done     bool // checkLambda has run
}

// lamCap pairs a captured variable of the enclosing function with the lambda's own copy.
type lamCap struct{ Outer, Inner *Symbol }

// Symbol is a resolved local variable or parameter.
type Symbol struct {
	Name    string
	Ty      Type
	Mutable bool
	Boxed   bool    // a `var` captured by a closure lives in a heap cell shared with the closure
	Slot    int     // assigned by codegen
	Used    bool    // read (or assigned) at least once; drives the unused-variable warning
	LetKw   *[2]Pos // the `let` keyword of the declaring statement (for the let -> var fix)
}

// sizedInts are the fixed-width integer types. They share TInt's representation (a sign-extended 64-bit
// register) and are distinguished by Type.Name; every operation that can leave the range is checked.
var sizedInts = map[string]struct{ lo, hi int64 }{
	"U8": {0, 255}, "U16": {0, 65535}, "U32": {0, 4294967295},
	"I8": {-128, 127}, "I16": {-32768, 32767}, "I32": {-2147483648, 2147483647},
}

// isSized reports whether t is one of the fixed-width integer types.
func isSized(t Type) bool {
	if t.Kind != TInt || t.Name == "" {
		return false
	}
	_, ok := sizedInts[t.Name]
	return ok
}
