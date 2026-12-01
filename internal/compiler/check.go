package compiler

import (
	"fmt"
	"path/filepath"
	"sort"
	"strings"
)

// MaxParams is the register-passed argument count: functions may have more parameters (the rest go on the stack),
// but a function VALUE (closure) takes at most MaxParams-1 arguments because the closure object occupies the first register.
const MaxParams = 6

// MaxFields is the v0.1 limit on struct fields (pointer bitmap is 64 bits).
const MaxFields = 64

type builtin struct {
	name   string
	params []Type // TErr entry means "Int, Bool or String"
	ret    Type
	rt     string // runtime symbol
}

var tyError = Type{Kind: TError}
var tyFloat = Type{Kind: TFloat}
var tyUnitRes = Type{Kind: TResult, Name: "Unit"}

func init() { resElems["Unit"] = tyUnit }

var tyFail = Type{Kind: TFail}

// arrayOf returns the canonical array type with the given element type.
func arrayOf(et Type) Type {
	t := Type{Kind: TArray, Name: et.String()}
	arrElems[t.Name] = et
	return t
}

// resultOf returns the canonical `T!` type.
func resultOf(t Type) Type {
	r := Type{Kind: TResult, Name: t.String()}
	resElems[r.Name] = t
	return r
}

var tyOptString = Type{Kind: TString, Opt: true}

var builtins = map[string]*builtin{
	"chr":               {"chr", []Type{tyInt}, tyString, "sable_chr"},
	"args":              {"args", nil, arrayOf(tyString), "sable_args"},
	"exit":              {"exit", []Type{tyInt}, tyUnit, "sable_exit"},
	"read_line":         {"read_line", nil, tyOptString, "sable_read_line"},
	"read_stdin":        {"read_stdin", nil, tyString, "sable_read_stdin"},
	"file_exists":       {"file_exists", []Type{tyString}, tyBool, "sable_file_exists"},
	"append_file":       {"append_file", []Type{tyString, tyString}, tyUnitRes, "sable_append_file"},
	"remove_file":       {"remove_file", []Type{tyString}, tyUnitRes, "sable_remove_file"},
	"list_dir":          {"list_dir", []Type{tyString}, resultOf(arrayOf(tyString)), "sable_list_dir"},
	"random_int":        {"random_int", []Type{tyInt}, tyInt, "sable_random_int"},
	"random_hex":        {"random_hex", []Type{tyInt}, tyString, "sable_random_hex"},
	"consttime_eq":      {"consttime_eq", []Type{tyString, tyString}, tyBool, "sable_consttime_eq"},
	"string_from_bytes": {"string_from_bytes", []Type{arrayOf(tyInt)}, tyString, "sable_string_from_bytes"},
	"index_from":        {"index_from", []Type{tyString, tyString, tyInt}, tyInt, "sable_index_from"},
	"to_upper":          {"to_upper", []Type{tyString}, tyString, "sable_to_upper"},
	"join_strings":      {"join_strings", []Type{arrayOf(tyString), tyString}, tyString, "sable_join_array"},
	"repeat_string":     {"repeat_string", []Type{tyString, tyInt}, tyString, "sable_repeat_string"},
	"to_lower":          {"to_lower", []Type{tyString}, tyString, "sable_to_lower"},
	"html_escape":       {"html_escape", []Type{tyString}, tyString, "sable_html_escape"},
	"bool_str":          {"bool_str", []Type{tyBool}, tyString, "sable_str_from_bool"},
	"write_file":        {"write_file", []Type{tyString, tyString}, tyUnitRes, "sable_write_file"},
	"mkdir_p":           {"mkdir_p", []Type{tyString}, tyUnitRes, "sable_mkdir_p"},
	"fork_workers":      {"fork_workers", []Type{tyInt}, tyInt, "sable_fork_workers"},
	"cpu_count":         {"cpu_count", nil, tyInt, "sable_cpu_count"},
	"tcp_timeout":       {"tcp_timeout", []Type{tyInt, tyInt}, tyUnit, "sable_tcp_timeout"},
	"fail":              {"fail", []Type{tyString}, tyFail, "sable_fail"},
	"fail_code":         {"fail_code", []Type{tyInt, tyString}, tyFail, "sable_fail_code"},
	"fail_err":          {"fail_err", []Type{tyError}, tyFail, "sable_fail_err"},
	"err_wrap":          {"err_wrap", []Type{tyError, tyString}, tyError, "sable_err_wrap"},
	"err_msg":           {"err_msg", []Type{tyError}, tyString, "sable_err_msg"},
	"err_trace":         {"err_trace", []Type{tyError}, tyString, "sable_err_trace_of"},
	"err_code":          {"err_code", []Type{tyError}, tyInt, "sable_err_code"},
	"print":             {"print", []Type{tyErr}, tyUnit, ""},
	"println":           {"println", []Type{tyErr}, tyUnit, ""},
	"str":               {"str", []Type{tyInt}, tyString, "sable_str_from_int"},
	"len":               {"len", []Type{tyString}, tyInt, "sable_str_len"},
	"gc":                {"gc", nil, tyUnit, "sable_gc_collect"},
	"heap_objects":      {"heap_objects", nil, tyInt, "sable_heap_objects"},
	"heap_bytes":        {"heap_bytes", nil, tyInt, "sable_heap_bytes"},
	"gc_cycles":         {"gc_cycles", nil, tyInt, "sable_gc_cycles"},
	"float":             {"float", []Type{tyInt}, tyFloat, ""},
	"int":               {"int", []Type{tyFloat}, tyInt, "sable_float_to_int"},
	"sqrt":              {"sqrt", []Type{tyFloat}, tyFloat, ""},
	"exp":               {"exp", []Type{tyFloat}, tyFloat, "sable_exp"},
	"ln":                {"ln", []Type{tyFloat}, tyFloat, "sable_ln"},
	"fabs":              {"fabs", []Type{tyFloat}, tyFloat, "sable_fabs"},
	"floor":             {"floor", []Type{tyFloat}, tyFloat, "sable_floor"},
	"ceil":              {"ceil", []Type{tyFloat}, tyFloat, "sable_ceil"},
	"panic":             {"panic", []Type{tyString}, tyUnit, "sable_panic"},
	"assert":            {"assert", []Type{tyBool}, tyUnit, "sable_assert"},
	"push":              {"push", []Type{tyErr, tyErr}, tyUnit, "sable_arr_push"},
	"has":               {"has", []Type{tyErr, tyErr}, tyBool, ""},
	"remove":            {"remove", []Type{tyErr, tyErr}, tyUnit, ""},
	"keys":              {"keys", []Type{tyErr}, tyErr, ""},
	"get_or":            {"get_or", []Type{tyErr, tyErr, tyErr}, tyErr, ""},
	"substr":            {"substr", []Type{tyString, tyInt, tyInt}, tyString, "sable_substr"},
	"index_of":          {"index_of", []Type{tyString, tyString}, tyInt, "sable_index_of"},
	"starts_with":       {"starts_with", []Type{tyString, tyString}, tyBool, "sable_starts_with"},
	"char_at":           {"char_at", []Type{tyString, tyInt}, tyInt, "sable_char_at"},
	"is_int":            {"is_int", []Type{tyString}, tyBool, "sable_is_int"},
	"parse_int":         {"parse_int", []Type{tyString}, tyInt, "sable_parse_int"},
	"read_file":         {"read_file", []Type{tyString}, tyString, "sable_read_file"},
	"env":               {"env", []Type{tyString}, tyString, "sable_env"},
	"ev_new":            {"ev_new", nil, tyInt, "sable_ev_new"},
	"ev_add":            {"ev_add", []Type{tyInt, tyInt, tyInt}, tyUnit, "sable_ev_add"},
	"ev_mod":            {"ev_mod", []Type{tyInt, tyInt, tyInt}, tyUnit, "sable_ev_mod"},
	"ev_del":            {"ev_del", []Type{tyInt, tyInt}, tyUnit, "sable_ev_del"},
	"ev_wait":           {"ev_wait", []Type{tyInt, tyInt}, tyInt, "sable_ev_wait"},
	"tcp_listen_nb":     {"tcp_listen_nb", []Type{tyInt}, tyInt, "sable_tcp_listen_nb"},
	"tcp_accept_nb":     {"tcp_accept_nb", []Type{tyInt}, tyInt, "sable_tcp_accept_nb"},
	"tcp_recv":          {"tcp_recv", []Type{tyInt}, tyString, "sable_tcp_recv"},
	"tcp_status":        {"tcp_status", nil, tyInt, "sable_tcp_status"},
	"tcp_write_nb":      {"tcp_write_nb", []Type{tyInt, tyString, tyInt}, tyInt, "sable_tcp_write_nb"},
	"tcp_connect_ip":    {"tcp_connect_ip", []Type{tyInt, tyInt, tyInt}, tyInt, "sable_tcp_connect_ip"},
	"udp_exchange":      {"udp_exchange", []Type{tyInt, tyInt, tyString, tyInt}, tyString, "sable_udp_exchange"},
	"eprintln":          {"eprintln", []Type{tyString}, tyUnit, "sable_eprintln"},
	"unix_time":         {"unix_time", nil, tyInt, "sable_unix_time"},
	"now_ms":            {"now_ms", nil, tyInt, "sable_now_ms"},
	"catch_shutdown":    {"catch_shutdown", nil, tyUnit, "sable_catch_shutdown"},
	"shutting_down":     {"shutting_down", nil, tyBool, "sable_shutting_down"},
	"sleep_ms":          {"sleep_ms", []Type{tyInt}, tyUnit, "sable_sleep_ms"},
	"tcp_listen":        {"tcp_listen", []Type{tyInt}, tyInt, "sable_tcp_listen"},
	"tcp_accept":        {"tcp_accept", []Type{tyInt}, tyInt, "sable_tcp_accept"},
	"tcp_read":          {"tcp_read", []Type{tyInt}, tyString, "sable_tcp_read"},
	"tcp_write":         {"tcp_write", []Type{tyInt, tyString}, tyUnit, "sable_tcp_write"},
	"tcp_close":         {"tcp_close", []Type{tyInt}, tyUnit, "sable_tcp_close"},
}

// intrinsics are unsafe, runtime-only operations (raw memory, syscalls). They are
// usable only in files under rt/ (E0290) and compile to a few instructions.
var intrinsics = map[string]*builtin{
	"peek":       {"peek", []Type{tyInt}, tyInt, ""},
	"poke":       {"poke", []Type{tyInt, tyInt}, tyUnit, ""},
	"wmul":       {"wmul", []Type{tyInt, tyInt}, tyInt, ""},  // wrapping multiply (hashing)
	"unsafe_cvt": {"unsafe_cvt", []Type{tyFloat}, tyInt, ""}, // truncating float->int, no range check
	"fbits":      {"fbits", []Type{tyFloat}, tyInt, ""},      // raw IEEE-754 bits of a Float
	"peek8":      {"peek8", []Type{tyInt}, tyInt, ""},
	"poke8":      {"poke8", []Type{tyInt, tyInt}, tyUnit, ""},
	"sys":        {"sys", []Type{tyInt, tyInt, tyInt, tyInt, tyInt, tyInt}, tyInt, ""},
	"mmap_anon":  {"mmap_anon", []Type{tyInt}, tyInt, ""},
	"state_addr": {"state_addr", nil, tyInt, ""},
	"call_main":  {"call_main", nil, tyInt, ""},
	"str_addr":   {"str_addr", []Type{tyString}, tyInt, ""},
	"to_str":     {"to_str", []Type{tyInt}, tyString, ""},
}

// letInfo remembers where a `let`/`var` binding was declared.
type letInfo struct {
	sym        *Symbol
	file       string
	start, end Pos
}

// warnUnused reports bindings that are never read. Names starting with `_` and code in the embedded
// standard library or runtime are exempt; generic instances share one source position, so they are reported once.
func (c *Checker) warnUnused() {
	seen := map[string]bool{}
	for _, l := range c.lets {
		n := l.sym.Name
		if l.sym.Used || strings.HasPrefix(n, "_") || strings.HasPrefix(l.file, "std/") || strings.HasPrefix(l.file, "rt/") {
			continue
		}
		key := fmt.Sprintf("%s:%d", l.file, l.start.Off)
		if seen[key] {
			continue
		}
		seen[key] = true
		keep := c.ds.File
		c.ds.File = l.file
		d := c.ds.warn("W0001", "name", l.start, l.end, fmt.Sprintf("unused variable `%s`", n))
		d.Help = fmt.Sprintf("remove it, or rename it `_%s` to silence this warning", n)
		d.Fixes = []Fix{{Title: fmt.Sprintf("rename to `_%s`", n), Edits: []Edit{{Start: l.start, End: l.end, Text: "_" + n}}}}
		c.ds.File = keep
	}
}

type Checker struct {
	traits       map[string]*TraitDecl
	impls        map[string]map[string]bool // type name -> traits it implements
	lets         []letInfo                  // every `let`/`var` binding, for the unused-variable warning
	file         *File
	genFuncs     map[string]*FuncDecl
	genStructs   map[string]*StructDecl
	genEnums     map[string]*EnumDecl
	genVariants  map[string]*genVariant
	funcInst     map[string]*FuncDecl
	pending      []*FuncDecl
	instLimitHit bool
	instCount    int
	ds           *Diagnostics
	structs      map[string]*StructDecl
	enums        map[string]*EnumDecl
	consts       map[string]*ConstDecl
	variants     map[string]*Variant
	funcs        map[string]*FuncDecl
	scopes       []map[string]*Symbol
	cur          *FuncDecl
	tail         Stmt
	loops        int
	lams         []*lamCtx // enclosing lambdas, outermost first
	nlam         int
	instAt       [2]Pos // span of the generic type use being instantiated (for bound errors)
	lookPos      [2]Pos // span of the name being looked up (for capture diagnostics)
}

// lamCtx tracks the variable captures of a lambda being checked.
type lamCtx struct {
	base int // index in c.scopes of the lambda's own outermost scope
	caps []lamCap
	seen map[*Symbol]*Symbol
}

// Check resolves names and types in f, annotating the AST in place.
func Check(f *File, ds *Diagnostics) {
	mainFile := ds.File
	defer func() { ds.File = mainFile }()
	c := &Checker{ds: ds, structs: map[string]*StructDecl{}, enums: map[string]*EnumDecl{}, consts: map[string]*ConstDecl{}, variants: map[string]*Variant{}, funcs: map[string]*FuncDecl{}}
	c.file = f
	c.genFuncs, c.genStructs, c.genEnums = map[string]*FuncDecl{}, map[string]*StructDecl{}, map[string]*EnumDecl{}
	c.genVariants, c.funcInst = map[string]*genVariant{}, map[string]*FuncDecl{}
	c.lowerImpls(f)
	c.lowerDyn(f)
	c.extractGenerics(f)
	for _, s := range f.Structs {
		ds.File = s.File
		if prev, dup := c.structs[s.Name]; dup {
			d := ds.add("E0201", "name", s.NameStart, s.NameEnd, fmt.Sprintf("struct `%s` is already defined", s.Name))
			d.Help = fmt.Sprintf("first defined at line %d", prev.NameStart.Line)
			continue
		}
		c.structs[s.Name] = s
	}
	for _, k := range f.Consts {
		ds.File = k.File
		if _, dup := c.consts[k.Name]; dup {
			ds.add("E0201", "name", k.NameStart, k.NameEnd, fmt.Sprintf("constant `%s` is already defined", k.Name))
			continue
		}
		c.consts[k.Name] = k
	}
	for _, k := range f.Consts {
		ds.File = k.File
		if c.consts[k.Name] == k {
			c.evalConst(k)
		}
	}
	for _, e := range f.Enums {
		ds.File = e.File
		if _, dup := c.structs[e.Name]; dup || c.enums[e.Name] != nil {
			ds.add("E0201", "name", e.NameStart, e.NameEnd, fmt.Sprintf("type `%s` is already defined", e.Name))
			continue
		}
		c.enums[e.Name] = e
	}
	for _, e := range f.Enums {
		ds.File = e.File
		if c.enums[e.Name] != e {
			continue
		}
		if len(e.Variants) == 0 {
			ds.add("E0264", "resolution", e.NameStart, e.NameEnd, fmt.Sprintf("enum `%s` has no variants", e.Name))
		}
		for _, v := range e.Variants {
			if _, isS := c.structs[v.Name]; isS || c.variants[v.Name] != nil || c.enums[v.Name] != nil {
				d := ds.add("E0260", "name", v.Start, v.End, fmt.Sprintf("variant name `%s` is already used by another type or variant", v.Name))
				d.Help = "variant names are global in v0.1; make them unique, e.g. `Circle` -> `ShapeCircle`"
				continue
			}
			c.variants[v.Name] = v
			if len(v.Fields)+1 > MaxFields {
				ds.add("E0204", "resolution", v.Start, v.End, fmt.Sprintf("variant `%s` has too many fields", v.Name))
			}
		}
	}
	for _, e := range f.Enums {
		ds.File = e.File
		if c.enums[e.Name] != e {
			continue
		}
		for _, v := range e.Variants {
			v.Tys = nil
			for _, tr := range v.Fields {
				v.Tys = append(v.Tys, c.resolveType(tr))
			}
		}
	}
	for _, s := range f.Structs {
		ds.File = s.File
		if c.structs[s.Name] != s {
			continue
		}
		if len(s.Fields) > MaxFields {
			ds.add("E0204", "resolution", s.NameStart, s.NameEnd, fmt.Sprintf("struct `%s` has %d fields; v0.1 supports at most %d", s.Name, len(s.Fields), MaxFields))
		}
		seen := map[string]bool{}
		for _, fl := range s.Fields {
			if seen[fl.Name] {
				ds.add("E0208", "name", fl.Start, fl.End, fmt.Sprintf("duplicate field `%s` in struct `%s`", fl.Name, s.Name))
			}
			seen[fl.Name] = true
			fl.Ty = c.resolveType(fl.Type)
		}
	}
	for _, fn := range f.Funcs {
		ds.File = fn.File
		if _, isB := builtins[fn.Name]; isB {
			ds.add("E0205", "name", fn.NameStart, fn.NameEnd, fmt.Sprintf("`%s` is a built-in function and cannot be redefined", fn.Name))
			continue
		}
		if prev, dup := c.funcs[fn.Name]; dup {
			d := ds.add("E0205", "name", fn.NameStart, fn.NameEnd, fmt.Sprintf("function `%s` is already defined", fn.Name))
			d.Help = fmt.Sprintf("first defined at line %d", prev.NameStart.Line)
			continue
		}
		c.funcs[fn.Name] = fn
		for _, p := range fn.Params {
			p.Ty = c.resolveType(p.Type)
		}
		fn.RetTy = tyUnit
		if fn.Ret != nil {
			fn.RetTy = c.resolveType(*fn.Ret)
		}
	}
	ds.File = mainFile
	if m, ok := c.funcs["main"]; !ok {
		ds.add("E0206", "resolution", Pos{0, 1, 1}, Pos{0, 1, 1}, "program has no `fn main()` entry point")
	} else if len(m.Params) != 0 || (m.RetTy.Kind != TUnit && !isUnitResult(m.RetTy)) {
		ds.add("E0206", "resolution", m.NameStart, m.NameEnd, "`main` must take no parameters and return nothing or `Unit!`")
	}
	for _, fn := range f.Funcs {
		ds.File = fn.File
		if c.funcs[fn.Name] == fn {
			c.checkFunc(fn)
		}
	}
	for len(c.pending) > 0 { // generic instances (may enqueue more instances)
		fn := c.pending[0]
		c.pending = c.pending[1:]
		ds.File = fn.File
		before := len(ds.List)
		c.checkFunc(fn)
		for i := before; i < len(ds.List); i++ { // say which instantiation caused the error
			note := "while compiling the generic instance `" + fn.Name + "`"
			if ds.List[i].Help != "" {
				ds.List[i].Help += "; " + note
			} else {
				ds.List[i].Help = note
			}
		}
	}
	if !ds.HasErrors() {
		c.warnUnused()
	}
}

func (c *Checker) resolveType(tr TypeRef) Type {
	var t Type
	if tr.Bang {
		inner := tr
		inner.Bang = false
		var it Type
		if inner.Name == "Unit" && inner.Elem == nil {
			it = tyUnit
		} else {
			it = c.resolveType(inner)
		}
		if it.Kind == TErr {
			return tyErr
		}
		if it.Kind == TFail || it.Kind == TNone || it.Kind == TEmptyArr {
			return tyErr
		}
		if it.Kind == TResult {
			c.ds.add("E0284", "type", tr.Start, tr.End, "nested results (T!!) are not supported")
			return tyErr
		}
		t = Type{Kind: TResult, Name: it.String()}
		resElems[t.Name] = it
		return t
	}
	if tr.IsFn { // fn(A, B) -> R
		var ps []Type
		var names []string
		for _, p := range tr.FnParams {
			pt := c.resolveType(p)
			if pt.Kind == TErr {
				return tyErr
			}
			ps = append(ps, pt)
			names = append(names, pt.String())
		}
		ret := tyUnit
		if tr.FnRet != nil {
			if ret = c.resolveType(*tr.FnRet); ret.Kind == TErr {
				return tyErr
			}
		}
		if len(ps) > MaxParams-1 {
			c.ds.add("E0313", "type", tr.Start, tr.End, fmt.Sprintf("a function value takes at most %d arguments, found %d", MaxParams-1, len(ps)))
			return tyErr
		}
		t = Type{Kind: TFunc, Name: "fn(" + strings.Join(names, ",") + ")->" + ret.String()}
		funcSigs[t.Name] = struct {
			params []Type
			ret    Type
		}{ps, ret}
		if tr.Opt {
			c.ds.add("E0203", "type", tr.Start, tr.End, "function types cannot be optional")
			return tyErr
		}
		return t
	}
	if tr.Key != nil { // {K: V}
		kt, vt := c.resolveType(*tr.Key), c.resolveType(*tr.Elem)
		if kt.Kind == TErr || vt.Kind == TErr {
			return tyErr
		}
		if !c.hashableKey(kt) {
			d := c.ds.add("E0295", "type", tr.Key.Start, tr.Key.End, fmt.Sprintf("map keys must be Int, Bool, String, or a struct, enum or array of those, found %s", kt))
			d.Help = "Float, function, map and optional keys are not supported"
			return tyErr
		}
		t = Type{Kind: TMap, Name: kt.String() + "|" + vt.String()}
		mapElems[t.Name] = [2]Type{kt, vt}
		t.Opt = tr.Opt
		return t
	}
	if tr.Elem != nil {
		et := c.resolveType(*tr.Elem)
		if et.Kind == TErr {
			return tyErr
		}
		t = Type{Kind: TArray, Name: et.String()}
		arrElems[t.Name] = et
		t.Opt = tr.Opt
		return t
	}
	if tr.Fixed != nil {
		t = *tr.Fixed
		if tr.Opt {
			t.Opt = true
		}
		return t
	}
	if len(tr.Args) > 0 || c.genStructs[tr.Name] != nil || c.genEnums[tr.Name] != nil {
		if len(tr.Args) == 0 {
			d := c.ds.add("E0301", "type", tr.Start, tr.End, fmt.Sprintf("generic type `%s` needs type arguments", tr.Name))
			d.Help = "e.g. `" + tr.Name + "<Int>`"
			return tyErr
		}
		t = c.resolveGenericRef(tr)
		if t.Kind != TErr && tr.Opt {
			t.Opt = true
		}
		return t
	}
	switch tr.Name {
	case "Int":
		t = tyInt
	case "Bool":
		t = tyBool
	case "String":
		t = tyString
	case "Float":
		t = tyFloat
	case "U8", "U16", "U32", "I8", "I16", "I32":
		t = Type{Kind: TInt, Name: tr.Name}
	case "Error":
		t = tyError
	default:
		if _, ok := c.structs[tr.Name]; ok {
			t = Type{Kind: TStruct, Name: tr.Name}
		} else if _, ok := c.enums[tr.Name]; ok {
			t = Type{Kind: TEnum, Name: tr.Name}
		} else if strings.HasPrefix(tr.Name, "dyn__") {
			return tyErr // lowerDyn already said why this `dyn Trait` has no enum
		} else {
			d := c.ds.add("E0202", "name", tr.Start, tr.End, fmt.Sprintf("unknown type `%s`", tr.Name))
			d.Help = "types are Int, Float, Bool, String, or a declared struct/enum"
			return tyErr
		}
	}
	if tr.Opt {
		t.Opt = true
	}
	return t
}

func (c *Checker) push() { c.scopes = append(c.scopes, map[string]*Symbol{}) }
func (c *Checker) pop()  { c.scopes = c.scopes[:len(c.scopes)-1] }
func (c *Checker) lookup(n string) *Symbol {
	for i := len(c.scopes) - 1; i >= 0; i-- {
		if s, ok := c.scopes[i][n]; ok {
			s.Used = true
			for _, l := range c.lams { // thread the variable through every lambda boundary it crosses
				if i < l.base {
					s = c.capture(l, s)
				}
			}
			return s
		}
	}
	return nil
}

// capture returns the lambda's own copy of an outer variable (captured by value).
func (c *Checker) capture(l *lamCtx, outer *Symbol) *Symbol {
	if in, ok := l.seen[outer]; ok {
		return in
	}
	if outer.Mutable {
		outer.Boxed = true // captured by reference: the variable moves into a heap cell shared with the closure
	}
	in := &Symbol{Name: outer.Name, Ty: outer.Ty, Mutable: outer.Mutable, Boxed: outer.Mutable}
	l.seen[outer] = in
	l.caps = append(l.caps, lamCap{outer, in})
	return in
}

// checkLambda checks a lambda expression. want is the function type expected by the context (zero if none);
// it supplies the types of parameters that are written without one.
func (c *Checker) checkLambda(x *Lambda, wp []Type, wr *Type) {
	x.T, x.done = tyErr, true
	haveWant := wp != nil && len(wp) == len(x.Params)
	decl := &FuncDecl{Name: fmt.Sprintf("lambda_%d", c.nlam), Sym: fmt.Sprintf("lambda_%d", c.nlam), File: c.cur.File, Start: x.Start, End: x.End,
		NameStart: x.Start, NameEnd: x.Start, IsLambda: true}
	c.nlam++
	if len(x.Params) > MaxParams-1 {
		c.ds.add("E0313", "type", x.Start, x.End, fmt.Sprintf("a function value takes at most %d arguments, found %d", MaxParams-1, len(x.Params)))
		return
	}
	env := &Param{Name: "$env", Ty: tyInt}
	decl.Params = append(decl.Params, env)
	var ptys []Type
	for i, p := range x.Params {
		switch {
		case p.Type.Name != "" || p.Type.IsFn || p.Type.Elem != nil || p.Type.Key != nil || p.Type.Fixed != nil:
			p.Ty = c.resolveType(p.Type)
		case haveWant:
			p.Ty = wp[i]
		default:
			c.ds.add("E0314", "type", p.Start, p.End, fmt.Sprintf("cannot infer the type of parameter `%s`", p.Name))
			d := c.ds.List[len(c.ds.List)-1]
			d.Help = "write the type: `fn(" + p.Name + ": Int) = ...`"
			return
		}
		if p.Ty.Kind == TErr {
			return
		}
		ptys = append(ptys, p.Ty)
		decl.Params = append(decl.Params, p)
	}
	decl.RetTy = tyUnit
	retKnown := false
	if x.Ret != nil {
		decl.RetTy, retKnown = c.resolveType(*x.Ret), true
	} else if wr != nil && x.ExprBody {
		decl.RetTy, retKnown = *wr, true
	}
	if decl.RetTy.Kind == TErr {
		return
	}
	// check the body in a nested function context that still sees the enclosing scopes
	savedCur, savedTail, savedLoops := c.cur, c.tail, c.loops
	c.cur, c.tail, c.loops = decl, nil, 0
	c.push()
	ctx := &lamCtx{base: len(c.scopes) - 1, seen: map[*Symbol]*Symbol{}}
	c.lams = append(c.lams, ctx)
	for _, p := range x.Params {
		p.Sym = c.declare(p.Name, p.Ty, false, p.Start, p.End)
	}
	if x.ExprBody {
		e := x.Body.Stmts[0].(*ExprStmt).X
		c.checkExpr(e)
		if !retKnown {
			decl.RetTy = e.ty()
			switch decl.RetTy.Kind {
			case TNone, TEmptyArr, TEmptyMap, TFail:
				c.ds.add("E0314", "type", x.Start, x.End, "cannot infer the result type of this function value")
				c.ds.List[len(c.ds.List)-1].Help = "write it: `fn(x: Int) -> Int? = ...`"
				decl.RetTy = tyErr
			}
		}
		if decl.RetTy.Kind != TUnit && decl.RetTy.Kind != TErr && e.ty().Kind != TErr {
			c.expectAssignable(e, decl.RetTy, "in the function value's result")
			x.Body.Stmts[0] = &ReturnStmt{Value: e, Start: x.Body.Start, End: x.Body.End}
		}
	} else {
		if decl.RetTy.Kind != TUnit && decl.RetTy.Kind != TErr && !isUnitResult(decl.RetTy) {
			c.tailConvert(x.Body)
		}
		if n := len(x.Body.Stmts); n > 0 && decl.RetTy.Kind != TUnit {
			c.tail = x.Body.Stmts[n-1]
		}
		c.checkBlockNoScope(x.Body)
		if n := len(x.Body.Stmts); n > 0 && decl.RetTy.Kind != TUnit && decl.RetTy.Kind != TErr {
			if es, ok := x.Body.Stmts[n-1].(*ExprStmt); ok && es.X.ty().Kind != TUnit && es.X.ty().Kind != TErr {
				c.expectAssignable(es.X, decl.RetTy, "in return value")
				x.Body.Stmts[n-1] = &ReturnStmt{Value: es.X, Start: es.Start, End: es.End}
			}
		}
		if decl.RetTy.Kind != TUnit && decl.RetTy.Kind != TErr && !isUnitResult(decl.RetTy) && !blockReturns(x.Body) {
			d := c.ds.add("E0230", "type", x.Body.End, x.Body.End, fmt.Sprintf("function value may reach its end without returning a value of type %s", decl.RetTy))
			d.Expected, d.Actual = decl.RetTy.String(), "no value on some path"
		}
	}
	c.lams = c.lams[:len(c.lams)-1]
	c.pop()
	c.cur, c.tail, c.loops = savedCur, savedTail, savedLoops
	decl.Body = x.Body
	decl.Caps = ctx.caps
	x.Decl, x.Caps = decl, ctx.caps
	decl.Params[0].Sym = &Symbol{Name: "$env", Ty: tyInt}
	c.file.Funcs = append(c.file.Funcs, decl)
	x.T = sigType(ptys, decl.RetTy)
}

// lamWantOf returns the parameter and result types of a function type, as context for a lambda.
func lamWantOf(t Type) ([]Type, *Type) {
	if t.Kind != TFunc {
		return nil, nil
	}
	sig := funcSigs[t.Name]
	ps := append([]Type{}, sig.params...)
	r := sig.ret
	return ps, &r
}

func isOpenLambda(e Expr) (*Lambda, bool) {
	lam, ok := e.(*Lambda)
	if !ok || lam.done {
		return nil, false
	}
	for _, p := range lam.Params {
		if p.Type.Name == "" && !p.Type.IsFn && p.Type.Elem == nil && p.Type.Key == nil && p.Type.Fixed == nil {
			return lam, true
		}
	}
	return nil, false
}

// preLambda checks lambdas nested in e that need their parameter types from the context type want
// (a function type, or an array / struct literal containing such lambdas).
func (c *Checker) preLambda(e Expr, want Type) {
	switch x := e.(type) {
	case *IfExpr:
		if want.Kind != TErr && x.Want == nil {
			w := want
			x.Want = &w
		}
	case *MatchExpr:
		if want.Kind != TErr && x.Want == nil {
			w := want
			x.Want = &w
		}
	case *Call:
		if want.Kind != TErr && x.Want == nil {
			w := want
			x.Want = &w
		}
	case *Lambda:
		if lam, open := isOpenLambda(x); open {
			wp, wr := lamWantOf(want)
			c.checkLambda(lam, wp, wr)
		}
	case *TryExpr: // `let x: T = f()?`: f() is expected to give a T!
		if want.Kind != TErr && want.Kind != TResult && want.Kind != TFail && want.Kind != TNone {
			c.preLambda(x.X, resultOf(want))
		}
	case *MapLit:
		if want.Kind == TMap && !want.Opt {
			if x.Want == nil {
				w := want
				x.Want = &w
			}
			_, vt := want.kv()
			for _, v := range x.Vals {
				c.preLambda(v, vt)
			}
		}
	case *ArrayLit:
		if want.Kind == TArray && !want.Opt {
			if x.Want == nil {
				w := want
				x.Want = &w
			}
			for _, el := range x.Elems {
				c.preLambda(el, want.elem())
			}
		}
	case *StructLit:
		if want.Kind != TErr && x.Want == nil {
			w := want
			x.Want = &w
		}
		if sd, ok := c.structs[x.Name]; ok {
			for _, f := range x.Fields {
				if fl := sd.field(f.Name); fl != nil {
					c.preLambda(f.Value, fl.Ty)
				}
			}
		}
	}
}

// checkOpenLambdas checks the lambda arguments whose parameter types come from the callee's parameter types.
func (c *Checker) checkOpenLambdas(args []Expr, want func(i int) Type) {
	for i, a := range args {
		if lam, ok := isOpenLambda(a); ok {
			wp, wr := lamWantOf(want(i))
			c.checkLambda(lam, wp, wr)
		}
	}
}

// freeRef reports whether tr still mentions an unbound type parameter.
func freeRef(tr TypeRef, params map[string]bool) bool {
	if tr.Fixed != nil {
		return false
	}
	if tr.Elem != nil && freeRef(*tr.Elem, params) || tr.Key != nil && freeRef(*tr.Key, params) {
		return true
	}
	for _, a := range tr.Args {
		if freeRef(a, params) {
			return true
		}
	}
	for _, a := range tr.FnParams {
		if freeRef(a, params) {
			return true
		}
	}
	if tr.FnRet != nil && freeRef(*tr.FnRet, params) {
		return true
	}
	return tr.Elem == nil && tr.Key == nil && len(tr.Args) == 0 && !tr.IsFn && params[tr.Name]
}

// lamWantGeneric derives lambda context from a generic parameter type `fn(A, B) -> R` and the bindings so far.
func (c *Checker) lamWantGeneric(tr TypeRef, params map[string]bool, bind map[string]Type) ([]Type, *Type) {
	if !tr.IsFn {
		return nil, nil
	}
	ps := []Type{}
	for _, p := range tr.FnParams {
		r := substRef(p, bind)
		if freeRef(r, params) {
			return nil, nil
		}
		t := c.resolveType(r)
		if t.Kind == TErr {
			return nil, nil
		}
		ps = append(ps, t)
	}
	var wr *Type
	if tr.FnRet != nil {
		if r := substRef(*tr.FnRet, bind); !freeRef(r, params) {
			t := c.resolveType(r)
			if t.Kind != TErr {
				wr = &t
			}
		}
	}
	return ps, wr
}

func sigType(ps []Type, ret Type) Type {
	names := make([]string, len(ps))
	for i, p := range ps {
		names[i] = p.String()
	}
	t := Type{Kind: TFunc, Name: "fn(" + strings.Join(names, ",") + ")->" + ret.String()}
	funcSigs[t.Name] = struct {
		params []Type
		ret    Type
	}{ps, ret}
	return t
}

func (c *Checker) declare(name string, ty Type, mut bool, s, e Pos) *Symbol {
	top := c.scopes[len(c.scopes)-1]
	if _, dup := top[name]; dup {
		c.ds.add("E0215", "name", s, e, fmt.Sprintf("`%s` is already declared in this scope", name))
	}
	sym := &Symbol{Name: name, Ty: ty, Mutable: mut}
	top[name] = sym
	return sym
}

func (c *Checker) checkFunc(fn *FuncDecl) {
	c.cur = fn
	c.tail = nil
	if fn.RetTy.Kind != TUnit && fn.RetTy.Kind != TErr && !isUnitResult(fn.RetTy) {
		c.tailConvert(fn.Body)
	}
	if n := len(fn.Body.Stmts); n > 0 && fn.RetTy.Kind != TUnit {
		c.tail = fn.Body.Stmts[n-1]
	}
	c.scopes = nil
	c.push()
	for _, p := range fn.Params {
		p.Sym = c.declare(p.Name, p.Ty, false, p.Start, p.End)
	}
	c.checkBlockNoScope(fn.Body)
	c.pop()
	// Tail expression: the last expression statement of a value-returning
	// function is its return value.
	if n := len(fn.Body.Stmts); n > 0 && fn.RetTy.Kind != TUnit && fn.RetTy.Kind != TErr {
		if es, ok := fn.Body.Stmts[n-1].(*ExprStmt); ok && es.X.ty().Kind != TUnit && es.X.ty().Kind != TErr {
			c.expectAssignable(es.X, fn.RetTy, "in return value")
			fn.Body.Stmts[n-1] = &ReturnStmt{Value: es.X, Start: es.Start, End: es.End}
		}
	}
	if fn.RetTy.Kind != TUnit && fn.RetTy.Kind != TErr && !isUnitResult(fn.RetTy) && !blockReturns(fn.Body) {
		d := c.ds.add("E0230", "type", fn.Body.End, fn.Body.End, fmt.Sprintf("function `%s` may reach its end without returning a value of type %s", fn.Name, fn.RetTy))
		d.Expected = fn.RetTy.String()
		d.Actual = "no value on some path"
	}
}

// blockReturns reports whether every path through b ends in return.
func blockReturns(b *Block) bool {
	for _, s := range b.Stmts {
		switch s := s.(type) {
		case *ReturnStmt:
			return true
		case *ExprStmt:
			if call, ok := s.X.(*Call); ok && (call.Builtin == "panic" || call.Builtin == "exit") {
				return true // never returns
			}
		case *Block:
			if blockReturns(s) {
				return true
			}
		case *IfStmt:
			if s.Else != nil && blockReturns(s.Then) && stmtReturns(s.Else) {
				return true
			}
		case *MatchStmt:
			if stmtReturns(s) {
				return true
			}
		}
	}
	return false
}

func stmtReturns(s Stmt) bool {
	switch s := s.(type) {
	case *Block:
		return blockReturns(s)
	case *IfStmt:
		return s.Else != nil && blockReturns(s.Then) && stmtReturns(s.Else)
	case *MatchStmt:
		for _, a := range s.Arms {
			if !blockReturns(a.Body) {
				return false
			}
		}
		return len(s.Arms) > 0 // exhaustiveness is enforced by the checker
	}
	return false
}

func (c *Checker) checkBlock(b *Block) {
	c.push()
	c.checkBlockNoScope(b)
	c.pop()
}

func (c *Checker) checkBlockNoScope(b *Block) {
	for _, s := range b.Stmts {
		c.checkStmt(s)
	}
}

// isScalar reports whether t is stored unboxed in a register (Int, Float, Bool).
func isScalar(t Type) bool { return t.Kind == TInt || t.Kind == TFloat || t.Kind == TBool }

func assignable(to, from Type) bool {
	if to.Kind == TEnum && !from.Opt && from.Kind != TErr {
		if m := dynImpl[to.Name]; m != nil && from.Name != to.Name {
			if _, ok := m[typeKey(from)]; ok {
				return true // a concrete value converts to `dyn Trait`
			}
		}
	}
	if to.Kind == TErr || from.Kind == TErr {
		return true
	}
	if from.Kind == TNone {
		if to.Kind == TResult {
			return to.inner().Opt // `return none` from a `T?!` function
		}
		return to.Opt
	}
	if from.Kind == TEmptyArr {
		return to.Kind == TArray
	}
	if from.Kind == TEmptyMap {
		return to.Kind == TMap
	}
	if from.Kind == TFail {
		return to.Kind == TResult
	}
	if from.Kind == TEnum && to.Kind == TEnum {
		if fi, ok := instInfos[from.Name]; ok && fi.hole {
			if ti, ok := instInfos[to.Name]; ok && ti.base == fi.base {
				return to.Opt || !from.Opt // a bare `None` fits any instance of its enum
			}
		}
	}
	if to.Kind == TResult && from.Kind != TResult {
		return assignable(to.inner(), from) // implicit success wrap
	}
	if to.Kind != from.Kind || to.Name != from.Name {
		return false
	}
	return to.Opt || !from.Opt
}

func (c *Checker) mismatch(e Expr, want Type, ctx string) {
	if e.ty().Kind == TErr || want.Kind == TErr {
		return
	}
	s, en := e.span()
	d := c.ds.add("E0210", "type", s, en, fmt.Sprintf("type mismatch %s: expected %s, found %s", ctx, want, e.ty()))
	d.Expected, d.Actual = want.String(), e.ty().String()
	if (want.Kind == TFloat && e.ty().Kind == TInt) || (want.Kind == TInt && e.ty().Kind == TFloat) {
		d.Help = "there are no implicit Int/Float conversions; use float(x) or int(x)"
	}
	if e.ty().Opt && !want.Opt && e.ty().nonOpt() == want {
		d.Help = "the value may be `none`; unwrap it with `if let v = ... { }` first"
	} else if e.ty().Kind == TNone {
		d.Help = "`none` is only valid where the type is optional (T?)"
	}
}

func (c *Checker) checkStmt(st Stmt) {
	switch s := st.(type) {
	case *Block:
		c.checkBlock(s)
	case *LetStmt:
		var annTy Type
		if s.TypeAnn != nil {
			annTy = c.resolveType(*s.TypeAnn)
			c.preLambda(s.Init, annTy)
		}
		c.checkExpr(s.Init)
		ty := s.Init.ty()
		if s.TypeAnn != nil {
			want := annTy
			c.expectAssignable(s.Init, want, "in variable initialiser")
			ty = want
		} else if ty.Kind == TEmptyArr {
			d := c.ds.add("E0221", "type", s.NameStart, s.End, "cannot infer the element type of an empty array literal")
			d.Help = "add a type annotation, e.g. `let xs: [Int] = []`"
			ty = tyErr
		} else if ty.Kind == TEnum && instInfos[ty.Name].hole {
			d := c.ds.add("E0221", "type", s.NameStart, s.End, "cannot infer the type arguments of this value")
			d.Help = "add a type annotation, e.g. `let x: Option<Int> = None`"
			ty = tyErr
		} else if ty.Kind == TEmptyMap {
			d := c.ds.add("E0221", "type", s.NameStart, s.End, "cannot infer the type of an empty map literal")
			d.Help = "add a type annotation, e.g. `let m: {String: Int} = {}`"
			ty = tyErr
		} else if ty.Kind == TNone {
			d := c.ds.add("E0221", "type", s.NameStart, s.End, "cannot infer the type of a variable initialised with `none`")
			d.Help = fmt.Sprintf("add a type annotation, e.g. `%s %s: Node? = none`", map[bool]string{true: "var", false: "let"}[s.Mutable], s.Name)
			ty = tyErr
		} else if ty.Kind == TUnit {
			s0, e0 := s.Init.span()
			c.ds.add("E0222", "type", s0, e0, "cannot bind a value of type Unit to a variable")
			ty = tyErr
		}
		s.Sym = c.declare(s.Name, ty, s.Mutable, s.NameStart, s.End)
		if !s.Mutable {
			kw := [2]Pos{s.Start, {Off: s.Start.Off + 3, Line: s.Start.Line, Col: s.Start.Col + 3}}
			s.Sym.LetKw = &kw
		}
		c.file.Lets = append(c.file.Lets, LetRec{s.Sym, c.ds.File, s.NameStart, Pos{s.NameStart.Off + len(s.Name), s.NameStart.Line, s.NameStart.Col + len(s.Name)}})
		c.lets = append(c.lets, letInfo{s.Sym, c.ds.File, s.NameStart, Pos{s.NameStart.Off + len(s.Name), s.NameStart.Line, s.NameStart.Col + len(s.Name)}})
	case *AssignStmt:
		c.checkExpr(s.Target)
		c.preLambda(s.Value, s.Target.ty())
		c.checkExpr(s.Value)
		switch t := s.Target.(type) {
		case *Ident:
			if t.Sym != nil && !t.Sym.Mutable {
				d := c.ds.add("E0220", "mutability", t.Start, t.End, fmt.Sprintf("cannot assign to `%s`: it was declared with `let`", t.Name))
				d.Help = "declare it with `var` to allow reassignment"
				if t.Sym.LetKw != nil {
					d.Fixes = []Fix{{Title: fmt.Sprintf("declare `%s` with `var`", t.Name), Edits: []Edit{{Start: t.Sym.LetKw[0], End: t.Sym.LetKw[1], Text: "var"}}}}
				}
			}
		case *IndexExpr:
			// array elements are mutable
		case *FieldExpr:
			if t.Field != nil && !t.Field.Mutable {
				d := c.ds.add("E0220", "mutability", t.Start, t.End, fmt.Sprintf("cannot assign to field `%s`: it was not declared `var`", t.Name))
				d.Help = "declare the field as `var " + t.Name + ": ...` in the struct"
			}
		default:
			c.ds.add("E0223", "syntax", s.Start, s.End, "left side of `=` must be a variable or a field")
			return
		}
		c.expectAssignable(s.Value, s.Target.ty(), "in assignment")
	case *ExprStmt:
		if Stmt(s) == c.tail {
			c.preLambda(s.X, c.cur.RetTy)
		}
		c.checkExpr(s.X)
		if k := s.X.ty().Kind; (k == TResult || k == TFail) && Stmt(s) != c.tail {
			d := c.ds.add("E0282", "type", s.Start, s.End, "unused error result: the value of type "+s.X.ty().String()+" must be handled")
			d.Help = "use `?` to propagate, `if let v = ... { } else e { }` to handle, or return it"
		}
	case *ReturnStmt:
		want := c.cur.RetTy
		if s.Value == nil {
			if want.Kind != TUnit && want.Kind != TErr && !isUnitResult(want) {
				d := c.ds.add("E0211", "type", s.Start, s.End, fmt.Sprintf("`return` without a value in a function returning %s", want))
				d.Expected, d.Actual = want.String(), "Unit"
			}
			return
		}
		c.preLambda(s.Value, want)
		c.checkExpr(s.Value)
		if want.Kind == TUnit || (isUnitResult(want) && s.Value.ty().Kind == TUnit) {
			a, b := s.Value.span()
			c.ds.add("E0211", "type", a, b, "this function returns nothing; remove the value or add `-> Type`")
			return
		}
		c.expectAssignable(s.Value, want, "in return value")
	case *DeferStmt:
		c.checkExpr(s.Call)
		a, b := s.Call.span()
		if _, ok := s.Call.(*Call); !ok {
			d := c.ds.add("E0318", "syntax", a, b, "`defer` needs a function call")
			d.Help = "write `defer close_it(x)`; to run several steps, wrap them in a function and defer that"
		} else if k := s.Call.ty().Kind; k != TUnit && k != TErr {
			d := c.ds.add("E0318", "type", a, b, "a deferred call must return nothing, but this returns "+s.Call.ty().String())
			d.Help = "a deferred call cannot propagate or ignore a value: wrap it in a function that handles the result"
		}
	case *IfStmt:
		c.checkIf(s, nil, nil)
	case *WhileStmt:
		c.checkExpr(s.Cond)
		c.loops++
		if s.BindName != "" {
			ct := s.Cond.ty()
			c.push()
			if ct.Kind != TErr && !ct.Opt {
				a, b := s.Cond.span()
				d := c.ds.add("E0212", "type", a, b, fmt.Sprintf("`while let` needs an optional value, found %s", ct))
				d.Expected, d.Actual = "T?", ct.String()
				c.declare(s.BindName, tyErr, false, s.BindStart, s.BindStart)
			} else {
				s.BindSym = c.declare(s.BindName, ct.nonOpt(), false, s.BindStart, s.BindStart)
			}
			c.checkBlock(s.Body)
			c.pop()
		} else {
			c.expectType(s.Cond, tyBool, "in `while` condition")
			c.checkBlock(s.Body)
		}
		c.loops--
	case *ForStmt:
		c.push()
		elem := tyErr
		if s.Hi != nil {
			c.checkExpr(s.Lo)
			c.checkExpr(s.Hi)
			c.expectType(s.Lo, tyInt, "in range start")
			c.expectType(s.Hi, tyInt, "in range end")
			elem = tyInt
		} else {
			c.checkExpr(s.Iter)
			it := s.Iter.ty()
			if it.Kind == TArray && !it.Opt {
				elem = it.elem()
			} else if it.Kind != TErr {
				a, b := s.Iter.span()
				d := c.ds.add("E0271", "type", a, b, fmt.Sprintf("cannot iterate over %s", it))
				d.Help = "use an array `[T]` or a range `lo..hi`"
			}
		}
		if s.IdxVar != "" {
			if s.Hi != nil {
				c.ds.add("E0316", "syntax", s.IdxStart, s.VarStart, "an index variable needs an array: `for i, x in xs`")
			}
			s.IdxSym = c.declare(s.IdxVar, tyInt, false, s.IdxStart, s.IdxStart)
		}
		s.Sym = c.declare(s.Var, elem, false, s.VarStart, s.VarStart)
		c.loops++
		c.checkBlock(s.Body)
		c.loops--
		c.pop()
	case *MatchStmt:
		c.checkMatch(s)
	case *BranchStmt:
		if c.loops == 0 {
			kw := map[bool]string{true: "break", false: "continue"}[s.Break]
			c.ds.add("E0250", "syntax", s.Start, s.End, "`"+kw+"` outside of a loop")
		}
	}
}

func (c *Checker) expectType(e Expr, want Type, ctx string) {
	if e.ty().Kind != TErr && e.ty() != want {
		c.mismatch(e, want, ctx)
	}
}

// retypeLit gives an Int literal (or a negated one) the sized integer type the context wants, checking that the
// value fits: `let b: U8 = 200` is fine, `let b: U8 = 300` is E0327.
func (c *Checker) retypeLit(e Expr, want Type) {
	if want.Kind == TResult && want.inner().Kind != TErr {
		want = want.inner()
	}
	if !isSized(want) || e.ty() != tyInt {
		return
	}
	var val int64
	switch x := e.(type) {
	case *IntLit:
		val = x.Val
	case *Unary:
		lit, ok := x.X.(*IntLit)
		if !ok || x.Op != MINUS {
			return
		}
		val = -lit.Val
	default:
		return
	}
	want.Opt = false
	r := sizedInts[want.Name]
	a, b := e.span()
	if val < r.lo || val > r.hi {
		d := c.ds.add("E0327", "type", a, b, fmt.Sprintf("the literal %d does not fit in %s (%d to %d)", val, want.Name, r.lo, r.hi))
		d.Help = "use a smaller value, or a wider type"
		e.setTy(tyErr)
		return
	}
	e.setTy(want)
	if u, ok := e.(*Unary); ok {
		u.X.setTy(want)
	}
}

func (c *Checker) expectAssignable(e Expr, want Type, ctx string) {
	c.retypeLit(e, want.nonOpt())
	if !assignable(want, e.ty()) {
		c.mismatch(e, want, ctx)
		return
	}
	if want.Kind == TResult && e.ty().Kind != TResult && e.ty().Kind != TFail && e.ty().Kind != TErr {
		e.setWrap()
	}
	target := want
	if want.Kind == TResult && e.ty().Kind != TResult {
		target = want.inner()
	}
	if m := dynImpl[target.Name]; m != nil && target.Kind == TEnum && e.ty().Name != target.Name {
		if vn, ok := m[typeKey(e.ty())]; ok {
			e.setDyn(c.variants[vn]) // a concrete value becomes the matching `dyn Trait` variant
		}
	}
	if et := e.ty(); target.Opt && !et.Opt && et.Kind == target.Kind && isScalar(et) {
		e.setBox() // a plain Int/Float/Bool becomes a present Int?/Float?/Bool?
	}
}

func (c *Checker) checkExpr(e Expr) {
	if e.isChecked() {
		return
	}
	e.markChecked()
	switch x := e.(type) {
	case *FloatLit:
		x.T = tyFloat
	case *IntLit:
		x.T = tyInt
	case *BoolLit:
		x.T = tyBool
	case *StringLit:
		x.T = tyString
	case *NoneLit:
		x.T = tyNone
	case *Ident:
		c.lookPos = [2]Pos{x.Start, x.End}
		sym := c.lookup(x.Name)
		if sym == nil {
			if k, ok := c.consts[x.Name]; ok {
				c.evalConst(k)
				x.Const, x.T = k, tyInt
				if k.IsStr {
					x.T = tyString
				}
				return
			}
			if gv, ok := c.genVariants[x.Name]; ok {
				v := gv.enum.Variants[gv.tag]
				if len(v.Fields) > 0 {
					d := c.ds.add("E0261", "type", x.Start, x.End, fmt.Sprintf("variant `%s` needs %d argument(s)", v.Name, len(v.Fields)))
					d.Help = fmt.Sprintf("write `%s(...)`", v.Name)
					return
				}
				inst := c.instEnum(gv.enum, c.holeArgs(len(gv.enum.TypeParams)))
				x.Variant, x.T = inst.Variants[gv.tag], Type{Kind: TEnum, Name: inst.Name}
				return
			}
			if v, ok := c.variants[x.Name]; ok {
				x.Variant, x.T = v, Type{Kind: TEnum, Name: v.Enum.Name}
				if len(v.Fields) > 0 {
					d := c.ds.add("E0261", "type", x.Start, x.End, fmt.Sprintf("variant `%s` needs %d argument(s)", v.Name, len(v.Fields)))
					d.Help = fmt.Sprintf("write `%s(...)`", v.Name)
				}
				return
			}
			if fn, ok := c.funcs[x.Name]; ok {
				if len(fn.Params) > MaxParams-1 {
					d := c.ds.add("E0313", "type", x.Start, x.End, fmt.Sprintf("`%s` has %d parameters; a function value takes at most %d arguments", fn.Name, len(fn.Params), MaxParams-1))
					d.Help = "wrap it in a function with fewer parameters"
					x.T = tyErr
					return
				}
				x.FuncRef, x.T = fn, c.funcType(fn)
				return
			}
			if _, ok := c.genFuncs[x.Name]; ok {
				d := c.ds.add("E0310", "type", x.Start, x.End, fmt.Sprintf("generic function `%s` cannot be used as a value", x.Name))
				d.Help = "wrap it in a small non-generic function with concrete types"
				x.T = tyErr
				return
			}
			c.ds.add("E0213", "name", x.Start, x.End, fmt.Sprintf("cannot find `%s` in this scope", x.Name))
			x.T = tyErr
			return
		}
		x.Sym, x.T = sym, sym.Ty
	case *Unary:
		c.checkExpr(x.X)
		if x.Op == MINUS && x.X.ty().Kind == TFloat {
			x.T = tyFloat
		} else if x.Op == MINUS && isSized(x.X.ty()) {
			x.T = x.X.ty()
		} else if x.Op == MINUS {
			x.T = tyInt
			c.expectType(x.X, tyInt, "for unary `-`")
		} else {
			x.T = tyBool
			c.expectType(x.X, tyBool, "for `!`")
		}
	case *Binary:
		c.checkBinary(x)
	case *Call:
		c.checkCall(x)
	case *StructLit:
		c.checkStructLit(x)
	case *InterpExpr:
		x.T = tyString
		for _, p := range x.Parts {
			c.checkExpr(p)
			pt := p.ty()
			if pt.Kind != TErr && pt.Kind != TInt && pt.Kind != TFloat && pt.Kind != TBool && !(pt.Kind == TString && !pt.Opt) {
				a, b := p.span()
				d := c.ds.add("E0285", "type", a, b, fmt.Sprintf("cannot interpolate a value of type %s", pt))
				d.Expected, d.Actual = "Int | Bool | String", pt.String()
			}
		}
	case *TryExpr:
		c.checkExpr(x.X)
		x.T = tyErr
		xt := x.X.ty()
		if xt.Kind == TErr {
			return
		}
		if xt.Kind != TResult {
			a, b := x.X.span()
			d := c.ds.add("E0280", "type", a, b, fmt.Sprintf("`?` needs a result value (T!), found %s", xt))
			d.Expected, d.Actual = "T!", xt.String()
			return
		}
		if c.cur.RetTy.Kind != TResult {
			d := c.ds.add("E0283", "type", x.Start, x.End, fmt.Sprintf("`?` can only be used in a function returning a result, but `%s` returns %s", c.cur.Name, c.cur.RetTy))
			d.Help = "change the return type to `" + c.cur.RetTy.String() + "!`, or handle the error with `if let v = ... { } else e { }`"
			return
		}
		x.Loc = fmt.Sprintf("%s (%s:%d)", c.cur.Name, filepath.Base(c.ds.File), x.Start.Line)
		x.T = xt.inner()
	case *ArrayLit:
		c.checkArrayLit(x)
	case *IndexExpr:
		c.checkExpr(x.X)
		c.checkExpr(x.Index)
		x.T = tyErr
		xt := x.X.ty()
		if xt.Kind != TMap {
			c.expectType(x.Index, tyInt, "as array index")
		}
		if xt.Kind == TErr {
			return
		}
		if xt.Kind == TMap && !xt.Opt {
			kt, vt := xt.kv()
			x.T = vt
			c.expectAssignable(x.Index, kt, "as map key")
			return
		}
		if xt.Kind != TArray || xt.Opt {
			a, b := x.X.span()
			d := c.ds.add("E0270", "type", a, b, fmt.Sprintf("cannot index into %s", xt))
			d.Help = "only non-optional arrays `[T]` and maps `{K: V}` can be indexed"
			return
		}
		x.T = xt.elem()
	case *Lambda:
		if !x.done {
			c.checkLambda(x, nil, nil)
		}
	case *IfExpr:
		var vals []Expr
		c.checkIf(x.S, &vals, x.Want)
		x.T = c.joinBranches(vals, x.Want, x.Start, x.End)
	case *MatchExpr:
		vals := c.matchCore(x.M, true, x.Want)
		x.T = c.joinBranches(vals, x.Want, x.Start, x.End)
	case *CallValue:
		if fe, ok := x.Fn.(*FieldExpr); ok && c.checkMethodCall(x, fe) {
			return
		}
		c.checkExpr(x.Fn)
		for _, a := range x.Args {
			if _, open := isOpenLambda(a); !open {
				c.checkExpr(a)
			}
		}
		x.T = tyErr
		defer func() {
			for _, a := range x.Args {
				if lam, open := isOpenLambda(a); open {
					c.checkLambda(lam, nil, nil)
				}
			}
		}()
		ft := x.Fn.ty()
		if ft.Kind == TErr {
			return
		}
		if ft.Kind != TFunc {
			a, b := x.Fn.span()
			c.ds.add("E0311", "type", a, b, fmt.Sprintf("cannot call a value of type %s", ft))
			return
		}
		sig := funcSigs[ft.Name]
		x.T = sig.ret
		if len(x.Args) != len(sig.params) {
			d := c.ds.add("E0231", "type", x.Start, x.End, fmt.Sprintf("this function value takes %d argument(s), found %d", len(sig.params), len(x.Args)))
			d.Expected, d.Actual = fmt.Sprint(len(sig.params)), fmt.Sprint(len(x.Args))
			return
		}
		c.checkOpenLambdas(x.Args, func(i int) Type { return sig.params[i] })
		for i, pt := range sig.params {
			c.expectAssignable(x.Args[i], pt, "in call through a function value")
		}
	case *MapLit:
		c.checkMapLit(x)
	case *FieldExpr:
		c.checkExpr(x.X)
		x.T = tyErr
		xt := x.X.ty()
		if xt.Kind == TErr {
			return
		}
		if xt.Kind != TStruct {
			a, b := x.X.span()
			c.ds.add("E0240", "type", a, b, fmt.Sprintf("type %s has no fields", xt))
			return
		}
		if xt.Opt {
			a, b := x.X.span()
			d := c.ds.add("E0241", "type", a, b, fmt.Sprintf("cannot access a field of optional %s; it may be `none`", xt))
			d.Help = "unwrap first: `if let v = ... { v." + x.Name + " }`"
			return
		}
		fl := c.structs[xt.Name].field(x.Name)
		if fl == nil {
			if info, ok := instInfos[xt.Name]; ok && strings.HasPrefix(info.base, "Tuple") {
				d := c.ds.add("E0242", "name", x.NameStart, x.End, fmt.Sprintf("this tuple has %d element(s); there is no element %s", len(info.args), strings.TrimPrefix(x.Name, "_")))
				d.Help = "a tuple pattern must name every element (use `_` to ignore one)"
				return
			}
			d := c.ds.add("E0242", "name", x.NameStart, x.End, fmt.Sprintf("struct `%s` has no field `%s`", xt.Name, x.Name))
			names := ""
			for i, f := range c.structs[xt.Name].Fields {
				if i > 0 {
					names += ", "
				}
				names += f.Name
			}
			d.Help = "available fields: " + names
			return
		}
		x.Field, x.T = fl, fl.Ty
	}
}

func (c *Checker) checkBinary(x *Binary) {
	c.checkExpr(x.L)
	c.checkExpr(x.R)
	lt, rt := x.L.ty(), x.R.ty()
	bad := lt.Kind == TErr || rt.Kind == TErr
	if x.Op == COALESCE {
		c.checkCoalesce(x)
		return
	}
	if (isSized(lt) || isSized(rt)) && !bad {
		c.checkSizedBinary(x)
		return
	}
	if (lt.Kind == TFloat || rt.Kind == TFloat) && !bad {
		switch x.Op {
		case PLUS, MINUS, STAR, SLASH:
			x.T = tyFloat
		case LT, LE, GT, GE, EQ, NE:
			x.T = tyBool
		default:
			a, b := x.span()
			d := c.ds.add("E0296", "type", a, b, "this operator is not defined for Float")
			d.Help = "`%` and bit operators work on Int; convert with int(x) if you really mean it"
			x.T = tyErr
			return
		}
		c.expectType(x.L, tyFloat, "for Float arithmetic")
		c.expectType(x.R, tyFloat, "for Float arithmetic")
		return
	}
	switch x.Op {
	case PLUS:
		if lt.Kind == TString && !lt.Opt {
			x.T = tyString
			c.expectType(x.R, tyString, "for string `+`")
			return
		}
		fallthrough
	case MINUS, STAR, SLASH, PERCENT, AMP, PIPE, CARET, SHL, SHR:
		x.T = tyInt
		c.expectType(x.L, tyInt, "for arithmetic")
		c.expectType(x.R, tyInt, "for arithmetic")
	case LT, LE, GT, GE:
		x.T = tyBool
		if lt.Kind == TString && !lt.Opt {
			c.expectType(x.R, tyString, "for string comparison")
			return
		}
		c.expectType(x.L, tyInt, "for comparison")
		c.expectType(x.R, tyInt, "for comparison")
	case ANDAND, OROR:
		x.T = tyBool
		c.expectType(x.L, tyBool, "for logical operator")
		c.expectType(x.R, tyBool, "for logical operator")
	case EQ, NE:
		x.T = tyBool
		if bad {
			return
		}
		switch {
		case lt.Kind == TNone && rt.Kind == TNone:
			// none == none is allowed and constant-true
		case lt.Kind == TNone && rt.Opt, rt.Kind == TNone && lt.Opt:
		case lt.Kind == TNone || rt.Kind == TNone:
			a, b := x.span()
			d := c.ds.add("E0214", "type", a, b, "comparing a non-optional value with `none` is always false")
			d.Help = "make the type optional (T?) if it can be absent"
		case lt != rt || lt.Opt || rt.Opt:
			a, b := x.span()
			d := c.ds.add("E0214", "type", a, b, fmt.Sprintf("cannot compare %s with %s using `%s`", lt, rt, opText(x.Op)))
			d.Expected, d.Actual = lt.String(), rt.String()
		case lt.Kind == TStruct || lt.Kind == TEnum || lt.Kind == TArray || lt.Kind == TMap || lt.Kind == TResult || lt.Kind == TError:
			a, b := x.span()
			d := c.ds.add("E0214", "type", a, b, "struct and enum values cannot be compared with `==` in v0.1 (identity vs. structural equality is undecided)")
			d.Help = "compare individual fields, or use `match` for enums"
		}
	}
}

// checkCoalesce checks `a ?? b`: a is optional, b is the default; the result is a's type without the `?`
// (or with it, when the default is itself optional).
func (c *Checker) checkCoalesce(x *Binary) {
	lt, rt := x.L.ty(), x.R.ty()
	x.T = tyErr
	if lt.Kind == TErr || rt.Kind == TErr {
		return
	}
	if !lt.Opt {
		a, b := x.L.span()
		d := c.ds.add("E0324", "type", a, b, fmt.Sprintf("`??` needs an optional on the left, found %s", lt))
		d.Help = "the left side must be a `T?`; a plain value is never `none`"
		return
	}
	res := lt.nonOpt()
	if rt.Opt || rt.Kind == TNone {
		res = lt
	}
	x.T = res
	c.expectAssignable(x.R, res, "as the default of `??`")
}

func opText(k TokKind) string {
	switch k {
	case EQ:
		return "=="
	case NE:
		return "!="
	}
	return "?"
}

// checkMethodCall rewrites `x.f(args)` to `f(x, args)` when x has no field `f` but a function `f` exists.
func (c *Checker) checkMethodCall(x *CallValue, fe *FieldExpr) bool {
	if id, ok := fe.X.(*Ident); ok && c.lookup(id.Name) == nil { // `Type.function(args)`: an associated function from an impl
		m := id.Name + "__" + fe.Name
		_, isFn := c.funcs[m]
		_, isGen := c.genFuncs[m]
		if isFn || isGen {
			call := &Call{exprBase: exprBase{Start: fe.Start, End: x.End}, Name: m, NameStart: id.Start,
				NameEnd: Pos{fe.NameStart.Off + len(fe.Name), fe.NameStart.Line, fe.NameStart.Col + len(fe.Name)}, Args: x.Args}
			c.checkCall(call)
			call.markChecked()
			x.UFCS, x.T = call, call.T
			return true
		}
	}
	c.checkExpr(fe.X)
	xt := fe.X.ty()
	if xt.Kind == TErr {
		x.T = tyErr
		return true
	}
	if xt.Kind == TStruct {
		if sd := c.structs[xt.Name]; sd != nil && sd.field(fe.Name) != nil {
			return false
		}
	}
	callName := fe.Name
	if key := typeKey(xt); key != "" { // a method from an `impl` wins over a plain function of the same name
		m := key + "__" + fe.Name
		if _, ok := c.funcs[m]; ok {
			callName = m
		} else if _, ok := c.genFuncs[m]; ok {
			callName = m
		}
	}
	_, isFn := c.funcs[callName]
	_, isGen := c.genFuncs[callName]
	_, isBuiltin := builtins[callName]
	if !isFn && !isGen && !isBuiltin {
		return false
	}
	call := &Call{exprBase: exprBase{Start: fe.Start, End: x.End}, Name: callName, NameStart: fe.NameStart,
		NameEnd: Pos{fe.NameStart.Off + len(fe.Name), fe.NameStart.Line, fe.NameStart.Col + len(fe.Name)}}
	call.Args = append([]Expr{fe.X}, x.Args...)
	c.checkCall(call)
	call.markChecked()
	x.UFCS, x.T = call, call.T
	return true
}

func (c *Checker) checkCall(x *Call) {
	if fn := c.funcs[x.Name]; fn != nil && len(fn.TypeParams) == 0 && len(fn.Params) == len(x.Args) && c.lookup(x.Name) == nil {
		for i, a := range x.Args { // array literals take their element type from the parameter: `f([1, 2])` for `[U8]`
			switch a.(type) {
			case *ArrayLit, *MapLit:
				c.preLambda(a, fn.Params[i].Ty)
			}
		}
	}
	for _, a := range x.Args {
		if _, open := isOpenLambda(a); open {
			continue // checked once the callee's parameter types are known
		}
		c.checkExpr(a)
	}
	c.checkCallInner(x)
	for _, a := range x.Args { // lambdas the callee could not give context to
		if lam, open := isOpenLambda(a); open {
			c.checkLambda(lam, nil, nil)
		}
	}
}

func (c *Checker) checkCallInner(x *Call) {
	x.T = tyErr
	c.lookPos = [2]Pos{x.NameStart, x.NameEnd}
	if x.Name == "__slice" || x.Name == "__slice_from" { // x[lo:hi] / x[lo:]: pick the helper by the operand's type
		suffix := strings.TrimPrefix(x.Name, "__slice")
		switch t := x.Args[0].ty(); {
		case t.Kind == TErr:
			return
		case t.Kind == TString && !t.Opt:
			x.Name = "slice_string" + suffix
		case t.Kind == TArray && !t.Opt:
			x.Name = "slice_array" + suffix
		default:
			a, b := x.Args[0].span()
			d := c.ds.add("E0323", "type", a, b, fmt.Sprintf("only arrays and strings can be sliced, found %s", t))
			d.Expected, d.Actual = "array | String", t.String()
			return
		}
	}
	if x.Name == "format" && c.funcs["format"] == nil && c.lookup("format") == nil {
		c.lowerFormat(x)
		return
	}
	if sym := c.lookup(x.Name); sym != nil && sym.Ty.Kind == TFunc {
		sig := funcSigs[sym.Ty.Name]
		x.CalleeSym, x.T = sym, sig.ret
		if len(x.Args) != len(sig.params) {
			d := c.ds.add("E0231", "type", x.Start, x.End, fmt.Sprintf("`%s` takes %d argument(s), found %d", x.Name, len(sig.params), len(x.Args)))
			d.Expected, d.Actual = fmt.Sprint(len(sig.params)), fmt.Sprint(len(x.Args))
			return
		}
		c.checkOpenLambdas(x.Args, func(i int) Type { return sig.params[i] })
		for i, pt := range sig.params {
			c.expectAssignable(x.Args[i], pt, "in call through `"+x.Name+"`")
		}
		return
	}
	if b, ok := intrinsics[x.Name]; ok {
		if !isRT(c.cur.File) {
			d := c.ds.add("E0290", "resolution", x.Start, x.End, fmt.Sprintf("`%s` is an unsafe runtime intrinsic and cannot be used outside the runtime", x.Name))
			d.Help = "unsafe memory and syscall access is reserved for the Sable runtime (files under rt/)"
			return
		}
		x.Builtin, x.T = b.name, b.ret
		if len(x.Args) != len(b.params) {
			c.ds.add("E0231", "type", x.Start, x.End, fmt.Sprintf("`%s` takes %d argument(s), found %d", x.Name, len(b.params), len(x.Args)))
			return
		}
		for i, p := range b.params {
			c.expectAssignable(x.Args[i], p, "in call to `"+x.Name+"`")
		}
		return
	}
	if v, ok := c.variants[x.Name]; ok {
		x.Variant, x.T = v, Type{Kind: TEnum, Name: v.Enum.Name}
		if len(x.Args) != len(v.Fields) {
			d := c.ds.add("E0231", "type", x.Start, x.End, fmt.Sprintf("variant `%s` takes %d argument(s), found %d", v.Name, len(v.Fields), len(x.Args)))
			d.Expected, d.Actual = fmt.Sprint(len(v.Fields)), fmt.Sprint(len(x.Args))
			return
		}
		for i := range v.Fields {
			c.expectAssignable(x.Args[i], v.Tys[i], fmt.Sprintf("for field %d of `%s`", i+1, v.Name))
		}
		return
	}
	if c.checkSizedConversion(x) {
		return
	}
	if b, ok := builtins[x.Name]; ok {
		x.Builtin = b.name
		x.T = b.ret
		if c.checkArrayBuiltin(x) {
			return
		}
		if len(x.Args) != len(b.params) {
			d := c.ds.add("E0231", "type", x.Start, x.End, fmt.Sprintf("`%s` takes %d argument(s), found %d", x.Name, len(b.params), len(x.Args)))
			d.Expected, d.Actual = fmt.Sprint(len(b.params)), fmt.Sprint(len(x.Args))
			return
		}
		for i, p := range b.params {
			at := x.Args[i].ty()
			if p.Kind == TErr {
				if at.Kind != TErr && (at.Opt || (at.Kind != TInt && at.Kind != TFloat && at.Kind != TBool && at.Kind != TString)) {
					// any other value is printed through debug_string, which the checker generates for its type
					a, e := x.Args[i].span()
					dc := &Call{exprBase: exprBase{Start: a, End: e}, Name: "debug_string", NameStart: a, NameEnd: e, Args: []Expr{x.Args[i]}}
					c.checkExpr(dc)
					if dc.ty().Kind == TString {
						x.Args[i] = dc
					}
				}
				continue
			}
			c.expectAssignable(x.Args[i], p, "in call to `"+x.Name+"`")
		}
		return
	}
	if gv, ok := c.genVariants[x.Name]; ok {
		c.genericVariantCall(x, gv)
		return
	}
	if g, ok := c.genFuncs[x.Name]; ok {
		c.callGeneric(x, g)
		return
	}
	fn, ok := c.funcs[x.Name]
	if !ok {
		if sym := c.lookup(x.Name); sym != nil && sym.Ty.Kind == TErr {
			return // already reported where the variable was declared
		} else if sym != nil { // a variable that is not a function
			c.ds.add("E0311", "type", x.NameStart, x.NameEnd, fmt.Sprintf("cannot call `%s`: it is a value of type %s, not a function", x.Name, sym.Ty))
			return
		}
		d := c.ds.add("E0213", "name", x.NameStart, x.NameEnd, fmt.Sprintf("cannot find function `%s`", x.Name))
		if _, isStruct := c.structs[x.Name]; isStruct {
			d.Help = "to construct a struct use braces: `" + x.Name + " { field: value }`"
		}
		return
	}
	x.Fn, x.T = fn, fn.RetTy
	if len(x.Args) != len(fn.Params) {
		d := c.ds.add("E0231", "type", x.Start, x.End, fmt.Sprintf("`%s` takes %d argument(s), found %d", x.Name, len(fn.Params), len(x.Args)))
		d.Expected, d.Actual = fmt.Sprint(len(fn.Params)), fmt.Sprint(len(x.Args))
		return
	}
	c.checkOpenLambdas(x.Args, func(i int) Type { return fn.Params[i].Ty })
	for i, p := range fn.Params {
		c.expectAssignable(x.Args[i], p.Ty, fmt.Sprintf("for argument `%s` of `%s`", p.Name, x.Name))
	}
}

func (c *Checker) checkStructLit(x *StructLit) {
	x.T = tyErr
	c.preLambda(x, Type{})
	for _, f := range x.Fields {
		c.checkExpr(f.Value)
	}
	if x.Base != nil {
		c.checkExpr(x.Base)
	}
	sd, ok := c.structs[x.Name]
	if x.Base != nil && x.Base.ty().Kind == TStruct && !ok {
		// `Pair { ..p, a: 1 }` on a generic struct: the type comes from the base value
		if bsd := c.structs[x.Base.ty().Name]; bsd != nil && c.genStructs[x.Name] != nil && strings.HasPrefix(bsd.Name, x.Name+"<") {
			sd, ok = bsd, true
		}
	}
	if !ok {
		if g := c.genStructs[x.Name]; g != nil {
			if sd = c.genericStructLit(x, g); sd == nil {
				return
			}
			ok = true
		}
	}
	if !ok {
		c.ds.add("E0202", "name", x.Start, x.End, fmt.Sprintf("unknown struct `%s`", x.Name))
		return
	}
	x.Decl, x.T = sd, Type{Kind: TStruct, Name: sd.Name}
	seen := map[string]bool{}
	for _, f := range x.Fields {
		fl := sd.field(f.Name)
		if fl == nil {
			c.ds.add("E0242", "name", f.Start, f.End, fmt.Sprintf("struct `%s` has no field `%s`", x.Name, f.Name))
			continue
		}
		if seen[f.Name] {
			c.ds.add("E0243", "name", f.Start, f.End, fmt.Sprintf("field `%s` initialised twice", f.Name))
		}
		seen[f.Name] = true
		c.expectAssignable(f.Value, fl.Ty, fmt.Sprintf("for field `%s`", f.Name))
	}
	if x.Base != nil {
		if bt := x.Base.ty(); bt.Kind != TErr && (bt.Kind != TStruct || bt.Name != sd.Name || bt.Opt) {
			a, b := x.Base.span()
			d := c.ds.add("E0210", "type", a, b, fmt.Sprintf("the `..` base of a `%s` initialiser must be a `%s`, found %s", x.Name, sd.Name, bt))
			d.Expected, d.Actual = sd.Name, bt.String()
		}
	}
	for _, fl := range sd.Fields {
		if !seen[fl.Name] && x.Base == nil {
			d := c.ds.add("E0244", "name", x.Start, x.End, fmt.Sprintf("missing field `%s` in initialiser of `%s`", fl.Name, x.Name))
			d.Help = "all fields must be initialised; there are no implicit defaults or nulls"
		}
	}
}

// checkIf checks an if / if-let chain. In value mode (vals != nil) the branch blocks' values are appended to *vals.
func (c *Checker) checkIf(s *IfStmt, vals *[]Expr, want *Type) {
	branch := func(b *Block) {
		if vals != nil {
			*vals = append(*vals, c.checkValueBlock(b, want))
		} else {
			c.checkBlock(b)
		}
	}
	c.checkExpr(s.Cond)
	if s.BindName != "" {
		ct := s.Cond.ty()
		c.push()
		if ct.Kind == TResult {
			s.BindSym = c.declare(s.BindName, ct.inner(), false, s.BindStart, s.BindStart)
		} else if ct.Kind != TErr && !ct.Opt {
			a, b := s.Cond.span()
			d := c.ds.add("E0212", "type", a, b, fmt.Sprintf("`if let` needs an optional or result value, found %s", ct))
			d.Expected, d.Actual = "T? or T!", ct.String()
			c.declare(s.BindName, tyErr, false, s.BindStart, s.BindStart)
		} else {
			s.BindSym = c.declare(s.BindName, ct.nonOpt(), false, s.BindStart, s.BindStart)
		}
		branch(s.Then)
		c.pop()
	} else {
		c.expectType(s.Cond, tyBool, "in `if` condition")
		branch(s.Then)
	}
	if s.Else != nil {
		elseStmt := func() {
			if vals != nil {
				switch e := s.Else.(type) {
				case *Block:
					branch(e)
				case *IfStmt:
					c.checkIf(e, vals, want)
				}
			} else {
				c.checkStmt(s.Else)
			}
		}
		if s.ElseBind != "" {
			c.push()
			if s.Cond.ty().Kind != TResult && s.Cond.ty().Kind != TErr {
				c.ds.add("E0281", "type", s.ElseStart, s.ElseStart, "`else name` binds an Error and needs an `if let` over a `T!` value")
			}
			s.ElseSym = c.declare(s.ElseBind, tyError, false, s.ElseStart, s.ElseStart)
			elseStmt()
			c.pop()
		} else {
			elseStmt()
		}
	}
}

// patEnum returns the enum declaration a pattern over ty destructures, or nil.
func (c *Checker) patEnum(ty Type) *EnumDecl {
	if ty.Kind == TEnum && !ty.Opt {
		return c.enums[ty.Name]
	}
	return nil
}

// checkArgs checks the field patterns of a variant pattern against the variant's field types.
func (c *Checker) checkArgs(args []*Pat, v *Variant, a, b Pos) {
	if len(args) != len(v.Fields) {
		d := c.ds.add("E0268", "type", a, b, fmt.Sprintf("variant `%s` has %d field(s), pattern binds %d", v.Name, len(v.Fields), len(args)))
		d.Expected, d.Actual = fmt.Sprint(len(v.Fields)), fmt.Sprint(len(args))
	}
	for i, p := range args {
		ty := tyErr
		if i < len(v.Tys) {
			ty = v.Tys[i]
		}
		c.checkPat(p, ty)
	}
}

// checkPat checks one nested pattern against the type of the value it matches.
func (c *Checker) checkPat(p *Pat, ty Type) {
	switch {
	case p.Wildcard:
	case p.Lit != nil:
		c.checkExpr(p.Lit)
		if ty.Kind != TErr && (ty.Opt || (ty.Kind != TInt && ty.Kind != TString && ty.Kind != TBool)) {
			c.ds.add("E0269", "type", p.Start, p.End, fmt.Sprintf("a literal pattern cannot match a value of type %s", ty))
		} else {
			c.expectType(p.Lit, ty, "in match pattern")
		}
	default:
		enum := c.patEnum(ty)
		if !p.IsVariant {
			if enum != nil {
				for _, cand := range enum.Variants {
					if cand.Name == p.Name { // `Some(Red)`: a bare variant name
						p.V = cand
						p.IsVariant = true
						c.checkArgs(nil, cand, p.Start, p.End)
						return
					}
				}
			}
			p.Sym = c.declare(p.Name, ty, false, p.Start, p.Start)
			return
		}
		if enum == nil {
			if ty.Kind != TErr {
				c.ds.add("E0269", "type", p.Start, p.End, fmt.Sprintf("the variant pattern `%s` cannot match a value of type %s", p.Name, ty))
			}
			return
		}
		for _, cand := range enum.Variants {
			if cand.Name == p.Name {
				p.V = cand
			}
		}
		if p.V == nil {
			d := c.ds.add("E0267", "name", p.Start, p.Start, fmt.Sprintf("`%s` is not a variant of enum `%s`", p.Name, enum.Name))
			d.Help = "variants: " + variantNames(enum)
			return
		}
		if p.Qual != "" && p.Qual != enum.Name {
			c.ds.add("E0267", "name", p.Start, p.Start, fmt.Sprintf("`%s.%s`: the value matched is of enum `%s`", p.Qual, p.Name, enum.Name))
		}
		c.checkArgs(p.Subs, p.V, p.Start, p.End)
	}
}

// covers reports whether the pattern rows (each a vector of patterns over the
// value types tys) match every possible value: a small version of the usual
// "specialise by constructor" exhaustiveness algorithm.
func (c *Checker) covers(rows [][]*Pat, tys []Type) bool {
	if len(tys) == 0 {
		return len(rows) > 0
	}
	t, rest := tys[0], tys[1:]
	// rows whose first pattern matches anything
	var def [][]*Pat
	for _, r := range rows {
		if r[0].irrefutable() {
			def = append(def, r[1:])
		}
	}
	if enum := c.patEnum(t); enum != nil {
		for _, v := range enum.Variants {
			if !c.coversCtor(rows, rest, v) {
				return false
			}
		}
		return true
	}
	if t.Kind == TBool && !t.Opt {
		for _, want := range []bool{true, false} {
			spec := append([][]*Pat(nil), def...)
			for _, r := range rows {
				if bl, ok := r[0].Lit.(*BoolLit); ok && bl.Val == want {
					spec = append(spec, r[1:])
				}
			}
			if !c.covers(spec, rest) {
				return false
			}
		}
		return true
	}
	return c.covers(def, rest) // Int, String and other types: only a catch-all pattern covers everything
}

// coversCtor reports whether rows cover every value built with variant v (followed by values of types rest).
func (c *Checker) coversCtor(rows [][]*Pat, rest []Type, v *Variant) bool {
	var spec [][]*Pat
	for _, r := range rows {
		switch p := r[0]; {
		case p.irrefutable():
			row := make([]*Pat, 0, len(v.Tys)+len(rest))
			for range v.Tys {
				row = append(row, &Pat{Wildcard: true})
			}
			spec = append(spec, append(row, r[1:]...))
		case p.V == v:
			spec = append(spec, append(append([]*Pat(nil), p.Subs...), r[1:]...))
		}
	}
	return c.covers(spec, append(append([]Type(nil), v.Tys...), rest...))
}

func variantNames(e *EnumDecl) string {
	names := ""
	for i, cand := range e.Variants {
		if i > 0 {
			names += ", "
		}
		names += cand.Name
	}
	return names
}

func (c *Checker) checkMatch(s *MatchStmt) { c.matchCore(s, false, nil) }

// matchCore checks a match. In value mode the arm blocks' last expressions are collected and returned.
func (c *Checker) matchCore(s *MatchStmt, value bool, want *Type) []Expr {
	c.checkExpr(s.X)
	xt := s.X.ty()
	var enum *EnumDecl
	litMode := false
	if xt.Kind != TErr {
		switch {
		case !xt.Opt && (xt.Kind == TInt || xt.Kind == TString || xt.Kind == TBool):
			litMode = true
		case xt.Kind != TEnum || xt.Opt:
			a, b := s.X.span()
			d := c.ds.add("E0262", "type", a, b, fmt.Sprintf("`match` needs an enum, Int, String or Bool value, found %s", xt))
			d.Expected, d.Actual = "enum | Int | String | Bool", xt.String()
			if xt.Opt {
				d.Help = "unwrap the optional first with `if let`"
			}
		default:
			enum = c.enums[xt.Name]
		}
	}
	covered := map[string]bool{}
	seenLit := map[string]bool{}
	wild := false
	var vals []Expr
	for _, a := range s.Arms {
		c.push()
		guarded := a.Guard != nil // a guarded arm may fail, so it never counts toward coverage
		if wild {
			c.ds.add("E0265", "syntax", a.Start, a.Start, "unreachable arm after `_`")
		}
		switch {
		case len(a.Lits) > 0:
			if !litMode && xt.Kind != TErr {
				c.ds.add("E0269", "type", a.Start, a.End, fmt.Sprintf("a literal pattern cannot match a value of type %s", xt))
			}
			for _, l := range a.Lits {
				c.checkExpr(l)
				if litMode {
					c.expectType(l, xt, "in match pattern")
				}
				key := fmt.Sprintf("%T:%v", l, litVal(l))
				if seenLit[key] {
					ls, le := l.span()
					c.ds.add("E0265", "syntax", ls, le, "this pattern is matched twice")
				}
				if !guarded {
					seenLit[key] = true
				}
			}
		case a.Wildcard:
			wild = wild || !guarded
			if len(a.Args) > 0 {
				c.ds.add("E0266", "syntax", a.Start, a.End, "`_` takes no bindings")
			}
		case litMode:
			c.ds.add("E0269", "type", a.Start, a.End, fmt.Sprintf("`%s` is not a literal: matching on %s needs literal patterns or `_`", a.Variant, xt))
		case enum != nil:
			var v *Variant
			for _, cand := range enum.Variants {
				if cand.Name == a.Variant {
					v = cand
				}
			}
			if v == nil {
				d := c.ds.add("E0267", "name", a.Start, a.Start, fmt.Sprintf("`%s` is not a variant of enum `%s`", a.Variant, enum.Name))
				names := ""
				for i, cand := range enum.Variants {
					if i > 0 {
						names += ", "
					}
					names += cand.Name
				}
				d.Help = "variants: " + names
			} else {
				a.V = v
				if a.Qual != "" && a.Qual != enum.Name {
					d := c.ds.add("E0267", "name", a.Start, a.Start, fmt.Sprintf("`%s.%s`: the value matched is of enum `%s`", a.Qual, a.Variant, enum.Name))
					d.Help = "write `" + enum.Name + "." + a.Variant + "` or just `" + a.Variant + "`"
				}
				if covered[v.Name] {
					c.ds.add("E0265", "syntax", a.Start, a.Start, fmt.Sprintf("variant `%s` is matched twice", v.Name))
				}
				full := !guarded
				c.checkArgs(a.Args, v, a.Start, a.End)
				for _, ap := range a.Args { // an arm that can fail on a field does not cover its variant
					if !ap.irrefutable() {
						full = false
					}
				}
				if full {
					covered[v.Name] = true
				}
			}
		}
		if guarded {
			c.checkExpr(a.Guard)
			c.expectType(a.Guard, tyBool, "in match guard")
		}
		if value {
			vals = append(vals, c.checkValueBlock(a.Body, want))
		} else {
			c.checkBlock(a.Body)
		}
		c.pop()
	}
	if enum != nil && !wild {
		var missing []string
		for _, v := range enum.Variants {
			if covered[v.Name] {
				continue
			}
			var rows [][]*Pat // the guard-free arms
			for _, a := range s.Arms {
				if a.V != nil && a.Guard == nil {
					rows = append(rows, []*Pat{{IsVariant: true, V: a.V, Subs: a.Args}})
				}
			}
			if !c.coversCtor(rows, nil, v) {
				missing = append(missing, v.Name)
			}
		}
		if len(missing) > 0 {
			d := c.ds.add("E0263", "type", s.Start, s.End, fmt.Sprintf("non-exhaustive `match`: missing %v", missing))
			d.Help = "add arms for the missing variants or a `_` arm"
		}
	}
	if litMode && !wild {
		boolDone := xt.Kind == TBool && seenLit[fmt.Sprintf("%T:%v", &BoolLit{}, true)] && seenLit[fmt.Sprintf("%T:%v", &BoolLit{}, false)]
		if !boolDone {
			d := c.ds.add("E0263", "type", s.Start, s.End, fmt.Sprintf("non-exhaustive `match` on %s", xt))
			d.Help = "add a `_` arm"
		}
	}
	return vals
}

func litVal(e Expr) any {
	switch l := e.(type) {
	case *IntLit:
		return l.Val
	case *StringLit:
		return l.Val
	case *BoolLit:
		return l.Val
	}
	return nil
}

// ---- if / match as values ----

// stmtEndsValue reports whether some branch of st ends in a value expression (so st can serve as a value).
func stmtEndsValue(st Stmt) bool {
	switch s := st.(type) {
	case *ExprStmt:
		call, isCall := s.X.(*Call)
		return !(isCall && (call.Name == "panic" || call.Name == "exit"))
	case *Block:
		return len(s.Stmts) > 0 && stmtEndsValue(s.Stmts[len(s.Stmts)-1])
	case *IfStmt:
		return s.Else != nil && (stmtEndsValue(s.Then) || stmtEndsValue(s.Else))
	case *MatchStmt:
		for _, a := range s.Arms {
			if stmtEndsValue(a.Body) {
				return true
			}
		}
	}
	return false
}

func toIfExpr(s *IfStmt) *IfExpr {
	for cur := s; cur != nil; {
		if cur.Else == nil {
			return nil
		}
		next, _ := cur.Else.(*IfStmt)
		cur = next
	}
	return &IfExpr{exprBase: exprBase{Start: s.Start, End: s.End}, S: s}
}

// tailConvert turns a trailing `if`/`match` statement whose branches end in expressions into a value expression.
func (c *Checker) tailConvert(b *Block) {
	n := len(b.Stmts)
	if n == 0 || !stmtEndsValue(b.Stmts[n-1]) {
		return
	}
	switch s := b.Stmts[n-1].(type) {
	case *IfStmt:
		if x := toIfExpr(s); x != nil {
			b.Stmts[n-1] = &ExprStmt{X: x, Start: s.Start, End: s.End}
		}
	case *MatchStmt:
		b.Stmts[n-1] = &ExprStmt{X: &MatchExpr{exprBase: exprBase{Start: s.Start, End: s.End}, M: s}, Start: s.Start, End: s.End}
	}
}

// checkValueBlock checks a branch block and returns its value expression (nil if the block never produces one).
func (c *Checker) checkValueBlock(b *Block, want *Type) Expr {
	c.tailConvert(b)
	c.push()
	defer c.pop()
	n := len(b.Stmts)
	for i, st := range b.Stmts {
		if i < n-1 {
			c.checkStmt(st)
			continue
		}
		if es, ok := st.(*ExprStmt); ok {
			if want != nil {
				c.preLambda(es.X, *want)
			}
			c.checkExpr(es.X)
			if call, isCall := es.X.(*Call); isCall && (call.Builtin == "panic" || call.Builtin == "exit") {
				return nil
			}
			return es.X
		}
		c.checkStmt(st)
		if !blockReturns(&Block{Stmts: []Stmt{st}}) {
			c.ds.add("E0315", "type", b.End, b.End, "this branch does not produce a value")
		}
		return nil
	}
	c.ds.add("E0315", "type", b.Start, b.End, "this branch does not produce a value")
	return nil
}

// joinBranches gives all branch values one type (the context's, or the first concrete branch's).
func (c *Checker) joinBranches(vals []Expr, want *Type, s, e Pos) Type {
	var T Type
	any := false
	for _, v := range vals {
		if v != nil {
			any = true
		}
	}
	if !any {
		return tyUnit
	}
	if want != nil {
		T = *want
	} else {
		found := false
		for _, v := range vals {
			if v == nil {
				continue
			}
			k := v.ty()
			if k.Kind == TErr {
				return tyErr
			}
			if k.Kind == TFail || k.Kind == TNone || k.Kind == TEmptyArr || k.Kind == TEmptyMap || k.Kind == TUnit {
				continue
			}
			if k.Kind == TEnum && instInfos[k.Name].hole {
				continue
			}
			T, found = k, true
			break
		}
		if !found {
			d := c.ds.add("E0221", "type", s, e, "cannot infer the type of this value")
			d.Help = "give the branches a concrete type, or annotate the variable receiving it"
			return tyErr
		}
	}
	for _, v := range vals {
		if v != nil {
			c.expectAssignable(v, T, "in a branch (all branches of an if/match value must have the same type)")
		}
	}
	return T
}

// checkArrayBuiltin handles len/push when their first argument is an array.
// It reports true when the call has been fully checked.
func (c *Checker) checkArrayBuiltin(x *Call) bool {
	if c.checkMapBuiltin(x) {
		return true
	}
	isLen, isPush := x.Name == "len", x.Name == "push"
	if !isLen && !isPush {
		return false
	}
	want := 1
	if isPush {
		want = 2
	}
	if len(x.Args) != want {
		d := c.ds.add("E0231", "type", x.Start, x.End, fmt.Sprintf("`%s` takes %d argument(s), found %d", x.Name, want, len(x.Args)))
		d.Expected, d.Actual = fmt.Sprint(want), fmt.Sprint(len(x.Args))
		return true
	}
	at := x.Args[0].ty()
	if at.Kind == TErr {
		return true
	}
	if at.Kind != TArray || at.Opt {
		if isLen && at.Kind == TString && !at.Opt {
			return false // normal String len
		}
		a, b := x.Args[0].span()
		d := c.ds.add("E0210", "type", a, b, fmt.Sprintf("`%s` expects an array%s, found %s", x.Name, map[bool]string{true: " or String", false: ""}[isLen], at))
		d.Actual = at.String()
		return true
	}
	if isLen {
		x.Builtin = "len_arr"
		return true
	}
	c.expectAssignable(x.Args[1], at.elem(), "as array element")
	return true
}

func (c *Checker) checkArrayLit(x *ArrayLit) {
	for _, e := range x.Elems {
		c.checkExpr(e)
	}
	if len(x.Elems) == 0 {
		x.T = Type{Kind: TEmptyArr}
		return
	}
	if x.Want != nil { // the context fixes the element type: `let xs: [dyn Shape] = [a, b]`, `[Int?] = [1, none]`
		et := x.Want.elem()
		ok := et.Kind != TErr
		for _, e := range x.Elems {
			c.retypeLit(e, et)
			if e.ty().Kind != TErr && !assignable(et, e.ty()) {
				ok = false
			}
		}
		if ok {
			for _, e := range x.Elems {
				c.expectAssignable(e, et, "in array literal")
			}
			x.T = *x.Want
			return
		}
	}
	x.T = tyErr
	var first Type // the first element that is not a bare `none`
	found, optional := false, false
	for _, e := range x.Elems {
		t := e.ty()
		if t.Kind == TErr {
			return
		}
		if t.Kind == TNone {
			optional = true
			continue
		}
		if t.Opt {
			optional = true
		}
		if !found {
			first, found = t, true
		}
	}
	if !found || first.Kind == TUnit || first.Kind == TEmptyArr {
		a, b := x.Elems[0].span()
		c.ds.add("E0221", "type", a, b, "cannot infer the element type of this array literal")
		return
	}
	first.Opt = first.Opt || optional // `[1, none, 3]` is an [Int?]
	x.T = Type{Kind: TArray, Name: first.String()}
	arrElems[x.T.Name] = first
	for _, e := range x.Elems {
		c.expectAssignable(e, first, "in array literal")
	}
}

// evalConst folds a constant Int expression (literals, other constants, + - * / % & | ^ << >>).
func (c *Checker) evalConst(k *ConstDecl) {
	if k.state == 2 {
		return
	}
	if k.state == 1 {
		c.ds.add("E0291", "resolution", k.NameStart, k.NameEnd, fmt.Sprintf("constant `%s` depends on itself", k.Name))
		k.state = 2
		return
	}
	if lit, ok := k.X.(*StringLit); ok {
		k.IsStr, k.Str, k.state = true, lit.Val, 2
		return
	}
	k.state = 1
	saved := c.ds.File
	c.ds.File = k.File
	k.Val = c.constValue(k.X)
	c.ds.File = saved
	k.state = 2
}

func (c *Checker) constValue(e Expr) int64 {
	bad := func() int64 {
		a, b := e.span()
		d := c.ds.add("E0292", "type", a, b, "constants must be Int expressions built from literals and other constants")
		d.Help = "allowed: numbers, other consts, unary -, + - * / % & | ^ << >>"
		return 0
	}
	switch x := e.(type) {
	case *IntLit:
		return x.Val
	case *Ident:
		if k, ok := c.consts[x.Name]; ok {
			c.evalConst(k)
			if k.IsStr {
				return bad()
			}
			return k.Val
		}
		return bad()
	case *Unary:
		if x.Op == MINUS {
			return -c.constValue(x.X)
		}
	case *Binary:
		l, r := c.constValue(x.L), c.constValue(x.R)
		switch x.Op {
		case PLUS:
			return l + r
		case MINUS:
			return l - r
		case STAR:
			return l * r
		case SLASH, PERCENT:
			if r == 0 {
				a, b := e.span()
				c.ds.add("E0292", "type", a, b, "division by zero in constant")
				return 0
			}
			if x.Op == SLASH {
				return l / r
			}
			return l % r
		case AMP:
			return l & r
		case PIPE:
			return l | r
		case CARET:
			return l ^ r
		case SHL:
			return l << uint(r&63)
		case SHR:
			return l >> uint(r&63)
		}
	}
	return bad()
}

// checkMapBuiltin types len/has/remove/keys/get_or when their first argument is a map.
func (c *Checker) checkMapBuiltin(x *Call) bool {
	switch x.Name {
	case "len", "has", "remove", "keys", "get_or":
	default:
		return false
	}
	if len(x.Args) == 0 || x.Args[0].ty().Kind != TMap || x.Args[0].ty().Opt {
		if x.Name == "len" || len(x.Args) == 0 {
			return false // arrays/strings: normal path
		}
		if x.Args[0].ty().Kind != TErr {
			a, b := x.Args[0].span()
			d := c.ds.add("E0210", "type", a, b, fmt.Sprintf("`%s` expects a map, found %s", x.Name, x.Args[0].ty()))
			d.Actual = x.Args[0].ty().String()
		}
		return true
	}
	mt := x.Args[0].ty()
	kt, vt := mt.kv()
	want := map[string]int{"len": 1, "has": 2, "remove": 2, "keys": 1, "get_or": 3}[x.Name]
	if len(x.Args) != want {
		d := c.ds.add("E0231", "type", x.Start, x.End, fmt.Sprintf("`%s` takes %d argument(s), found %d", x.Name, want, len(x.Args)))
		d.Expected, d.Actual = fmt.Sprint(want), fmt.Sprint(len(x.Args))
		return true
	}
	switch x.Name {
	case "len":
		x.Builtin, x.T = "map_len", tyInt
	case "has":
		x.Builtin, x.T = "map_has", tyBool
		c.expectAssignable(x.Args[1], kt, "as map key")
	case "remove":
		x.Builtin, x.T = "map_remove", tyUnit
		c.expectAssignable(x.Args[1], kt, "as map key")
	case "keys":
		x.Builtin = "map_keys"
		x.T = Type{Kind: TArray, Name: kt.String()}
		arrElems[x.T.Name] = kt
	case "get_or":
		x.Builtin, x.T = "map_get_or", vt
		c.expectAssignable(x.Args[1], kt, "as map key")
		c.expectAssignable(x.Args[2], vt, "as default value")
	}
	return true
}

func (c *Checker) checkMapLit(x *MapLit) {
	for i := range x.Keys {
		c.checkExpr(x.Keys[i])
		c.checkExpr(x.Vals[i])
	}
	if len(x.Keys) == 0 {
		x.T = Type{Kind: TEmptyMap}
		return
	}
	kt, vt := x.Keys[0].ty(), x.Vals[0].ty()
	x.T = tyErr
	if x.Want != nil { // the context fixes the types: `{"k": none}` for a {String: Int?}
		wk, wv := x.Want.kv()
		okAll := true
		for i := range x.Keys {
			c.retypeLit(x.Keys[i], wk)
			c.retypeLit(x.Vals[i], wv)
			if x.Keys[i].ty().Kind != TErr && !assignable(wk, x.Keys[i].ty()) || x.Vals[i].ty().Kind != TErr && !assignable(wv, x.Vals[i].ty()) {
				okAll = false
			}
		}
		if okAll && c.hashableKey(wk) {
			for i := range x.Keys {
				c.expectAssignable(x.Keys[i], wk, "as map key")
				c.expectAssignable(x.Vals[i], wv, "in map literal")
			}
			x.T = *x.Want
			return
		}
	}
	if kt.Kind == TErr || vt.Kind == TErr {
		return
	}
	if !c.hashableKey(kt) {
		a, b := x.Keys[0].span()
		c.ds.add("E0295", "type", a, b, fmt.Sprintf("map keys must be Int, Bool, String, or a struct, enum or array of those, found %s", kt))
		return
	}
	if vt.Kind == TNone || vt.Kind == TUnit || vt.Kind == TEmptyArr || vt.Kind == TEmptyMap {
		a, b := x.Vals[0].span()
		c.ds.add("E0221", "type", a, b, "cannot infer the value type of this map literal")
		return
	}
	x.T = Type{Kind: TMap, Name: kt.String() + "|" + vt.String()}
	mapElems[x.T.Name] = [2]Type{kt, vt}
	for i := 1; i < len(x.Keys); i++ {
		c.expectAssignable(x.Keys[i], kt, "as map key")
		c.expectAssignable(x.Vals[i], vt, "in map literal")
	}
}

// extractGenerics moves generic declarations out of the file's lists: they are only ever
// compiled through their instances.
func (c *Checker) extractGenerics(f *File) {
	var funcs []*FuncDecl
	for _, fn := range f.Funcs {
		if len(fn.TypeParams) == 0 {
			funcs = append(funcs, fn)
			continue
		}
		c.ds.File = fn.File
		if _, dup := c.genFuncs[fn.Name]; dup {
			c.ds.add("E0205", "name", fn.NameStart, fn.NameEnd, fmt.Sprintf("function `%s` is already defined", fn.Name))
			continue
		}
		c.genFuncs[fn.Name] = fn
	}
	f.Funcs = funcs
	var structs []*StructDecl
	for _, s := range f.Structs {
		if len(s.TypeParams) == 0 {
			structs = append(structs, s)
			continue
		}
		c.ds.File = s.File
		c.genStructs[s.Name] = s
	}
	f.Structs = structs
	var enums []*EnumDecl
	for _, e := range f.Enums {
		if len(e.TypeParams) == 0 {
			enums = append(enums, e)
			continue
		}
		c.ds.File = e.File
		c.genEnums[e.Name] = e
		for _, v := range e.Variants {
			if _, dup := c.genVariants[v.Name]; dup {
				c.ds.add("E0260", "name", v.Start, v.End, fmt.Sprintf("variant name `%s` is already used by another type or variant", v.Name))
				continue
			}
			c.genVariants[v.Name] = &genVariant{enum: e, tag: v.Tag}
		}
	}
	f.Enums = enums
}

func (c *Checker) funcType(fn *FuncDecl) Type {
	var ps []Type
	var names []string
	for _, p := range fn.Params {
		ps = append(ps, p.Ty)
		names = append(names, p.Ty.String())
	}
	t := Type{Kind: TFunc, Name: "fn(" + strings.Join(names, ",") + ")->" + fn.RetTy.String()}
	funcSigs[t.Name] = struct {
		params []Type
		ret    Type
	}{ps, fn.RetTy}
	return t
}

// lowerFormat checks `format("%5d|%s", a, b)` and replaces it with an interpolation of calls to the
// std/fmt helpers: the format string is parsed at compile time, so every mismatch is a compile error.
func (c *Checker) lowerFormat(x *Call) {
	bad := func(msg, help string) {
		d := c.ds.add("E0319", "type", x.Start, x.End, msg)
		d.Help = help
	}
	if c.funcs["fmt_int"] == nil {
		bad("`format` needs `import \"std/fmt\"`", "add `import \"std/fmt\"` at the top of the file")
		return
	}
	if len(x.Args) == 0 {
		bad("`format` takes a format string and its values", "write `format(\"%d items\", n)`")
		return
	}
	lit, ok := x.Args[0].(*StringLit)
	if !ok {
		a, b := x.Args[0].span()
		d := c.ds.add("E0319", "type", a, b, "the first argument of `format` must be a string literal")
		d.Help = "the verbs are checked at compile time; for a computed string use \"${...}\" interpolation or pad_left / pad_right"
		return
	}
	base := exprBase{Start: x.Start, End: x.End}
	call := func(name string, args ...Expr) Expr {
		return &Call{exprBase: base, Name: name, NameStart: x.NameStart, NameEnd: x.NameEnd, Args: args}
	}
	num := func(v int) Expr { return &IntLit{exprBase: base, Val: int64(v)} }
	boolean := func(v bool) Expr { return &BoolLit{exprBase: base, Val: v} }
	var parts []Expr
	text := ""
	flush := func() {
		if text != "" {
			parts = append(parts, &StringLit{exprBase: base, Val: text})
			text = ""
		}
	}
	args := x.Args[1:]
	next := 0
	f := lit.Val
	for i := 0; i < len(f); i++ {
		if f[i] != '%' {
			text += string(f[i])
			continue
		}
		i++
		flags, width, prec := 0, 0, -1
		for ; i < len(f); i++ {
			switch f[i] {
			case '-':
				flags |= 1
				continue
			case '0':
				flags |= 2
				continue
			case '+':
				flags |= 4
				continue
			case ' ':
				flags |= 8
				continue
			}
			break
		}
		for ; i < len(f) && f[i] >= '0' && f[i] <= '9'; i++ {
			width = width*10 + int(f[i]-'0')
			if width > 1<<20 {
				bad("the width in the format string is too large", "")
				return
			}
		}
		if i < len(f) && f[i] == '.' {
			i++
			prec = 0
			for ; i < len(f) && f[i] >= '0' && f[i] <= '9'; i++ {
				prec = prec*10 + int(f[i]-'0')
				if prec > 1<<20 {
					bad("the precision in the format string is too large", "")
					return
				}
			}
		}
		if i >= len(f) {
			bad("the format string ends inside a `%` verb", "write `%%` for a literal percent sign")
			return
		}
		verb := f[i]
		if verb == '%' {
			text += "%"
			continue
		}
		if next >= len(args) {
			bad(fmt.Sprintf("the format string has more verbs than values (`%%%c` has no value)", verb), "pass one value for each `%` verb")
			return
		}
		arg := args[next]
		next++
		if isSized(arg.ty()) { // %d and friends take an Int: widen a sized integer
			a0, b0 := arg.span()
			conv := &Call{exprBase: exprBase{Start: a0, End: b0}, Name: "int", NameStart: a0, NameEnd: b0, Args: []Expr{arg}}
			c.checkExpr(conv)
			arg = conv
		}
		at := arg.ty()
		want := func(kind TyKind, name string) bool {
			if at.Kind == TErr {
				return false
			}
			if at.Kind != kind || at.Opt {
				a, b := arg.span()
				d := c.ds.add("E0319", "type", a, b, fmt.Sprintf("`%%%c` needs %s, found %s", verb, name, at))
				d.Expected, d.Actual = name, at.String()
				if kind == TFloat && at.Kind == TInt {
					d.Help = "convert with float(x)"
				}
				if kind == TInt && at.Kind == TFloat {
					d.Help = "convert with int(x), or use `%f`"
				}
				return false
			}
			return true
		}
		flush()
		switch verb {
		case 'd':
			if !want(TInt, "an Int") {
				return
			}
			parts = append(parts, call("fmt_int", arg, num(width), num(flags)))
		case 'x', 'X':
			if !want(TInt, "an Int") {
				return
			}
			parts = append(parts, call("fmt_hex", arg, boolean(verb == 'X'), num(width), num(flags)))
		case 'b':
			if !want(TInt, "an Int") {
				return
			}
			parts = append(parts, call("fmt_bin", arg, num(width), num(flags)))
		case 'o':
			if !want(TInt, "an Int") {
				return
			}
			parts = append(parts, call("fmt_oct", arg, num(width), num(flags)))
		case 'f':
			if !want(TFloat, "a Float") {
				return
			}
			parts = append(parts, call("fmt_flt", arg, num(prec), num(width), num(flags)))
		case 's', 'v', 'q':
			var str Expr
			switch {
			case at.Kind == TString && !at.Opt:
				str = arg
			case verb == 's' && at.Kind != TErr && !at.Opt && (at.Kind == TInt || at.Kind == TFloat || at.Kind == TBool),
				verb == 'v' && at.Kind != TErr && !at.Opt && (at.Kind == TInt || at.Kind == TFloat || at.Kind == TBool):
				str = &InterpExpr{exprBase: base, Parts: []Expr{arg}}
			case verb == 'q':
				want(TString, "a String")
				return
			case at.Kind == TErr:
				return
			case verb == 'v':
				str = call("debug_string", arg)
			default:
				a, b := arg.span()
				d := c.ds.add("E0319", "type", a, b, fmt.Sprintf("`%%s` needs a String, Int, Float or Bool, found %s", at))
				d.Help = "use `%v` to print any value"
				return
			}
			if verb == 'q' {
				parts = append(parts, call("fmt_quote", str, num(width), num(flags)))
			} else {
				parts = append(parts, call("fmt_str", str, num(prec), num(width), num(flags)))
			}
		default:
			bad(fmt.Sprintf("unknown format verb `%%%c`", verb), "verbs: %d %s %v %f %x %X %b %o %q %%")
			return
		}
	}
	if next < len(args) {
		a, b := args[next].span()
		d := c.ds.add("E0319", "type", a, b, "this value has no verb in the format string")
		d.Help = "add a `%` verb for it or remove it"
		return
	}
	flush()
	if len(parts) == 0 {
		parts = append(parts, &StringLit{exprBase: base, Val: ""})
	}
	in := &InterpExpr{exprBase: base, Parts: parts}
	c.checkExpr(in)
	x.Lowered, x.T = in, tyString
}

// typeKey names a type for impl lookup: a struct or enum name, or Int, Float, Bool, String.
func typeKey(t Type) string {
	if t.Opt {
		return ""
	}
	switch t.Kind {
	case TStruct, TEnum:
		if info, ok := instInfos[t.Name]; ok { // an instance `Box<Int>` is keyed by its generic `Box`
			return info.base
		}
		return t.Name
	case TInt, TFloat, TBool, TString:
		return t.String()
	}
	return ""
}

// lowerImpls turns every `impl` into plain functions named Type__method (so `x.method()` resolves
// to them), checks each trait impl against its trait, and copies in default methods.
func (c *Checker) lowerImpls(f *File) {
	c.traits = map[string]*TraitDecl{}
	c.impls = map[string]map[string]bool{}
	for _, t := range f.Traits {
		c.ds.File = t.File
		if _, dup := c.traits[t.Name]; dup {
			c.ds.add("E0201", "name", t.NameStart, t.NameEnd, fmt.Sprintf("trait `%s` is already defined", t.Name))
			continue
		}
		c.traits[t.Name] = t
		seen := map[string]bool{}
		for _, m := range t.Methods {
			if seen[m.Name] {
				c.ds.add("E0205", "name", m.NameStart, m.NameEnd, fmt.Sprintf("method `%s` is declared twice in trait `%s`", m.Name, t.Name))
			}
			seen[m.Name] = true
		}
	}
	types := map[string]Type{"Int": tyInt, "Float": tyFloat, "Bool": tyBool, "String": tyString}
	generic := map[string]int{} // generic type -> number of type parameters
	for _, s := range f.Structs {
		if len(s.TypeParams) == 0 {
			types[s.Name] = Type{Kind: TStruct, Name: s.Name}
		} else {
			generic[s.Name] = len(s.TypeParams)
		}
	}
	for _, e := range f.Enums {
		if len(e.TypeParams) == 0 {
			types[e.Name] = Type{Kind: TEnum, Name: e.Name}
		} else {
			generic[e.Name] = len(e.TypeParams)
		}
	}
	selfFn := func(m *FuncDecl, ty Type, im *ImplDecl, selfRef *TypeRef) *FuncDecl {
		if selfRef != nil { // generic impl: Self is `Box<T>` and the impl's parameters join the method's
			fn := cloneFuncDecl(m, nil)
			for _, p := range fn.Params {
				p.Type = replaceSelfRef(p.Type, *selfRef)
			}
			if fn.Ret != nil {
				r := replaceSelfRef(*fn.Ret, *selfRef)
				fn.Ret = &r
			}
			fn.TypeParams = append(append([]string{}, im.TypeParams...), m.TypeParams...)
			fn.Bounds = map[string][]string{}
			for k, v := range im.Bounds {
				fn.Bounds[k] = v
			}
			for k, v := range m.Bounds {
				fn.Bounds[k] = append(fn.Bounds[k], v...)
			}
			return fn
		}
		fn := cloneFuncDecl(m, map[string]Type{"Self": ty})
		fn.TypeParams, fn.Bounds = m.TypeParams, m.Bounds
		return fn
	}
	for _, im := range f.Impls {
		c.ds.File = im.File
		ty, ok := types[im.Type]
		var selfRef *TypeRef // set for `impl<T> ... for Box<T>`: methods become generic functions over T
		if n, isGen := generic[im.Type]; isGen {
			okArgs := len(im.TypeArgs) == n
			seenP := map[string]bool{}
			for _, a := range im.TypeArgs {
				isParam := false
				for _, p := range im.TypeParams {
					isParam = isParam || (a.Name == p && len(a.Args) == 0 && a.Elem == nil && a.Key == nil && !a.Opt && !a.IsFn)
				}
				okArgs = okArgs && isParam && !seenP[a.Name]
				seenP[a.Name] = true
			}
			if !okArgs || len(seenP) != len(im.TypeParams) {
				d := c.ds.add("E0326", "type", im.TypeStart, im.TypeEnd, fmt.Sprintf("an `impl` for the generic type `%s` must be written `impl<...> ... for %s<...>` with one distinct type parameter per argument", im.Type, im.Type))
				d.Help = "impls for one specific instance (`Box<Int>`) are not supported; use `impl<T> ... for Box<T>`"
				continue
			}
			ok, selfRef = true, &TypeRef{Name: im.Type, Args: im.TypeArgs, Start: im.TypeStart, End: im.TypeEnd}
		} else if ok && len(im.TypeParams) > 0 {
			c.ds.add("E0326", "type", im.TypeStart, im.TypeEnd, fmt.Sprintf("`%s` has no type parameters, so the `impl` cannot declare any", im.Type))
			continue
		}
		if !ok {
			c.ds.add("E0320", "name", im.TypeStart, im.TypeEnd, fmt.Sprintf("cannot implement for unknown type `%s`", im.Type))
			continue
		}
		var tr *TraitDecl
		if im.Trait != "" {
			if tr = c.traits[im.Trait]; tr == nil {
				c.ds.add("E0320", "name", im.Start, im.Start, fmt.Sprintf("unknown trait `%s`", im.Trait))
				continue
			}
			if c.impls[im.Type][im.Trait] {
				c.ds.add("E0321", "type", im.Start, im.Start, fmt.Sprintf("`%s` already implements `%s`", im.Type, im.Trait))
				continue
			}
			if c.impls[im.Type] == nil {
				c.impls[im.Type] = map[string]bool{}
			}
			c.impls[im.Type][im.Trait] = true
		}
		have := map[string]bool{}
		for _, m := range im.Methods {
			if have[m.Name] {
				c.ds.add("E0205", "name", m.NameStart, m.NameEnd, fmt.Sprintf("method `%s` is defined twice for `%s`", m.Name, im.Type))
				continue
			}
			have[m.Name] = true
			if tr != nil {
				var decl *FuncDecl
				for _, tm := range tr.Methods {
					if tm.Name == m.Name {
						decl = tm
					}
				}
				if decl == nil {
					c.ds.add("E0321", "name", m.NameStart, m.NameEnd, fmt.Sprintf("`%s` is not a method of trait `%s`", m.Name, tr.Name))
					continue
				}
				if len(decl.Params) != len(m.Params) || (decl.Ret == nil) != (m.Ret == nil) {
					d := c.ds.add("E0321", "type", m.NameStart, m.NameEnd, fmt.Sprintf("method `%s` does not match the signature in trait `%s`", m.Name, tr.Name))
					d.Expected = fmt.Sprintf("%d parameter(s)", len(decl.Params))
					d.Actual = fmt.Sprintf("%d parameter(s)", len(m.Params))
				}
			}
			fn := selfFn(m, ty, im, selfRef)
			fn.Name = im.Type + "__" + m.Name
			f.Funcs = append(f.Funcs, fn)
		}
		if tr == nil {
			continue
		}
		var missing []string
		for _, tm := range tr.Methods {
			if have[tm.Name] {
				continue
			}
			if tm.Body == nil {
				missing = append(missing, tm.Name)
				continue
			}
			fn := selfFn(tm, ty, im, selfRef) // the default body, compiled for this type
			fn.Name = im.Type + "__" + tm.Name
			fn.File = tr.File
			f.Funcs = append(f.Funcs, fn)
		}
		if len(missing) > 0 {
			d := c.ds.add("E0321", "type", im.Start, im.Start, fmt.Sprintf("`impl %s for %s` is missing method(s): %s", im.Trait, im.Type, strings.Join(missing, ", ")))
			d.Help = "add the missing method(s), or give them a default body in the trait"
		}
	}
	for _, fn := range f.Funcs { // bounds must name known traits
		for _, bs := range fn.Bounds {
			for _, b := range bs {
				if c.traits[b] == nil {
					c.ds.File = fn.File
					c.ds.add("E0320", "name", fn.NameStart, fn.NameEnd, fmt.Sprintf("unknown trait `%s` in a bound of `%s`", b, fn.Name))
				}
			}
		}
	}
}

// checkBounds verifies that each type argument of a generic call implements the traits its parameter requires.
func (c *Checker) checkBounds(g *FuncDecl, targs []Type, x *Call) bool {
	ok := true
	for i, p := range g.TypeParams {
		for _, b := range g.Bounds[p] {
			if c.impls[typeKey(targs[i])][b] {
				continue
			}
			d := c.ds.add("E0322", "type", x.Start, x.End, fmt.Sprintf("`%s` does not implement trait `%s`, required by `%s` for `%s`", targs[i], b, g.Name, p))
			d.Help = fmt.Sprintf("add `impl %s for %s { ... }`", b, targs[i])
			ok = false
		}
	}
	return ok
}

// dynImpl maps a `dyn Trait` enum to the variant that wraps each implementing type: enum -> typeKey -> variant.
var dynImpl = map[string]map[string]string{}

// typeRefText renders a written type back to source so lowerDyn can generate code from a trait signature.
func typeRefText(tr TypeRef) string {
	var s string
	switch {
	case tr.IsFn:
		var ps []string
		for _, p := range tr.FnParams {
			ps = append(ps, typeRefText(p))
		}
		s = "fn(" + strings.Join(ps, ", ") + ")"
		if tr.FnRet != nil {
			s += " -> " + typeRefText(*tr.FnRet)
		}
	case tr.Key != nil:
		s = "{" + typeRefText(*tr.Key) + ": " + typeRefText(*tr.Elem) + "}"
	case tr.Elem != nil:
		s = "[" + typeRefText(*tr.Elem) + "]"
	default:
		s = tr.Name
		if len(tr.Args) > 0 {
			var as []string
			for _, a := range tr.Args {
				as = append(as, typeRefText(a))
			}
			s += "<" + strings.Join(as, ", ") + ">"
		}
	}
	if tr.Opt {
		s += "?"
	}
	if tr.Bang {
		s += "!"
	}
	return s
}

// mentionsSelf reports whether a written type refers to the implementing type.
func mentionsSelf(tr TypeRef) bool {
	if tr.Name == "Self" {
		return true
	}
	for _, a := range tr.Args {
		if mentionsSelf(a) {
			return true
		}
	}
	for _, p := range tr.FnParams {
		if mentionsSelf(p) {
			return true
		}
	}
	for _, p := range []*TypeRef{tr.Elem, tr.Key, tr.FnRet} {
		if p != nil && mentionsSelf(*p) {
			return true
		}
	}
	return false
}

// lowerDyn builds, for every `dyn Trait` written in the program, an enum with one variant per
// implementing type and one dispatching function per trait method (`dyn__Trait__m`), so
// `x.m()` on a `dyn Trait` is an ordinary method call. All impls are known (whole program), so
// the enum is closed; a concrete value converts to it implicitly.
func (c *Checker) lowerDyn(f *File) {
	dynImpl = map[string]map[string]string{}
	done := map[string]bool{}
	for _, u := range f.Dyn {
		if done[u.Trait] {
			continue
		}
		done[u.Trait] = true
		c.ds.File = u.File
		tr := c.traits[u.Trait]
		if tr == nil {
			c.ds.add("E0320", "name", u.Start, u.End, fmt.Sprintf("unknown trait `%s` in `dyn %s`", u.Trait, u.Trait))
			continue
		}
		var impls []string
		for key, ts := range c.impls {
			if ts[u.Trait] {
				impls = append(impls, key)
			}
		}
		sort.Strings(impls)
		generic := false
		for _, k := range impls {
			for _, s := range f.Structs {
				generic = generic || (s.Name == k && len(s.TypeParams) > 0)
			}
			for _, e := range f.Enums {
				generic = generic || (e.Name == k && len(e.TypeParams) > 0)
			}
		}
		if generic {
			d := c.ds.add("E0325", "type", u.Start, u.End, fmt.Sprintf("`dyn %s` cannot include a generic implementor (an `impl<T> %s for Box<T>`)", u.Trait, u.Trait))
			d.Help = "implement the trait for a concrete wrapper type instead"
			continue
		}
		if len(impls) == 0 {
			d := c.ds.add("E0325", "type", u.Start, u.End, fmt.Sprintf("no type implements trait `%s`, so `dyn %s` has no possible values", u.Trait, u.Trait))
			d.Help = fmt.Sprintf("add `impl %s for SomeType { ... }`", u.Trait)
			continue
		}
		en := dynName(u.Trait)
		var b strings.Builder
		vs := map[string]string{}
		fmt.Fprintf(&b, "enum %s {\n", en)
		for _, k := range impls {
			vs[k] = en + "__" + k
			fmt.Fprintf(&b, "    %s(%s)\n", vs[k], k)
		}
		b.WriteString("}\n")
		for _, m := range tr.Methods {
			if len(m.Params) == 0 || m.Params[0].Name != "self" || m.Params[0].Type.Name != "Self" || len(m.TypeParams) > 0 {
				continue // associated functions and generic methods cannot be called on a trait object
			}
			bad := m.Ret != nil && mentionsSelf(*m.Ret)
			for _, p := range m.Params[1:] {
				bad = bad || mentionsSelf(p.Type)
			}
			if bad {
				d := c.ds.add("E0325", "type", m.NameStart, m.NameEnd, fmt.Sprintf("method `%s` of `%s` mentions Self, so it cannot be called through `dyn %s`", m.Name, u.Trait, u.Trait))
				d.Help = "take and return concrete types in methods you want to call on a `dyn` value"
				continue
			}
			var ps, as []string
			ps = append(ps, "self: "+en)
			for _, p := range m.Params[1:] {
				ps = append(ps, p.Name+": "+typeRefText(p.Type))
				as = append(as, p.Name)
			}
			ret := ""
			if m.Ret != nil {
				ret = " -> " + typeRefText(*m.Ret)
			}
			fmt.Fprintf(&b, "fn %s__%s(%s)%s {\n    match self {\n", en, m.Name, strings.Join(ps, ", "), ret)
			for _, k := range impls {
				fmt.Fprintf(&b, "        %s(v) => v.%s(%s)\n", vs[k], m.Name, strings.Join(as, ", "))
			}
			b.WriteString("    }\n}\n")
		}
		before := len(f.Enums)
		loadAll(en, b.String(), map[string]bool{}, c.ds, f, false)
		for _, e := range f.Enums[before:] {
			e.File = en
		}
		dynImpl[en] = vs
		if c.impls[en] == nil {
			c.impls[en] = map[string]bool{}
		}
		c.impls[en][u.Trait] = true // a `dyn Trait` is itself a Trait
	}
}

// replaceSelfRef rewrites every `Self` in a written type to the impl's target type.
func replaceSelfRef(tr TypeRef, self TypeRef) TypeRef {
	if tr.Name == "Self" && len(tr.Args) == 0 && tr.Elem == nil && tr.Key == nil && !tr.IsFn {
		out := self
		out.Opt, out.Bang = tr.Opt, tr.Bang
		return out
	}
	out := tr
	if tr.Elem != nil {
		e := replaceSelfRef(*tr.Elem, self)
		out.Elem = &e
	}
	if tr.Key != nil {
		k := replaceSelfRef(*tr.Key, self)
		out.Key = &k
	}
	if tr.FnRet != nil {
		r := replaceSelfRef(*tr.FnRet, self)
		out.FnRet = &r
	}
	out.Args = make([]TypeRef, len(tr.Args))
	for i, a := range tr.Args {
		out.Args[i] = replaceSelfRef(a, self)
	}
	out.FnParams = make([]TypeRef, len(tr.FnParams))
	for i, a := range tr.FnParams {
		out.FnParams[i] = replaceSelfRef(a, self)
	}
	return out
}

// hashableKey reports whether t can be a map key: Int, Bool, String, or a struct, enum or array
// whose parts are too (compared and hashed structurally; optional parts are fine, Float is not).
func (c *Checker) hashableKey(t Type) bool {
	return !t.Opt && c.hashable(t, map[string]bool{})
}

func (c *Checker) hashable(t Type, seen map[string]bool) bool {
	switch t.Kind {
	case TErr, TInt, TBool, TString:
		return true
	case TArray:
		return c.hashable(t.elem(), seen)
	case TStruct:
		if seen[t.Name] {
			return true
		}
		seen[t.Name] = true
		if sd := c.structs[t.Name]; sd != nil {
			for _, fl := range sd.Fields {
				if !c.hashable(fl.Ty, seen) {
					return false
				}
			}
		}
		return true
	case TEnum:
		if seen[t.Name] {
			return true
		}
		seen[t.Name] = true
		if ed := c.enums[t.Name]; ed != nil {
			for _, v := range ed.Variants {
				for _, vt := range v.Tys {
					if !c.hashable(vt, seen) {
						return false
					}
				}
			}
		}
		return true
	}
	return false
}

// checkSizedBinary checks an operator with a fixed-width integer operand: both sides must have the same type
// (an Int literal takes the other side's type; a shift count is a plain Int), the result keeps that type, and
// the generated code range-checks it.
func (c *Checker) checkSizedBinary(x *Binary) {
	lt, rt := x.L.ty(), x.R.ty()
	shift := x.Op == SHL || x.Op == SHR
	if isSized(lt) && !shift {
		c.retypeLit(x.R, lt)
	}
	if isSized(rt) && !shift {
		c.retypeLit(x.L, rt)
	}
	lt, rt = x.L.ty(), x.R.ty()
	if lt.Kind == TErr || rt.Kind == TErr {
		x.T = tyErr
		return
	}
	switch x.Op {
	case PLUS, MINUS, STAR, SLASH, PERCENT, AMP, PIPE, CARET:
		x.T = lt
		if !isSized(lt) {
			x.T = rt
		}
		c.expectType(x.R, x.T, "for arithmetic on "+x.T.String())
		c.expectType(x.L, x.T, "for arithmetic on "+x.T.String())
	case SHL, SHR:
		x.T = lt
		if !isSized(lt) {
			c.expectType(x.R, tyInt, "as a shift count (an Int)")
			x.T = tyErr
			return
		}
		c.expectType(x.R, tyInt, "as a shift count (an Int)")
	case LT, LE, GT, GE, EQ, NE:
		x.T = tyBool
		if lt != rt {
			a, b := x.span()
			d := c.ds.add("E0210", "type", a, b, fmt.Sprintf("cannot compare %s with %s", lt, rt))
			d.Expected, d.Actual = lt.String(), rt.String()
			d.Help = "convert one side explicitly, e.g. `int(x)` or `u8(n)`"
		}
	default:
		x.T = tyErr
		a, b := x.span()
		c.ds.add("E0210", "type", a, b, fmt.Sprintf("this operator is not defined for %s", lt))
	}
}

// checkSizedConversion handles the conversion functions of the fixed-width integers: `u8(n)` (n an Int; panics when
// it does not fit), `u8_wrap(n)` (keeps the low 8 bits), and `int(x)` / `float(x)` on a sized value.
func (c *Checker) checkSizedConversion(x *Call) bool {
	name, wrap := x.Name, false
	if strings.HasSuffix(name, "_wrap") {
		name, wrap = strings.TrimSuffix(name, "_wrap"), true
	}
	ty := strings.ToUpper(name)
	if _, ok := sizedInts[ty]; ok && c.funcs[x.Name] == nil && c.lookup(x.Name) == nil {
		if len(x.Args) != 1 {
			c.ds.add("E0231", "type", x.Start, x.End, fmt.Sprintf("`%s` takes 1 argument, found %d", x.Name, len(x.Args)))
			return true
		}
		x.T = Type{Kind: TInt, Name: ty}
		x.Builtin = "to_sized"
		if wrap {
			x.Builtin = "to_sized_wrap"
		}
		if at := x.Args[0].ty(); isSized(at) {
			// converting between sized types goes through Int explicitly
			a, b := x.Args[0].span()
			d := c.ds.add("E0210", "type", a, b, fmt.Sprintf("`%s` converts an Int, found %s", x.Name, at))
			d.Help = fmt.Sprintf("write `%s(int(x))`", x.Name)
			return true
		}
		c.expectType(x.Args[0], tyInt, "in call to `"+x.Name+"`")
		return true
	}
	if (x.Name == "int" || x.Name == "float") && len(x.Args) == 1 && c.funcs[x.Name] == nil && isSized(x.Args[0].ty()) {
		if x.Name == "int" {
			x.Builtin, x.T = "sized_to_int", tyInt
		} else {
			x.Builtin, x.T = "float", tyFloat
		}
		return true
	}
	return false
}
