package compiler

import (
	"fmt"
	"math"
	"regexp"
	"strings"
)

// State block (see rt/core.sb): word 0 = shadow-stack top, word 1 = debug frame top.
const (
	stTop = "[rip + sable_rt_state]"
	stDbg = "[rip + sable_rt_state + 8]"
)

func isRT(file string) bool { return strings.HasPrefix(file, "rt/") }

// symName is the assembler symbol of a function. Runtime functions named rt_x
// are exported as sable_x so generated code can call them by fixed names.
func symName(fn *FuncDecl) string {
	if fn.Sym != "" {
		return "sable_fn_" + fn.Sym
	}
	if isRT(fn.File) && strings.HasPrefix(fn.Name, "rt_") {
		return "sable_" + strings.TrimPrefix(fn.Name, "rt_")
	}
	return "sable_fn_" + fn.Name
}

// Object layout (must match runtime/sable_rt.c):
//
//	[0]  next   (all-objects list)
//	[8]  mark   (u32) | kind (u32)   kind: 0 struct, 1 string, 2 static string
//	[16] n      (field count or string byte length)
//	[24] refmask (bit i set => field i is a GC pointer)
//	[32] payload (fields: 8 bytes each, or string bytes)
const objHeader = 16 // struct-like objects: word0 (kind|mark|n), word1 (pointer mask), fields from +16

var argRegs = []string{"rdi", "rsi", "rdx", "rcx", "r8", "r9"}

type slot struct {
	root bool // GC-visible shadow-stack slot
	idx  int
}

type loopLabels struct {
	cont, brk string
	defers    int // len(f.defers) when the loop was entered
}

// Options controls code generation.
type Options struct {
	Debug bool   // emit call-stack/line tracking so panics print a stack trace
	File  string // source file name shown in traces
}

type funcText struct {
	sym  string
	text string
}

type gen struct {
	funcs    []funcText
	opts     Options
	dbgNames []string
	out      strings.Builder
	strs     map[string]int
	strList  []string
	nfunc    int
	structs  map[string]*StructDecl
	fvWraps  map[*FuncDecl]string // named functions used as values -> wrapper symbol
}

type fgen struct {
	g      *gen
	fn     *FuncDecl
	id     int
	dbg    int // first of 3 debug-frame slots (line, name, prev), or -1
	b      strings.Builder
	np     int // plain (non-GC) slots
	nr     int // root (GC) slots
	slots  map[*Symbol]slot
	lbl    int
	loops  []loopLabels
	defers []*DeferStmt // pending `defer`s of the blocks being generated, in registration order
}

// Generate emits x86-64 (Intel syntax, GNU as) assembly for a checked file.
//
// Calling convention: System V AMD64. Every function keeps its GC pointers in
// a shadow-stack frame linked from `sable_top`, so the collector finds roots
// precisely without scanning machine stacks.
func Generate(f *File) string { return GenerateOpts(f, Options{}) }

// GenerateOpts is Generate with options.
func GenerateOpts(f *File, o Options) string {
	g := &gen{opts: o, strs: map[string]int{}, structs: map[string]*StructDecl{}}
	for _, s := range f.Structs {
		g.structs[s.Name] = s
	}
	g.out.WriteString("\t.intel_syntax noprefix\n\t.text\n")
	for _, fn := range f.Funcs {
		g.genFunc(fn)
	}
	g.emitReachable()
	mf := 0
	for _, fn := range f.Funcs {
		if fn.Name == "main" && !isRT(fn.File) && fn.RetTy.Kind == TResult {
			mf = 1
		}
	}
	g.out.WriteString("\t.globl sable_overflow_trap\nsable_overflow_trap:\n\tcall sable_panic_overflow\n\t.globl sable_range_trap\nsable_range_trap:\n\tcall sable_panic_range\n\t.globl sable_divzero_trap\nsable_divzero_trap:\n\tcall sable_panic_divzero\n")
	// Process entry: no libc. rt_start(argc, argv) never returns (it exits via syscall).
	fmt.Fprintf(&g.out, "\t.globl _start\n_start:\n\txor ebp, ebp\n\tmov rdi, QWORD PTR [rsp]\n\tlea rsi, [rsp + 8]\n\tand rsp, -16\n"+
		"\tlea rax, [rip + .Ldbgfile]\n\tmov QWORD PTR [rip + sable_rt_state + 16], rax\n\tmov QWORD PTR [rip + sable_rt_state + 32], %d\n"+
		// Fatal-signal handler on its own stack, so stack overflow reports an error instead of a bare SIGSEGV.
		"\tlea rax, [rip + sable_altstack]\n\tmov QWORD PTR [rip + sable_sigdata], rax\n\tmov QWORD PTR [rip + sable_sigdata + 8], 0\n\tmov QWORD PTR [rip + sable_sigdata + 16], 65536\n"+
		"\tmov rax, 131\n\tlea rdi, [rip + sable_sigdata]\n\txor esi, esi\n\tsyscall\n"+
		"\tlea rax, [rip + sable_segv]\n\tmov QWORD PTR [rip + sable_sigdata + 32], rax\n\tmov QWORD PTR [rip + sable_sigdata + 48], rax\n\tmov rax, 201326592\n\tmov QWORD PTR [rip + sable_sigdata + 40], rax\n\tmov QWORD PTR [rip + sable_sigdata + 56], 0\n"+
		"\tmov rdi, 11\n\tlea rsi, [rip + sable_sigdata + 32]\n\txor edx, edx\n\tmov r10, 8\n\tmov rax, 13\n\tsyscall\n"+
		"\tmov rdi, 7\n\tlea rsi, [rip + sable_sigdata + 32]\n\txor edx, edx\n\tmov r10, 8\n\tmov rax, 13\n\tsyscall\n"+
		"\tmov rdi, QWORD PTR [rsp]\n\tlea rsi, [rsp + 8]\n\tcall sable_start\n\tud2\n"+
		"\t.globl sable_sigterm\nsable_sigterm:\n\tmov QWORD PTR [rip + sable_rt_state + 1088], 1\n\tret\n"+
		"\t.globl sable_sigret\nsable_sigret:\n\tmov rax, 15\n\tsyscall\n\tud2\n"+
		// catch_shutdown(): SIGTERM and SIGINT set the shutdown flag instead of killing the process (no SA_RESTART, so blocking calls return).
		"\t.globl sable_catch_shutdown\nsable_catch_shutdown:\n\tlea rax, [rip + sable_sigterm]\n\tmov QWORD PTR [rip + sable_sigdata + 64], rax\n\tmov QWORD PTR [rip + sable_sigdata + 72], 67108864\n"+
		"\tlea rax, [rip + sable_sigret]\n\tmov QWORD PTR [rip + sable_sigdata + 80], rax\n\tmov QWORD PTR [rip + sable_sigdata + 88], 0\n"+
		"\tmov rdi, 15\n\tlea rsi, [rip + sable_sigdata + 64]\n\txor edx, edx\n\tmov r10, 8\n\tmov rax, 13\n\tsyscall\n"+
		"\tmov rdi, 2\n\tlea rsi, [rip + sable_sigdata + 64]\n\txor edx, edx\n\tmov r10, 8\n\tmov rax, 13\n\tsyscall\n\tret\n"+
		"\t.globl sable_segv\nsable_segv:\n\tmov rax, 1\n\tmov rdi, 2\n\tlea rsi, [rip + .Lsegvmsg]\n\tmov rdx, %d\n\tsyscall\n\tmov rax, 231\n\tmov rdi, 101\n\tsyscall\n\tud2\n", mf, len(segvMsg))
	g.out.WriteString("\t.section .rodata\n\t.balign 8\n")
	fmt.Fprintf(&g.out, ".Lsegvmsg:\n\t.byte %s\n\t.balign 8\n", byteList(segvMsg))
	for i, n := range g.dbgNames {
		fmt.Fprintf(&g.out, ".Ldbgname%d:\n\t.asciz %q\n", i, n)
	}
	fmt.Fprintf(&g.out, ".Ldbgfile:\n\t.asciz %q\n\t.balign 8\n", g.opts.File)
	for i, s := range g.strList {
		// static string: word0 = kind 3 | length << 8, bytes follow at +8
		fmt.Fprintf(&g.out, ".Lstr%d:\n\t.quad %d\n", i, len(s)<<8|3)
		if len(s) > 0 {
			fmt.Fprintf(&g.out, "\t.byte %s\n", byteList(s))
		}
		g.out.WriteString("\t.balign 8\n")
	}
	g.out.WriteString("\t.bss\n\t.balign 4096\n\t.globl sable_rt_state\nsable_rt_state:\n\t.zero 8192\n")
	g.out.WriteString("sable_sigdata:\n\t.zero 96\n\t.balign 16\nsable_altstack:\n\t.zero 65536\n")
	return g.out.String()
}

const segvMsg = "fatal: stack overflow or invalid memory access (exit 101)\n"

func byteList(s string) string {
	parts := make([]string, len(s))
	for i := 0; i < len(s); i++ {
		parts[i] = fmt.Sprint(s[i])
	}
	return strings.Join(parts, ",")
}

func (g *gen) strLabel(s string) string {
	i, ok := g.strs[s]
	if !ok {
		i = len(g.strList)
		g.strs[s] = i
		g.strList = append(g.strList, s)
	}
	return fmt.Sprintf(".Lstr%d", i)
}

func (f *fgen) emit(format string, a ...any) {
	fmt.Fprintf(&f.b, "\t"+format+"\n", a...)
}
func (f *fgen) label(l string) { fmt.Fprintf(&f.b, "%s:\n", l) }
func (f *fgen) newLabel() string {
	f.lbl++
	return fmt.Sprintf(".Lf%d_%d", f.id, f.lbl)
}

func (f *fgen) newSlot(ref bool) slot {
	if ref {
		f.nr++
		return slot{true, f.nr - 1}
	}
	f.np++
	return slot{false, f.np - 1}
}

func (f *fgen) mem(s slot) string {
	if s.root {
		return fmt.Sprintf("QWORD PTR [rbp + (%d - .Lf%d_ro)]", 8*s.idx, f.id)
	}
	return fmt.Sprintf("QWORD PTR [rbp - %d]", 8*(s.idx+1))
}

// release clears a rooted temporary once it has been consumed, so a dead
// temporary cannot keep garbage alive until the function returns.
func (f *fgen) release(s slot) {
	if s.root {
		f.emit("mov %s, 0", f.mem(s))
	}
}

func (f *fgen) store(s slot) { f.emit("mov %s, rax", f.mem(s)) }
func (f *fgen) load(s slot, reg string) {
	f.emit("mov %s, %s", reg, f.mem(s))
}

// fvWrapper returns the symbol of a stub that lets a named function be called like a closure:
// the hidden closure argument (rdi) is dropped by shifting the real arguments down.
func (g *gen) fvWrapper(fn *FuncDecl) string {
	if g.fvWraps == nil {
		g.fvWraps = map[*FuncDecl]string{}
	}
	if w, ok := g.fvWraps[fn]; ok {
		return w
	}
	w := "sable_fv_" + strings.TrimPrefix(symName(fn), "sable_")
	g.fvWraps[fn] = w
	var o strings.Builder
	fmt.Fprintf(&o, "\t.globl %s\n%s:\n", w, w)
	for i := range fn.Params {
		fmt.Fprintf(&o, "\tmov %s, %s\n", argRegs[i], argRegs[i+1])
	}
	fmt.Fprintf(&o, "\tjmp %s\n", symName(fn))
	g.funcs = append(g.funcs, funcText{w, o.String()})
	return w
}

func (g *gen) genFunc(fn *FuncDecl) {
	g.nfunc++
	f := &fgen{g: g, fn: fn, id: g.nfunc, slots: map[*Symbol]slot{}, dbg: -1}
	if g.opts.Debug && !isRT(fn.File) {
		f.dbg = f.newSlot(false).idx
		f.newSlot(false)
		f.newSlot(false)
		g.dbgNames = append(g.dbgNames, fn.Name)
	}
	var paramSlots []slot
	for _, p := range fn.Params {
		s := f.newSlot(p.Ty.IsRef())
		f.slots[p.Sym] = s
		paramSlots = append(paramSlots, s)
	}
	var capInit strings.Builder
	for i, cp := range fn.Caps { // copy captured variables out of the closure object on entry
		s := f.slotFor(cp.Inner)
		fmt.Fprintf(&capInit, "\tmov rax, %s\n\tmov rax, QWORD PTR [rax + %d]\n\tmov %s, rax\n", f.mem(paramSlots[0]), objHeader+8*(i+1), f.mem(s))
	}
	f.genBlock(fn.Body)
	if isUnitResult(fn.RetTy) {
		f.okUnit() // falling off the end of a Unit! function succeeds
	}
	retL := fmt.Sprintf(".Lf%d_ret", f.id)

	var o strings.Builder
	fmt.Fprintf(&o, "\t.globl %s\n%s:\n", symName(fn), symName(fn))
	fmt.Fprintf(&o, "\tpush rbp\n\tmov rbp, rsp\n\tsub rsp, .Lf%d_sz\n", f.id)
	if f.dbg >= 0 {
		k := f.dbg
		fmt.Fprintf(&o, "\tmov rax, QWORD PTR [rip + sable_rt_state + 8]\n\tmov QWORD PTR [rbp - %d], rax\n", 8*(k+3))
		fmt.Fprintf(&o, "\tlea rax, [rip + .Ldbgname%d]\n\tmov QWORD PTR [rbp - %d], rax\n", len(g.dbgNames)-1, 8*(k+2))
		fmt.Fprintf(&o, "\tmov QWORD PTR [rbp - %d], 0\n\tlea rax, [rbp - %d]\n\tmov QWORD PTR [rip + sable_rt_state + 8], rax\n", 8*(k+1), 8*(k+3))
	}
	if f.nr > 0 { // only functions that hold GC pointers need a shadow-stack frame
		fmt.Fprintf(&o, "\tmov rax, QWORD PTR [rip + sable_rt_state]\n\tmov QWORD PTR [rbp - .Lf%d_b], rax\n", f.id)
		fmt.Fprintf(&o, "\tmov QWORD PTR [rbp - .Lf%d_b + 8], %d\n", f.id, f.nr)
		for i := 0; i < f.nr; i++ {
			fmt.Fprintf(&o, "\tmov QWORD PTR [rbp + (%d - .Lf%d_ro)], 0\n", 8*i, f.id)
		}
		fmt.Fprintf(&o, "\tlea rax, [rbp - .Lf%d_b]\n\tmov QWORD PTR [rip + sable_rt_state], rax\n", f.id)
	}
	for i, s := range paramSlots {
		if i < len(argRegs) {
			fmt.Fprintf(&o, "\tmov %s, %s\n", f.mem(s), argRegs[i])
		} else { // arguments beyond the sixth were pushed by the caller: [rbp+16] is the seventh
			fmt.Fprintf(&o, "\tmov rax, QWORD PTR [rbp + %d]\n\tmov %s, rax\n", 16+8*(i-len(argRegs)), f.mem(s))
		}
	}
	o.WriteString(capInit.String())
	o.WriteString(f.b.String())
	// Falling off the end of a Unit function returns; value functions are
	// proven to return by the checker, so rax is unspecified here.
	fmt.Fprintf(&o, "%s:\n", retL)
	if f.nr > 0 {
		fmt.Fprintf(&o, "\tmov rcx, QWORD PTR [rbp - .Lf%d_b]\n\tmov QWORD PTR [rip + sable_rt_state], rcx\n", f.id)
	}
	if f.dbg >= 0 {
		fmt.Fprintf(&o, "\tmov rcx, QWORD PTR [rbp - %d]\n\tmov QWORD PTR [rip + sable_rt_state + 8], rcx\n", 8*(f.dbg+3))
	}
	o.WriteString("\tleave\n\tret\n")
	ro := 8*f.np + 8*f.nr
	text := o.String()
	// Frame geometry is only known now; substitute it textually (symbolic
	// .set constants are parsed as memory operands in Intel syntax).
	text = strings.ReplaceAll(text, fmt.Sprintf(".Lf%d_ro", f.id), fmt.Sprint(ro))
	text = strings.ReplaceAll(text, fmt.Sprintf(".Lf%d_b", f.id), fmt.Sprint(ro+16))
	text = strings.ReplaceAll(text, fmt.Sprintf(".Lf%d_sz", f.id), fmt.Sprint((ro+16+15)/16*16))
	o.Reset()
	o.WriteString(peephole(text))
	g.funcs = append(g.funcs, funcText{symName(fn), o.String()})
}

// newBox moves the value in rax into a fresh heap cell and stores the cell in the variable's slot.
func (f *fgen) newBox(sym *Symbol) {
	tmp := f.newSlot(sym.Ty.IsRef())
	f.store(tmp)
	var mask int
	if sym.Ty.IsRef() {
		mask = 1
	}
	f.emit("mov rdi, 1")
	f.emit("mov rsi, %d", mask)
	f.rtcall("sable_alloc_struct")
	f.load(tmp, "rcx")
	f.emit("mov QWORD PTR [rax + %d], rcx", objHeader)
	f.release(tmp)
	f.store(f.slotFor(sym))
}

func (f *fgen) genBlock(b *Block) {
	mark := len(f.defers)
	for _, s := range b.Stmts {
		f.genStmt(s)
	}
	f.endScope(mark, false)
}

// runDefers emits the calls of the pending defers from the innermost down to
// index `from`, last-in first-out. The value in rax (a pointer when refRax)
// is kept in a slot across the calls. The defers stay registered, so other
// exits of the same scope run them too.
func (f *fgen) runDefers(from int, refRax bool) {
	if len(f.defers) <= from {
		return
	}
	saved := f.defers
	tmp := f.newSlot(refRax)
	f.store(tmp)
	for i := len(saved) - 1; i >= from; i-- {
		f.defers = saved[:i] // a `?` inside this call must not rerun this defer
		f.genExpr(saved[i].Call)
	}
	f.defers = saved
	f.load(tmp, "rax")
	f.release(tmp)
}

// endScope runs the defers registered since mark (the block fell off its end)
// and unregisters them.
func (f *fgen) endScope(mark int, refRax bool) {
	f.runDefers(mark, refRax)
	f.defers = f.defers[:mark]
}

func (f *fgen) slotFor(sym *Symbol) slot {
	s, ok := f.slots[sym]
	if !ok {
		s = f.newSlot(sym.Ty.IsRef() || sym.Boxed)
		f.slots[sym] = s
	}
	return s
}

func (f *fgen) genStmt(st Stmt) {
	if f.dbg >= 0 {
		if _, isBlock := st.(*Block); !isBlock {
			a, _ := st.pos()
			f.emit("mov QWORD PTR [rbp - %d], %d", 8*(f.dbg+1), a.Line)
		}
	}
	switch s := st.(type) {
	case *Block:
		f.genBlock(s)
	case *LetStmt:
		f.genExpr(s.Init)
		if s.Sym.Boxed {
			f.newBox(s.Sym)
		} else {
			f.store(f.slotFor(s.Sym))
		}
	case *AssignStmt:
		switch t := s.Target.(type) {
		case *Ident:
			f.genExpr(s.Value)
			if t.Sym.Boxed {
				f.load(f.slots[t.Sym], "rcx")
				f.emit("mov QWORD PTR [rcx + %d], rax", objHeader)
			} else {
				f.store(f.slots[t.Sym])
			}
		case *IndexExpr:
			if t.X.ty().Kind == TMap {
				kt, vt := t.X.ty().kv()
				m := f.newSlot(true)
				key := f.newSlot(kt.IsRef())
				f.genExpr(t.X)
				f.store(m)
				f.genExpr(t.Index)
				f.store(key)
				f.genExpr(s.Value)
				f.emit("mov rdx, rax")
				f.load(m, "rdi")
				f.load(key, "rsi")
				f.emit("mov rcx, %d", mapFlags(kt, vt))
				f.rtcall("sable_map_set")
				f.release(key)
				f.release(m)
				break
			}
			arr := f.newSlot(true)
			idx := f.newSlot(false)
			f.genExpr(t.X)
			f.store(arr)
			f.genExpr(t.Index)
			f.store(idx)
			f.genExpr(s.Value)
			f.emit("mov rdx, rax")
			f.load(arr, "rdi")
			f.load(idx, "rsi")
			f.rtcall("sable_arr_set")
			f.release(arr)
		case *FieldExpr:
			f.genExpr(t.X)
			obj := f.newSlot(true)
			f.store(obj)
			f.genExpr(s.Value)
			f.load(obj, "rcx")
			f.emit("mov QWORD PTR [rcx + %d], rax", objHeader+8*t.Field.Index)
			f.release(obj)
		}
	case *ExprStmt:
		f.genExpr(s.X)
	case *ReturnStmt:
		if s.Value != nil && !(isUnitResult(f.fn.RetTy) && s.Value.ty().Kind == TUnit) {
			f.genExpr(s.Value)
		} else if isUnitResult(f.fn.RetTy) {
			if s.Value != nil {
				f.genExpr(s.Value)
			}
			f.okUnit()
		}
		f.runDefers(0, f.fn.RetTy.IsRef())
		f.emit("jmp .Lf%d_ret", f.id)
	case *DeferStmt:
		f.defers = append(f.defers, s)
	case *IfStmt:
		f.genIf(s, false)
	case *WhileStmt:
		top, end := f.newLabel(), f.newLabel()
		f.label(top)
		if s.BindSym == nil && s.Cond.ty().Kind == TBool && !s.Cond.ty().Opt {
			f.genCond(s.Cond, end, false)
		} else {
			f.genExpr(s.Cond)
			f.emit("test rax, rax")
			f.emit("jz %s", end)
		}
		if s.BindSym != nil {
			f.unboxIfScalar(s.Cond.ty())
			f.store(f.slotFor(s.BindSym))
		}
		f.loops = append(f.loops, loopLabels{top, end, len(f.defers)})
		f.genBlock(s.Body)
		f.loops = f.loops[:len(f.loops)-1]
		f.emit("jmp %s", top)
		f.label(end)
	case *ForStmt:
		f.genFor(s)
	case *MatchStmt:
		f.genMatch(s, false)
	case *BranchStmt:
		l := f.loops[len(f.loops)-1]
		f.runDefers(l.defers, false)
		if s.Break {
			f.emit("jmp %s", l.brk)
		} else {
			f.emit("jmp %s", l.cont)
		}
	}
}

// simple expressions can be loaded straight into a register without clobbering rax.
func (f *fgen) isSimple(e Expr) bool {
	if e.wrapped() {
		return false
	}
	switch x := e.(type) {
	case *IntLit, *BoolLit, *FloatLit:
		return true
	case *Ident:
		return (x.Sym != nil && x.Variant == nil && !x.Sym.Boxed) || x.Const != nil
	}
	return false
}

func (f *fgen) loadSimple(e Expr, reg string) {
	switch x := e.(type) {
	case *FloatLit:
		f.emit("mov %s, %d", reg, int64(math.Float64bits(x.Val)))
	case *IntLit:
		f.emit("mov %s, %d", reg, x.Val)
	case *BoolLit:
		v := 0
		if x.Val {
			v = 1
		}
		f.emit("mov %s, %d", reg, v)
	case *Ident:
		if x.Const != nil && x.Const.IsStr {
			f.emit("lea %s, [rip + %s]", reg, f.g.strLabel(x.Const.Str))
		} else if x.Const != nil {
			f.emit("mov %s, %d", reg, x.Const.Val)
		} else {
			f.load(f.slots[x.Sym], reg)
		}
	}
}

func (f *fgen) rtcall(name string) { f.emit("call %s", name) }

func (f *fgen) genExpr(e Expr) {
	f.genRaw(e)
	ty := e.ty()
	if v := e.dynVariant(); v != nil {
		f.wrapDyn(v, ty)
		ty = Type{Kind: TEnum, Name: v.Enum.Name}
	}
	if e.boxed() {
		f.boxScalar()
		ty.Opt = true
	}
	if e.resultWrapped() {
		f.wrapOk(ty)
	}
}

// wrapDyn turns the concrete value in rax into the `dyn Trait` enum value for variant v.
func (f *fgen) wrapDyn(v *Variant, concrete Type) {
	tmp := f.newSlot(concrete.IsRef())
	f.store(tmp)
	mask := 0
	if concrete.IsRef() {
		mask = 2
	}
	f.emit("mov rdi, 2")
	f.emit("mov rsi, %d", mask)
	f.rtcall("sable_alloc_struct")
	f.emit("mov QWORD PTR [rax + %d], %d", objHeader, v.Tag)
	f.load(tmp, "rcx")
	f.emit("mov QWORD PTR [rax + %d], rcx", objHeader+8)
	f.release(tmp)
}

// unboxIfScalar reads the Int/Float/Bool out of the non-none Int?/Float?/Bool? box in rax.
func (f *fgen) unboxIfScalar(t Type) {
	if t.Opt && isScalar(t) {
		f.emit("mov rax, QWORD PTR [rax + %d]", objHeader)
	}
}

// boxScalar turns the Int/Float/Bool in rax into a present Int?/Float?/Bool?: a one-word heap box.
func (f *fgen) boxScalar() {
	tmp := f.newSlot(false)
	f.store(tmp)
	f.emit("mov rdi, 1")
	f.emit("xor esi, esi")
	f.rtcall("sable_alloc_struct")
	f.load(tmp, "rcx")
	f.emit("mov QWORD PTR [rax + %d], rcx", objHeader)
	f.release(tmp)
}

// wrapOk turns the success value in rax into a T! result object.
func (f *fgen) wrapOk(inner Type) {
	tmp := f.newSlot(inner.IsRef())
	f.store(tmp)
	mask := 4
	if inner.IsRef() {
		mask = 6
	}
	f.emit("mov rdi, %d", mask)
	f.rtcall("sable_result_alloc")
	f.load(tmp, "rcx")
	f.emit("mov QWORD PTR [rax + %d], rcx", objHeader+8)
	f.release(tmp)
}

func (f *fgen) okUnit() {
	f.emit("mov rdi, 4")
	f.rtcall("sable_result_alloc")
}

func (f *fgen) genRaw(e Expr) {
	switch x := e.(type) {
	case *InterpExpr:
		// Evaluate every part into consecutive rooted slots, then join them with ONE allocation.
		n := len(x.Parts)
		parts := make([]slot, n)
		for i := range parts {
			parts[i] = f.newSlot(true)
		}
		for i, p := range x.Parts {
			f.genExpr(p)
			switch p.ty().Kind {
			case TInt:
				f.emit("mov rdi, rax")
				f.rtcall("sable_str_from_int")
			case TBool:
				f.emit("mov rdi, rax")
				f.rtcall("sable_str_from_bool")
			case TFloat:
				f.emit("mov rdi, rax")
				f.rtcall("sable_str_from_float")
			}
			f.store(parts[i])
		}
		f.emit("lea rdi, [rbp + (%d - .Lf%d_ro)]", 8*parts[0].idx, f.id)
		f.emit("mov rsi, %d", n)
		f.rtcall("sable_str_join")
		for _, p := range parts {
			f.release(p)
		}
	case *TryExpr:
		res := f.newSlot(true)
		okL := f.newLabel()
		f.genExpr(x.X)
		f.store(res)
		f.emit("cmp QWORD PTR [rax + %d], 0", objHeader)
		f.emit("jne %s", okL)
		f.emit("mov rdi, QWORD PTR [rax + %d]", objHeader+16)
		f.emit("lea rsi, [rip + %s]", f.g.strLabel(x.Loc))
		f.rtcall("sable_err_add_trace")
		f.load(res, "rax")
		f.runDefers(0, true)
		f.emit("jmp .Lf%d_ret", f.id)
		f.label(okL)
		f.load(res, "rcx")
		f.emit("mov rax, QWORD PTR [rcx + %d]", objHeader+8)
		f.release(res)
	case *FloatLit:
		f.emit("mov rax, %d", int64(math.Float64bits(x.Val)))
	case *IntLit:
		f.emit("mov rax, %d", x.Val)
	case *BoolLit:
		f.loadSimple(x, "rax")
	case *NoneLit:
		f.emit("xor eax, eax")
	case *StringLit:
		f.emit("lea rax, [rip + %s]", f.g.strLabel(x.Val))
	case *Ident:
		if x.FuncRef != nil { // a closure object with no captures, calling through a register-shifting wrapper
			f.emit("mov rdi, 1")
			f.emit("xor esi, esi")
			f.rtcall("sable_alloc_struct")
			f.emit("lea rcx, [rip + %s]", f.g.fvWrapper(x.FuncRef))
			f.emit("mov QWORD PTR [rax + %d], rcx", objHeader)
		} else if x.Const != nil && x.Const.IsStr {
			f.emit("lea rax, [rip + %s]", f.g.strLabel(x.Const.Str))
		} else if x.Const != nil {
			f.emit("mov rax, %d", x.Const.Val)
		} else if x.Variant != nil {
			f.genEnumLit(x.Variant, nil)
		} else {
			f.load(f.slots[x.Sym], "rax")
			if x.Sym.Boxed {
				f.emit("mov rax, QWORD PTR [rax + %d]", objHeader)
			}
		}
	case *Unary:
		f.genExpr(x.X)
		if x.Op == MINUS && x.X.ty().Kind == TFloat {
			f.emit("mov rcx, %d", int64(math.MinInt64)) // flip the sign bit
			f.emit("xor rax, rcx")
		} else if x.Op == MINUS {
			f.emit("neg rax")
			f.emit("jo sable_overflow_trap")
			if t := x.ty(); isSized(t) {
				f.sizedCheck(t)
			}
		} else {
			f.emit("xor rax, 1")
		}
	case *Binary:
		f.genBinary(x)
	case *Call:
		if x.Lowered != nil {
			f.genExpr(x.Lowered)
			return
		}
		f.genCall(x)
	case *StructLit:
		f.genStructLit(x)
	case *FieldExpr:
		f.genExpr(x.X)
		f.emit("mov rax, QWORD PTR [rax + %d]", objHeader+8*x.Field.Index)
	case *ArrayLit:
		f.genArrayLit(x)
	case *IfExpr:
		f.genIf(x.S, true)
	case *MatchExpr:
		f.genMatch(x.M, true)
	case *Lambda:
		var mask uint64
		for i, cp := range x.Caps {
			if cp.Inner.Ty.IsRef() || cp.Inner.Boxed {
				mask |= 1 << uint(i+1)
			}
		}
		f.emit("mov rdi, %d", 1+len(x.Caps))
		f.emit("movabs rsi, %d", int64(mask))
		f.rtcall("sable_alloc_struct")
		f.emit("lea rcx, [rip + %s]", symName(x.Decl))
		f.emit("mov QWORD PTR [rax + %d], rcx", objHeader)
		for i, cp := range x.Caps {
			f.load(f.slots[cp.Outer], "rcx")
			f.emit("mov QWORD PTR [rax + %d], rcx", objHeader+8*(i+1))
		}
	case *CallValue:
		if x.UFCS != nil {
			f.genRaw(x.UFCS)
			return
		}
		fp := f.newSlot(true)
		f.genExpr(x.Fn)
		f.store(fp)
		done := f.passArgs(x.Args, 1)
		f.load(fp, "rdi")
		f.emit("mov rax, QWORD PTR [rdi + %d]", objHeader)
		f.emit("call rax")
		f.release(fp)
		done()
	case *MapLit:
		f.genMapLit(x)
	case *IndexExpr:
		arr := f.newSlot(true)
		f.genExpr(x.X)
		f.store(arr)
		if x.X.ty().Kind == TMap {
			key := f.newSlot(x.Index.ty().IsRef())
			f.genExpr(x.Index)
			f.store(key)
			f.load(arr, "rdi")
			f.load(key, "rsi")
			f.rtcall("sable_map_get")
			f.release(key)
			f.release(arr)
			break
		}
		f.genExpr(x.Index)
		f.emit("mov rsi, rax")
		f.load(arr, "rdi")
		f.rtcall("sable_arr_get")
		f.release(arr)
	}
}

// sizedCheck emits the range check for the fixed-width integer type t on the value in rax (panics when it does
// not fit): extend the low bits back to 64 bits and compare with the original.
func (f *fgen) sizedCheck(t Type) {
	f.sizedExtend(t, "rdx")
	f.emit("cmp rdx, rax")
	f.emit("jne sable_range_trap")
}

// sizedExtend writes the value of rax truncated to t's width and sign- or zero-extended into dst (shifts only:
// the assembler has no movsx).
func (f *fgen) sizedExtend(t Type, dst string) {
	bits := map[string]int{"U8": 8, "I8": 8, "U16": 16, "I16": 16, "U32": 32, "I32": 32}[t.Name]
	if dst != "rax" {
		f.emit("mov %s, rax", dst)
	}
	f.emit("mov rcx, %d", 64-bits)
	f.emit("shl %s, cl", dst)
	if t.Name[0] == 'I' {
		f.emit("sar %s, cl", dst)
	} else {
		f.emit("shr %s, cl", dst)
	}
}

func (f *fgen) genBinary(x *Binary) {
	f.genBinaryRaw(x)
	if t := x.ty(); isSized(t) {
		switch x.Op {
		case PLUS, MINUS, STAR, SLASH, PERCENT, SHL:
			f.sizedCheck(t)
		}
	}
}

func (f *fgen) genBinaryRaw(x *Binary) {
	switch x.Op {
	case ANDAND, OROR:
		end := f.newLabel()
		f.genExpr(x.L)
		f.emit("test rax, rax")
		if x.Op == ANDAND {
			f.emit("jz %s", end)
		} else {
			f.emit("jnz %s", end)
		}
		f.genExpr(x.R)
		f.label(end)
		return
	}
	if x.Op == COALESCE {
		// a ?? b: the left value if present, else b (evaluated only then)
		end := f.newLabel()
		f.genExpr(x.L)
		f.emit("test rax, rax")
		f.emit("jz %s", end+"_d")
		if !x.T.Opt {
			f.unboxIfScalar(x.L.ty())
		}
		f.emit("jmp %s", end)
		f.label(end + "_d")
		f.genExpr(x.R)
		f.label(end)
		return
	}
	lt, rt := x.L.ty(), x.R.ty()
	isStr := lt.Kind == TString && !lt.Opt && rt.Kind == TString && !rt.Opt
	if imm, ok := f.immOf(x.R); ok && !isStr {
		switch x.Op {
		case PLUS, MINUS, AMP, PIPE, CARET:
			f.genExpr(x.L)
			f.emit("%s rax, %d", map[TokKind]string{PLUS: "add", MINUS: "sub", AMP: "and", PIPE: "or", CARET: "xor"}[x.Op], imm)
			if x.Op == PLUS || x.Op == MINUS {
				f.emit("jo sable_overflow_trap")
			}
			return
		case EQ, NE, LT, LE, GT, GE:
			if lt.Kind == TInt || lt.Kind == TBool {
				f.genExpr(x.L)
				f.emit("cmp rax, %d", imm)
				f.emit("set%s al", map[TokKind]string{EQ: "e", NE: "ne", LT: "l", LE: "le", GT: "g", GE: "ge"}[x.Op])
				f.emit("movzx eax, al")
				return
			}
		}
	}
	// Evaluate operands: L into a temp (rooted if it is a GC pointer), R into rax.
	if f.isSimple(x.R) && !isStr {
		f.genExpr(x.L)
		f.loadSimple(x.R, "rcx")
	} else {
		// Both operands of a reference-typed operation must be rooted: the
		// operation itself (e.g. concat) may allocate and trigger a collection.
		tmp := f.newSlot(x.L.ty().IsRef())
		f.genExpr(x.L)
		f.store(tmp)
		f.genExpr(x.R)
		if x.R.ty().IsRef() {
			tmpR := f.newSlot(true)
			f.store(tmpR)
			f.load(tmpR, "rcx")
			defer f.release(tmpR)
		} else {
			f.emit("mov rcx, rax")
		}
		f.load(tmp, "rax")
		defer f.release(tmp)
	}
	if lt.Kind == TFloat {
		f.genFloatBinary(x.Op)
		return
	}
	switch x.Op {
	case PLUS:
		if isStr {
			f.emit("mov rdi, rax")
			f.emit("mov rsi, rcx")
			f.rtcall("sable_str_concat")
			return
		}
		f.emit("add rax, rcx")
		f.emit("jo sable_overflow_trap")
	case MINUS:
		f.emit("sub rax, rcx")
		f.emit("jo sable_overflow_trap")
	case STAR:
		f.emit("imul rax, rcx")
		f.emit("jo sable_overflow_trap")
	case AMP:
		f.emit("and rax, rcx")
	case PIPE:
		f.emit("or rax, rcx")
	case CARET:
		f.emit("xor rax, rcx")
	case SHL:
		f.emit("shl rax, cl") // count is taken mod 64 (defined, documented)
	case SHR:
		f.emit("sar rax, cl") // arithmetic shift
	case SLASH, PERCENT:
		// inline checked division: /0 and MIN/-1 trap instead of faulting
		okL, doneL := f.newLabel(), f.newLabel()
		f.emit("test rcx, rcx")
		f.emit("jz sable_divzero_trap")
		f.emit("cmp rcx, -1")
		f.emit("jne %s", okL)
		if x.Op == SLASH {
			f.emit("neg rax")
			f.emit("jo sable_overflow_trap")
		} else {
			f.emit("xor eax, eax")
		}
		f.emit("jmp %s", doneL)
		f.label(okL)
		f.emit("cqo")
		f.emit("idiv rcx")
		if x.Op == PERCENT {
			f.emit("mov rax, rdx")
		}
		f.label(doneL)
	case EQ, NE, LT, LE, GT, GE:
		if isStr && (x.Op == EQ || x.Op == NE) {
			f.emit("mov rdi, rax")
			f.emit("mov rsi, rcx")
			f.rtcall("sable_str_eq")
			if x.Op == NE {
				f.emit("xor rax, 1")
			}
			return
		}
		cc := map[TokKind]string{EQ: "e", NE: "ne", LT: "l", LE: "le", GT: "g", GE: "ge"}[x.Op]
		if isStr { // ordering: sable_str_cmp returns -1, 0 or 1 (bytewise, then by length)
			f.emit("mov rdi, rax")
			f.emit("mov rsi, rcx")
			f.rtcall("sable_str_cmp")
			f.emit("cmp rax, 0")
			f.emit("set%s al", cc)
			f.emit("movzx eax, al")
			return
		}
		f.emit("cmp rax, rcx")
		f.emit("set%s al", cc)
		f.emit("movzx eax, al")
	}
}

func (f *fgen) genCall(x *Call) {
	if x.Variant != nil {
		f.genEnumLit(x.Variant, x.Args)
		return
	}
	if x.Builtin != "" {
		f.genBuiltin(x)
		return
	}
	if x.CalleeSym != nil { // indirect call through a function value
		done := f.passArgs(x.Args, 1)
		f.load(f.slots[x.CalleeSym], "rdi")
		if x.CalleeSym.Boxed {
			f.emit("mov rdi, QWORD PTR [rdi + %d]", objHeader)
		}
		f.emit("mov rax, QWORD PTR [rdi + %d]", objHeader)
		f.emit("call rax")
		done()
		return
	}
	if len(x.Args) > len(argRegs) {
		f.genCallStackArgs(x)
		return
	}
	done := f.passArgs(x.Args)
	f.emit("call %s", symName(x.Fn))
	done()
}

// genCallStackArgs calls a function with more than six parameters: the first six travel in registers, the rest are
// pushed (last first) so the callee finds argument 7 at [rbp+16]. All arguments are evaluated into rooted temporaries
// first, so a collection while evaluating a later argument cannot lose an earlier one.
func (f *fgen) genCallStackArgs(x *Call) {
	tmps := make([]slot, len(x.Args))
	for i, a := range x.Args {
		if f.isSimple(a) {
			continue
		}
		f.genExpr(a)
		tmps[i] = f.newSlot(a.ty().IsRef())
		f.store(tmps[i])
	}
	extra := len(x.Args) - len(argRegs)
	if extra%2 == 1 {
		f.emit("sub rsp, 8") // keep the stack 16-byte aligned at the call
	}
	for i := len(x.Args) - 1; i >= len(argRegs); i-- {
		if f.isSimple(x.Args[i]) {
			f.loadSimple(x.Args[i], "rax")
		} else {
			f.load(tmps[i], "rax")
		}
		f.emit("push rax")
	}
	for i := 0; i < len(argRegs); i++ {
		if f.isSimple(x.Args[i]) {
			f.loadSimple(x.Args[i], argRegs[i])
		} else {
			f.load(tmps[i], argRegs[i])
		}
	}
	f.emit("call %s", symName(x.Fn))
	f.emit("add rsp, %d", 8*(extra+extra%2))
	for i, a := range x.Args {
		if !f.isSimple(a) {
			f.release(tmps[i])
		}
	}
}

// passArgs evaluates arguments left to right into rooted temporaries, then
// loads the argument registers. Simple arguments are loaded last.
func (f *fgen) passArgs(args []Expr, base ...int) (done func()) {
	b0 := 0
	if len(base) > 0 {
		b0 = base[0]
	}
	// Common case: exactly one argument needs evaluation and the rest are loads. If it is not a GC pointer it goes
	// straight from rax to its register (no temporary, no store/reload). GC pointers keep the rooted temporary:
	// runtime functions take raw addresses in Int parameters, which are not roots, so the caller must keep the object alive.
	nonSimple := -1
	count := 0
	for i, a := range args {
		if !f.isSimple(a) {
			nonSimple = i
			count++
		}
	}
	if count == 1 && !args[nonSimple].ty().IsRef() {
		f.genExpr(args[nonSimple])
		for i, a := range args {
			if i != nonSimple {
				f.loadSimple(a, argRegs[i+b0])
			}
		}
		if argRegs[nonSimple+b0] != "rax" {
			f.emit("mov %s, rax", argRegs[nonSimple+b0])
		}
		return func() {}
	}
	tmps := make([]slot, len(args))
	for i, a := range args {
		if f.isSimple(a) {
			continue
		}
		f.genExpr(a)
		tmps[i] = f.newSlot(a.ty().IsRef())
		f.store(tmps[i])
	}
	for i, a := range args {
		if f.isSimple(a) {
			f.loadSimple(a, argRegs[i+b0])
		} else {
			f.load(tmps[i], argRegs[i+b0])
		}
	}
	return func() {
		for i, a := range args {
			if !f.isSimple(a) {
				f.release(tmps[i])
			}
		}
	}
}

func mapFlags(k, v Type) int {
	fl := 0
	if k.Kind == TString {
		fl |= 1
	} else if k.IsRef() {
		fl |= 4 // a struct, enum or array key: hashed and compared structurally
	}
	if v.IsRef() {
		fl |= 2
	}
	return fl
}

func (f *fgen) genMapLit(x *MapLit) {
	f.rtcall("sable_map_new")
	m := f.newSlot(true)
	f.store(m)
	kt, vt := x.T.kv()
	for i := range x.Keys {
		key := f.newSlot(kt.IsRef())
		f.genExpr(x.Keys[i])
		f.store(key)
		f.genExpr(x.Vals[i])
		f.emit("mov rdx, rax")
		f.load(m, "rdi")
		f.load(key, "rsi")
		f.emit("mov rcx, %d", mapFlags(kt, vt))
		f.rtcall("sable_map_set")
		f.release(key)
	}
	f.load(m, "rax")
	f.release(m)
}

func (f *fgen) genBuiltin(x *Call) {
	switch x.Builtin {
	case "float":
		f.genExpr(x.Args[0])
		f.emit("cvtsi2sd xmm0, rax")
		f.emit("movq rax, xmm0")
		return
	case "to_sized":
		f.genExpr(x.Args[0])
		f.sizedCheck(x.ty())
		return
	case "to_sized_wrap":
		f.genExpr(x.Args[0])
		f.sizedExtend(x.ty(), "rax")
		return
	case "sized_to_int":
		f.genExpr(x.Args[0])
		return
	case "sqrt":
		f.genExpr(x.Args[0])
		f.emit("movq xmm0, rax")
		f.emit("sqrtsd xmm0, xmm0")
		f.emit("movq rax, xmm0")
		return
	case "map_len", "map_has", "map_remove", "map_keys", "map_get_or":
		kt, vt := x.Args[0].ty().kv()
		done := f.passArgs(x.Args)
		if x.Builtin == "map_keys" {
			f.emit("mov rsi, %d", b2i(kt.IsRef()))
		}
		_ = vt
		f.rtcall("sable_" + x.Builtin)
		done()
		return
	}
	if _, ok := intrinsics[x.Builtin]; ok && x.Fn == nil {
		f.genIntrinsic(x)
		return
	}
	switch x.Builtin {
	case "print", "println":
		a := x.Args[0]
		f.genExpr(a)
		f.emit("mov rdi, rax")
		suffix := map[TyKind]string{TInt: "int", TFloat: "float", TBool: "bool", TString: "str"}[a.ty().Kind]
		nl := ""
		if x.Builtin == "println" {
			nl = "ln"
		}
		f.rtcall("sable_print" + nl + "_" + suffix)
		return
	}
	if x.Builtin == "len_arr" {
		done := f.passArgs(x.Args)
		f.rtcall("sable_arr_len")
		done()
		return
	}
	b := builtins[x.Builtin]
	done := f.passArgs(x.Args)
	if x.Builtin == "fail" {
		f.emit("xor esi, esi")
	}
	if x.Builtin == "push" {
		f.emit("mov rdx, %d", b2i(x.Args[1].ty().IsRef()))
	}
	f.rtcall(b.rt)
	done()
}

func (f *fgen) genStructLit(x *StructLit) {
	n := len(x.Decl.Fields)
	vals := make([]slot, n)
	var base slot
	if x.Base != nil { // `..base`: evaluate once, keep it rooted, copy the unlisted fields from it
		f.genExpr(x.Base)
		base = f.newSlot(true)
		f.store(base)
		listed := map[int]bool{}
		for _, fi := range x.Fields {
			if fl := x.Decl.field(fi.Name); fl != nil {
				listed[fl.Index] = true
			}
		}
		defer func() { f.release(base) }()
		for _, fl := range x.Decl.Fields {
			if !listed[fl.Index] {
				f.load(base, "rax")
				f.emit("mov rax, QWORD PTR [rax + %d]", objHeader+8*fl.Index)
				vals[fl.Index] = f.newSlot(fl.Ty.IsRef())
				f.store(vals[fl.Index])
			}
		}
	}
	// Evaluate in source order into rooted temps (evaluation may allocate).
	for _, fi := range x.Fields {
		fl := x.Decl.field(fi.Name)
		if fl == nil {
			continue
		}
		f.genExpr(fi.Value)
		vals[fl.Index] = f.newSlot(fl.Ty.IsRef())
		f.store(vals[fl.Index])
	}
	var mask uint64
	for _, fl := range x.Decl.Fields {
		if fl.Ty.IsRef() {
			mask |= 1 << uint(fl.Index)
		}
	}
	f.emit("mov rdi, %d", n)
	f.emit("movabs rsi, %d", int64(mask))
	f.rtcall("sable_alloc_struct")
	for _, fl := range x.Decl.Fields {
		f.load(vals[fl.Index], "rcx")
		f.emit("mov QWORD PTR [rax + %d], rcx", objHeader+8*fl.Index)
	}
	for _, fl := range x.Decl.Fields {
		f.release(vals[fl.Index])
	}
}

// genEnumLit builds an enum value: field 0 is the tag, payload follows.
func (f *fgen) genEnumLit(v *Variant, args []Expr) {
	n := 1 + len(args)
	vals := make([]slot, len(args))
	var mask uint64
	for i, a := range args {
		f.genExpr(a)
		vals[i] = f.newSlot(a.ty().IsRef())
		f.store(vals[i])
		if v.Tys[i].IsRef() {
			mask |= 1 << uint(i+1)
		}
	}
	f.emit("mov rdi, %d", n)
	f.emit("movabs rsi, %d", int64(mask))
	f.rtcall("sable_alloc_struct")
	f.emit("mov QWORD PTR [rax + %d], %d", objHeader, v.Tag)
	for i := range args {
		f.load(vals[i], "rcx")
		f.emit("mov QWORD PTR [rax + %d], rcx", objHeader+8*(i+1))
		f.release(vals[i])
	}
}

func (f *fgen) genIf(s *IfStmt, value bool) {
	blk := func(b *Block) {
		if value {
			f.genValueBlock(b)
		} else {
			f.genBlock(b)
		}
	}
	els := func() {
		if e, ok := s.Else.(*IfStmt); ok && value {
			f.genIf(e, true)
		} else if b, ok := s.Else.(*Block); ok && value {
			f.genValueBlock(b)
		} else {
			f.genStmt(s.Else)
		}
	}
	elseL, endL := f.newLabel(), f.newLabel()
	if s.BindName == "" && s.Cond.ty().Kind == TBool {
		f.genCond(s.Cond, elseL, false) // fused compare-and-branch
		blk(s.Then)
		if s.Else != nil {
			f.emit("jmp %s", endL)
		}
		f.label(elseL)
		if s.Else != nil {
			els()
			f.label(endL)
		}
		return
	}
	f.genExpr(s.Cond)
	isRes := s.Cond.ty().Kind == TResult
	var res slot
	if isRes {
		res = f.newSlot(true)
		f.store(res)
		f.emit("cmp QWORD PTR [rax + %d], 0", objHeader)
		f.emit("je %s", elseL)
		if s.BindSym != nil {
			f.load(res, "rcx")
			f.emit("mov rax, QWORD PTR [rcx + %d]", objHeader+8)
			f.store(f.slotFor(s.BindSym))
		}
	} else {
		f.emit("test rax, rax")
		f.emit("jz %s", elseL)
		if s.BindSym != nil {
			f.unboxIfScalar(s.Cond.ty())
			f.store(f.slotFor(s.BindSym))
		}
	}
	blk(s.Then)
	if s.Else != nil {
		f.emit("jmp %s", endL)
	}
	f.label(elseL)
	if s.Else != nil {
		if s.ElseSym != nil && isRes {
			f.load(res, "rcx")
			f.emit("mov rax, QWORD PTR [rcx + %d]", objHeader+16)
			f.store(f.slotFor(s.ElseSym))
		}
		els()
		f.label(endL)
	}
}

// genValueBlock generates a branch block whose last expression is its value (left in rax).
func (f *fgen) genValueBlock(b *Block) {
	n := len(b.Stmts)
	mark := len(f.defers)
	for i, st := range b.Stmts {
		if i == n-1 {
			if es, ok := st.(*ExprStmt); ok {
				f.genExpr(es.X)
				f.endScope(mark, es.X.ty().IsRef())
				return
			}
		}
		f.genStmt(st)
	}
	f.endScope(mark, false)
}

func (f *fgen) genMatch(s *MatchStmt, value bool) {
	end := f.newLabel()
	f.genExpr(s.X)
	xt := s.X.ty()
	scrut := f.newSlot(xt.IsRef())
	f.store(scrut)
	for _, a := range s.Arms {
		next := f.newLabel()
		switch {
		case len(a.Lits) > 0:
			body := f.newLabel()
			for _, l := range a.Lits {
				f.load(scrut, "rax")
				if sl, ok := l.(*StringLit); ok {
					f.emit("mov rdi, rax")
					f.emit("lea rsi, [rip + %s]", f.g.strLabel(sl.Val))
					f.rtcall("sable_str_eq")
					f.emit("test rax, rax")
					f.emit("jnz %s", body)
				} else {
					v, _ := f.immOf(l)
					if il, ok := l.(*IntLit); ok {
						v = il.Val
					}
					f.emit("mov rcx, %d", v)
					f.emit("cmp rax, rcx")
					f.emit("je %s", body)
				}
			}
			f.emit("jmp %s", next)
			f.label(body)
		case !a.Wildcard:
			f.load(scrut, "rax")
			f.emit("mov rax, QWORD PTR [rax + %d]", objHeader)
			f.emit("cmp rax, %d", a.V.Tag)
			f.emit("jne %s", next)
			for i, ap := range a.Args {
				f.genPatField(scrut, objHeader+8*(i+1), ap, a.V.Tys[i], next)
			}
		}
		if a.Guard != nil {
			f.genCond(a.Guard, next, false)
		}
		if value {
			f.genValueBlock(a.Body)
		} else {
			f.genBlock(a.Body)
		}
		f.emit("jmp %s", end)
		f.label(next)
	}
	f.label(end)
	f.release(scrut)
}

// genPatField matches the field at byte offset off of the object in slot src against p,
// jumping to fail when it does not match and binding names as it goes.
func (f *fgen) genPatField(src slot, off int, p *Pat, ty Type, fail string) {
	if p.Wildcard {
		return
	}
	f.load(src, "rcx")
	f.emit("mov rax, QWORD PTR [rcx + %d]", off)
	if p.Sym != nil {
		f.store(f.slotFor(p.Sym))
		return
	}
	tmp := f.newSlot(ty.IsRef())
	f.store(tmp)
	f.genPat(tmp, p, fail)
	f.release(tmp)
}

// genPat matches the value in slot against a literal or variant pattern.
func (f *fgen) genPat(val slot, p *Pat, fail string) {
	f.load(val, "rax")
	if p.Lit != nil {
		if sl, ok := p.Lit.(*StringLit); ok {
			f.emit("mov rdi, rax")
			f.emit("lea rsi, [rip + %s]", f.g.strLabel(sl.Val))
			f.rtcall("sable_str_eq")
			f.emit("test rax, rax")
			f.emit("jz %s", fail)
			return
		}
		v, _ := f.immOf(p.Lit)
		if il, ok := p.Lit.(*IntLit); ok {
			v = il.Val
		}
		f.emit("mov rcx, %d", v)
		f.emit("cmp rax, rcx")
		f.emit("jne %s", fail)
		return
	}
	f.emit("mov rax, QWORD PTR [rax + %d]", objHeader)
	f.emit("cmp rax, %d", p.V.Tag)
	f.emit("jne %s", fail)
	for i, sp := range p.Subs {
		f.genPatField(val, objHeader+8*(i+1), sp, p.V.Tys[i], fail)
	}
}

func b2i(b bool) int {
	if b {
		return 1
	}
	return 0
}

func (f *fgen) genArrayLit(x *ArrayLit) {
	f.rtcall("sable_arr_new")
	arr := f.newSlot(true)
	f.store(arr)
	for _, e := range x.Elems {
		f.genExpr(e)
		f.emit("mov rsi, rax")
		f.emit("mov rdx, %d", b2i(e.ty().IsRef()))
		f.load(arr, "rdi")
		f.rtcall("sable_arr_push")
	}
	f.load(arr, "rax")
	f.release(arr)
}

func (f *fgen) genFor(s *ForStmt) {
	top, cont, end := f.newLabel(), f.newLabel(), f.newLabel()
	if s.Hi != nil {
		v := f.slotFor(s.Sym)
		hi := f.newSlot(false)
		f.genExpr(s.Lo)
		f.store(v)
		f.genExpr(s.Hi)
		f.store(hi)
		f.label(top)
		f.load(v, "rax")
		f.emit("cmp rax, %s", f.mem(hi))
		f.emit("jge %s", end)
		f.loops = append(f.loops, loopLabels{cont, end, len(f.defers)})
		f.genBlock(s.Body)
		f.loops = f.loops[:len(f.loops)-1]
		f.label(cont)
		f.load(v, "rax")
		f.emit("add rax, 1")
		f.store(v)
		f.emit("jmp %s", top)
		f.label(end)
		return
	}
	arr := f.newSlot(true)
	idx := f.newSlot(false)
	f.genExpr(s.Iter)
	f.store(arr)
	f.emit("mov %s, 0", f.mem(idx))
	f.label(top)
	f.load(arr, "rdi")
	f.rtcall("sable_arr_len")
	f.emit("cmp %s, rax", f.mem(idx))
	f.emit("jge %s", end)
	f.load(arr, "rdi")
	f.load(idx, "rsi")
	f.rtcall("sable_arr_get")
	f.store(f.slotFor(s.Sym))
	if s.IdxSym != nil {
		f.load(idx, "rax")
		f.store(f.slotFor(s.IdxSym))
	}
	f.loops = append(f.loops, loopLabels{cont, end, len(f.defers)})
	f.genBlock(s.Body)
	f.loops = f.loops[:len(f.loops)-1]
	f.label(cont)
	f.load(idx, "rax")
	f.emit("add rax, 1")
	f.store(idx)
	f.emit("jmp %s", top)
	f.label(end)
	f.release(arr)
}

// peephole removes `mov rax, X` directly after `mov X, rax` (value already in
// rax). Labels sit on their own lines, so a jump target never sits between.
func peephole(text string) string {
	lines := strings.Split(text, "\n")
	out := lines[:0:0]
	for _, ln := range lines {
		if n := len(out); n > 0 && strings.HasPrefix(ln, "\tmov rax, ") && strings.HasPrefix(out[n-1], "\tmov ") {
			prev := strings.TrimPrefix(out[n-1], "\tmov ")
			if prev == strings.TrimPrefix(ln, "\tmov rax, ")+", rax" {
				continue
			}
		}
		if n := len(out); n > 0 && strings.HasSuffix(ln, ":") && !strings.HasPrefix(ln, "\t") && out[n-1] == "\tjmp "+strings.TrimSuffix(ln, ":") {
			out = out[:n-1] // a jump to the very next label does nothing
		}
		out = append(out, ln)
	}
	return strings.Join(out, "\n")
}

// genIntrinsic emits the few instructions behind a runtime-only intrinsic.
func (f *fgen) genIntrinsic(x *Call) {
	if len(x.Args) > 0 {
		done := f.passArgs(x.Args)
		defer done()
	}
	switch x.Builtin {
	case "peek":
		f.emit("mov rax, QWORD PTR [rdi]")
	case "poke":
		f.emit("mov QWORD PTR [rdi], rsi")
	case "unsafe_cvt":
		f.emit("movq xmm0, rdi")
		f.emit("cvttsd2si rax, xmm0")
	case "fbits":
		f.emit("mov rax, rdi")
	case "wmul":
		f.emit("mov rax, rdi")
		f.emit("imul rax, rsi")
	case "peek8":
		f.emit("movzx eax, BYTE PTR [rdi]")
	case "poke8":
		f.emit("mov BYTE PTR [rdi], sil")
	case "sys": // (n, a1..a5): Linux x86-64 syscall ABI
		f.emit("mov rax, rdi")
		f.emit("mov rdi, rsi")
		f.emit("mov rsi, rdx")
		f.emit("mov rdx, rcx")
		f.emit("mov r10, r8")
		f.emit("mov r8, r9")
		f.emit("syscall")
	case "mmap_anon":
		f.emit("mov rsi, rdi")
		f.emit("xor edi, edi")
		f.emit("mov edx, 3")
		f.emit("mov r10d, 34")
		f.emit("mov r8, -1")
		f.emit("xor r9d, r9d")
		f.emit("mov eax, 9")
		f.emit("syscall")
	case "state_addr":
		f.emit("lea rax, [rip + sable_rt_state]")
	case "call_main":
		f.emit("call sable_fn_main")
	case "str_addr", "to_str":
		f.emit("mov rax, rdi")
	}
}

var symRe = regexp.MustCompile(`sable_[A-Za-z0-9_]+`)

// emitReachable writes only functions reachable from the entry points (dead-function
// elimination): smaller binaries and less code to attack or audit.
func (g *gen) emitReachable() {
	text := map[string]string{}
	for _, ft := range g.funcs {
		text[ft.sym] = ft.text
	}
	seen := map[string]bool{}
	var visit func(sym string)
	visit = func(sym string) {
		if seen[sym] {
			return
		}
		t, ok := text[sym]
		if !ok {
			return
		}
		seen[sym] = true
		for _, m := range symRe.FindAllString(t, -1) {
			visit(m)
		}
	}
	// roots: process entry, the arithmetic trap stubs' targets, and main
	for _, root := range []string{"sable_start", "sable_fn_main", "sable_panic_overflow", "sable_panic_divzero", "sable_panic_range"} {
		visit(root)
	}
	for _, ft := range g.funcs { // keep source order for deterministic output
		if seen[ft.sym] {
			g.out.WriteString(ft.text)
		}
	}
}

// immOf reports whether e is a compile-time Int/Bool constant that fits a 32-bit immediate.
func (f *fgen) immOf(e Expr) (int64, bool) {
	var v int64
	switch x := e.(type) {
	case *IntLit:
		v = x.Val
	case *BoolLit:
		if x.Val {
			v = 1
		}
	case *Ident:
		if x.Const == nil || x.Const.IsStr {
			return 0, false
		}
		v = x.Const.Val
	default:
		return 0, false
	}
	return v, v >= -1<<31 && v <= 1<<31-1
}

var invCC = map[string]string{"e": "ne", "ne": "e", "l": "ge", "ge": "l", "le": "g", "g": "le"}

// genCond jumps to target when e evaluates to jumpIf, otherwise falls through. Comparisons
// become cmp+jcc with no boolean materialised; && and || short-circuit into jumps.
func (f *fgen) genCond(e Expr, target string, jumpIf bool) {
	switch x := e.(type) {
	case *BoolLit:
		if x.Val == jumpIf {
			f.emit("jmp %s", target)
		}
		return
	case *Unary:
		if x.Op == BANG {
			f.genCond(x.X, target, !jumpIf)
			return
		}
	case *Binary:
		switch x.Op {
		case ANDAND:
			if !jumpIf {
				f.genCond(x.L, target, false)
				f.genCond(x.R, target, false)
			} else {
				skip := f.newLabel()
				f.genCond(x.L, skip, false)
				f.genCond(x.R, target, true)
				f.label(skip)
			}
			return
		case OROR:
			if jumpIf {
				f.genCond(x.L, target, true)
				f.genCond(x.R, target, true)
			} else {
				skip := f.newLabel()
				f.genCond(x.L, skip, true)
				f.genCond(x.R, target, false)
				f.label(skip)
			}
			return
		case EQ, NE, LT, LE, GT, GE:
			lt, rt := x.L.ty(), x.R.ty()
			if (lt.Kind == TInt || lt.Kind == TBool) && lt == rt {
				cc := map[TokKind]string{EQ: "e", NE: "ne", LT: "l", LE: "le", GT: "g", GE: "ge"}[x.Op]
				if imm, ok := f.immOf(x.R); ok {
					f.genExpr(x.L)
					f.emit("cmp rax, %d", imm)
				} else if f.isSimple(x.R) {
					f.genExpr(x.L)
					f.loadSimple(x.R, "rcx")
					f.emit("cmp rax, rcx")
				} else {
					tmp := f.newSlot(false)
					f.genExpr(x.L)
					f.store(tmp)
					f.genExpr(x.R)
					f.emit("mov rcx, rax")
					f.load(tmp, "rax")
					f.emit("cmp rax, rcx")
				}
				if !jumpIf {
					cc = invCC[cc]
				}
				f.emit("j%s %s", cc, target)
				return
			}
		}
	}
	f.genExpr(e)
	f.emit("test rax, rax")
	if jumpIf {
		f.emit("jnz %s", target)
	} else {
		f.emit("jz %s", target)
	}
}

// genFloatBinary: left operand in rax, right in rcx (both raw IEEE bits); result in rax.
func (f *fgen) genFloatBinary(op TokKind) {
	f.emit("movq xmm0, rax")
	f.emit("movq xmm1, rcx")
	switch op {
	case PLUS:
		f.emit("addsd xmm0, xmm1")
	case MINUS:
		f.emit("subsd xmm0, xmm1")
	case STAR:
		f.emit("mulsd xmm0, xmm1")
	case SLASH:
		f.emit("divsd xmm0, xmm1") // IEEE: x/0 = +-inf or NaN, never a trap
	default:
		// comparisons; unordered (NaN) compares false except !=
		switch op {
		case LT: // a < b  <=>  b above a
			f.emit("ucomisd xmm1, xmm0")
			f.emit("seta al")
		case LE:
			f.emit("ucomisd xmm1, xmm0")
			f.emit("setae al")
		case GT:
			f.emit("ucomisd xmm0, xmm1")
			f.emit("seta al")
		case GE:
			f.emit("ucomisd xmm0, xmm1")
			f.emit("setae al")
		case EQ:
			f.emit("ucomisd xmm0, xmm1")
			f.emit("sete al")
			f.emit("setnp cl")
			f.emit("and al, cl")
		case NE:
			f.emit("ucomisd xmm0, xmm1")
			f.emit("setne al")
			f.emit("setp cl")
			f.emit("or al, cl")
		}
		f.emit("movzx eax, al")
		return
	}
	f.emit("movq rax, xmm0")
}
