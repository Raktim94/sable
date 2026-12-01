package compiler

// A small x86-64 assembler and ELF64 writer: the part of the toolchain that replaces
// gcc/as/ld (ADR 0005). It understands exactly the Intel-syntax subset the code
// generator emits and fails loudly on anything else, so a code generator change
// that needs a new instruction form cannot silently produce wrong code.

import (
	"encoding/binary"
	"fmt"
	"math"
	"sort"
	"strconv"
	"strings"
)

type regInfo struct {
	num  int
	size int // bytes: 8, 4 or 1
}

var regTable = func() map[string]regInfo {
	m := map[string]regInfo{}
	r64 := []string{"rax", "rcx", "rdx", "rbx", "rsp", "rbp", "rsi", "rdi"}
	r32 := []string{"eax", "ecx", "edx", "ebx", "esp", "ebp", "esi", "edi"}
	r8 := []string{"al", "cl", "dl", "bl", "spl", "bpl", "sil", "dil"}
	for i := 0; i < 8; i++ {
		m[r64[i]] = regInfo{i, 8}
		m[r32[i]] = regInfo{i, 4}
		m[r8[i]] = regInfo{i, 1}
	}
	for i := 0; i < 16; i++ {
		m[fmt.Sprintf("xmm%d", i)] = regInfo{i, 16}
	}
	for i := 8; i < 16; i++ {
		m[fmt.Sprintf("r%d", i)] = regInfo{i, 8}
		m[fmt.Sprintf("r%dd", i)] = regInfo{i, 4}
		m[fmt.Sprintf("r%db", i)] = regInfo{i, 1}
	}
	return m
}()

type operand struct {
	kind  byte // 'r' register, 'i' immediate, 'm' memory, 'l' label
	reg   regInfo
	imm   int64
	label string
	// memory
	base   int // register number, or -1 for rip
	rip    bool
	disp   int64
	msize  int // 8, 4, 1 or 0 if unspecified
	mlabel string
}

type fixup struct {
	sec     int // section containing the field
	off     int // offset of the 4-byte field
	instEnd int // offset just past the instruction
	label   string
	addend  int64
}

const (
	secText = iota
	secRodata
	secBss
	nSecs
)

type labelDef struct{ sec, off int }

type assembler struct {
	data   [nSecs][]byte
	bssLen int
	cur    int
	labels map[string]labelDef
	fixups []fixup
	line   int
	err    error
}

func (a *assembler) fail(format string, args ...any) {
	if a.err == nil {
		a.err = fmt.Errorf("asm line %d: %s", a.line, fmt.Sprintf(format, args...))
	}
}

func (a *assembler) emit(b ...byte) { a.data[a.cur] = append(a.data[a.cur], b...) }
func (a *assembler) pos() int {
	if a.cur == secBss {
		return a.bssLen
	}
	return len(a.data[a.cur])
}

// ---- operand parsing ----

func (a *assembler) parseOperand(s string) operand {
	s = strings.TrimSpace(s)
	size := 0
	for _, p := range []struct {
		prefix string
		size   int
	}{{"QWORD PTR ", 8}, {"DWORD PTR ", 4}, {"BYTE PTR ", 1}} {
		if strings.HasPrefix(s, p.prefix) {
			size = p.size
			s = strings.TrimSpace(strings.TrimPrefix(s, p.prefix))
		}
	}
	if strings.HasPrefix(s, "[") && strings.HasSuffix(s, "]") {
		return a.parseMem(s[1:len(s)-1], size)
	}
	if r, ok := regTable[s]; ok {
		return operand{kind: 'r', reg: r}
	}
	if v, err := strconv.ParseInt(s, 0, 64); err == nil {
		return operand{kind: 'i', imm: v}
	}
	if s == "" {
		a.fail("empty operand")
	}
	return operand{kind: 'l', label: s}
}

// parseMem handles [reg], [reg + n], [reg - n], [reg + (a - b)], [rip + label + n].
func (a *assembler) parseMem(expr string, size int) operand {
	toks := tokenize(expr)
	m := operand{kind: 'm', msize: size, base: -2}
	sign := int64(1)
	var walk func(ts []string) int64
	// walk evaluates a sum of terms and returns its numeric value; registers and labels are recorded in m.
	walk = func(ts []string) int64 {
		var total int64
		sign := int64(1)
		for i := 0; i < len(ts); i++ {
			t := ts[i]
			switch {
			case t == "+":
				sign = 1
			case t == "-":
				sign = -1
			case t == "(":
				depth, j := 1, i+1
				for ; j < len(ts) && depth > 0; j++ {
					if ts[j] == "(" {
						depth++
					} else if ts[j] == ")" {
						depth--
					}
				}
				total += sign * walk(ts[i+1:j-1])
				i = j - 1
				sign = 1
			default:
				if v, err := strconv.ParseInt(t, 0, 64); err == nil {
					total += sign * v
				} else if t == "rip" {
					m.rip = true
				} else if r, ok := regTable[t]; ok && r.size == 8 {
					m.base = r.num
				} else {
					m.mlabel = t
				}
				sign = 1
			}
		}
		return total
	}
	_ = sign
	m.disp = walk(toks)
	if !m.rip && m.base == -2 {
		a.fail("memory operand without base: [%s]", expr)
	}
	return m
}

func tokenize(s string) []string {
	var out []string
	i := 0
	for i < len(s) {
		c := s[i]
		switch {
		case c == ' ':
			i++
		case c == '+' || c == '-' || c == '(' || c == ')':
			out = append(out, string(c))
			i++
		default:
			j := i
			for j < len(s) && s[j] != ' ' && s[j] != '+' && s[j] != '-' && s[j] != '(' && s[j] != ')' {
				j++
			}
			out = append(out, s[i:j])
			i = j
		}
	}
	return out
}

// ---- encoding helpers ----

func fitsI8(v int64) bool  { return v >= -128 && v <= 127 }
func fitsI32(v int64) bool { return v >= -1<<31 && v <= 1<<31-1 }

func (a *assembler) rex(w bool, reg, base int, force bool) {
	b := byte(0x40)
	if w {
		b |= 8
	}
	if reg >= 8 {
		b |= 4
	}
	if base >= 8 {
		b |= 1
	}
	if b != 0x40 || force {
		a.emit(b)
	}
}

func is8Needing(r regInfo) bool { return r.size == 1 && r.num >= 4 && r.num < 8 }

// emitRM emits [REX] opcode modrm [sib] [disp] for (reg field, r/m operand). trailing is the
// number of immediate bytes that follow, needed for rip-relative fixups.
func (a *assembler) emitRM(w bool, op []byte, regField int, rm operand, force bool, trailing int) {
	switch rm.kind {
	case 'r':
		a.rex(w, regField, rm.reg.num, force || is8Needing(rm.reg))
		a.emit(op...)
		a.emit(0xC0 | byte(regField&7)<<3 | byte(rm.reg.num&7))
	case 'm':
		baseNum := 0
		if !rm.rip {
			baseNum = rm.base
		}
		a.rex(w, regField, baseNum, force)
		a.emit(op...)
		reg := byte(regField&7) << 3
		if rm.rip {
			a.emit(reg | 5)
			off := a.pos()
			a.emit(0, 0, 0, 0)
			if rm.mlabel != "" {
				a.fixups = append(a.fixups, fixup{sec: a.cur, off: off, instEnd: off + 4 + trailing, label: rm.mlabel, addend: rm.disp})
			} else {
				binary.LittleEndian.PutUint32(a.data[a.cur][off:], uint32(rm.disp&0xffffffff))
			}
			return
		}
		if rm.mlabel != "" {
			a.fail("label in non-rip memory operand")
		}
		low := rm.base & 7
		mod := byte(0x80)
		switch {
		case rm.disp == 0 && low != 5:
			mod = 0x00
		case fitsI8(rm.disp):
			mod = 0x40
		}
		a.emit(mod | reg | byte(low))
		if low == 4 {
			a.emit(0x24)
		}
		switch mod {
		case 0x40:
			a.emit(byte(rm.disp & 0xff))
		case 0x80:
			var b [4]byte
			binary.LittleEndian.PutUint32(b[:], uint32(rm.disp&0xffffffff))
			a.emit(b[:]...)
		}
	default:
		a.fail("expected register or memory operand")
	}
}

func (a *assembler) imm32(v int64) {
	if v < math.MinInt32 || v > math.MaxUint32 {
		a.fail("immediate out of 32-bit range")
		return
	}
	var b [4]byte
	binary.LittleEndian.PutUint32(b[:], uint32(v&0xffffffff))
	a.emit(b[:]...)
}

var arithBase = map[string]struct {
	base  byte
	digit int
}{"add": {0x00, 0}, "or": {0x08, 1}, "and": {0x20, 4}, "sub": {0x28, 5}, "xor": {0x30, 6}, "cmp": {0x38, 7}}

var ccCodes = map[string]byte{"a": 7, "ae": 3, "p": 0xA, "np": 0xB, "o": 0, "e": 4, "z": 4, "ne": 5, "nz": 5, "l": 0xC, "ge": 0xD, "le": 0xE, "g": 0xF}

func (a *assembler) relFixup(label string) {
	off := a.pos()
	a.emit(0, 0, 0, 0)
	a.fixups = append(a.fixups, fixup{sec: a.cur, off: off, instEnd: off + 4, label: label})
}

// ---- instruction encoding ----

func (a *assembler) instr(mn string, ops []operand) {
	need := func(n int) bool {
		if len(ops) != n {
			a.fail("%s expects %d operand(s), got %d", mn, n, len(ops))
			return false
		}
		return true
	}
	switch mn {
	case "ret":
		a.emit(0xC3)
	case "leave":
		a.emit(0xC9)
	case "syscall":
		a.emit(0x0F, 0x05)
	case "ud2":
		a.emit(0x0F, 0x0B)
	case "cqo":
		a.emit(0x48, 0x99)
	case "push":
		if need(1) && ops[0].kind == 'r' && ops[0].reg.num < 8 {
			a.emit(0x50 + byte(ops[0].reg.num))
		}
	case "call", "jmp":
		if !need(1) {
			return
		}
		if mn == "call" && ops[0].kind == 'r' && ops[0].reg.size == 8 { // call r64
			a.emitRM(false, []byte{0xFF}, 2, ops[0], false, 0)
			return
		}
		if ops[0].kind != 'l' {
			a.fail("%s needs a label", mn)
			return
		}
		if mn == "call" {
			a.emit(0xE8)
		} else {
			a.emit(0xE9)
		}
		a.relFixup(ops[0].label)
	case "mov", "movabs":
		if need(2) {
			a.mov(mn == "movabs", ops[0], ops[1])
		}
	case "movzx":
		if need(2) && ops[0].kind == 'r' && ops[0].reg.size == 4 {
			force := ops[1].kind == 'r' && is8Needing(ops[1].reg)
			a.emitRM(false, []byte{0x0F, 0xB6}, ops[0].reg.num, ops[1], force, 0)
		} else {
			a.fail("unsupported movzx")
		}
	case "lea":
		if need(2) && ops[0].kind == 'r' && ops[1].kind == 'm' {
			a.emitRM(true, []byte{0x8D}, ops[0].reg.num, ops[1], false, 0)
		} else {
			a.fail("unsupported lea")
		}
	case "test":
		if need(2) && ops[0].kind == 'r' && ops[1].kind == 'r' {
			a.emitRM(true, []byte{0x85}, ops[1].reg.num, ops[0], false, 0)
		} else {
			a.fail("unsupported test")
		}
	case "imul":
		if need(2) && ops[0].kind == 'r' {
			a.emitRM(true, []byte{0x0F, 0xAF}, ops[0].reg.num, ops[1], false, 0)
		}
	case "neg", "idiv":
		if need(1) {
			digit := 3
			if mn == "idiv" {
				digit = 7
			}
			a.emitRM(true, []byte{0xF7}, digit, ops[0], false, 0)
		}
	case "shl", "sar", "shr":
		if need(2) && ops[1].kind == 'r' && ops[1].reg.size == 1 && ops[1].reg.num == 1 {
			digit := 4
			if mn == "sar" {
				digit = 7
			} else if mn == "shr" {
				digit = 5
			}
			a.emitRM(true, []byte{0xD3}, digit, ops[0], false, 0)
		} else {
			a.fail("%s only supports a CL count", mn)
		}
	case "add", "or", "and", "sub", "xor", "cmp":
		if need(2) {
			a.arith(mn, ops[0], ops[1])
		}
	case "movq":
		if need(2) {
			switch {
			case ops[0].kind == 'r' && ops[0].reg.size == 16 && ops[1].kind == 'r' && ops[1].reg.size == 8:
				a.emit(0x66)
				a.emitRM(true, []byte{0x0F, 0x6E}, ops[0].reg.num, ops[1], false, 0)
			case ops[0].kind == 'r' && ops[0].reg.size == 8 && ops[1].kind == 'r' && ops[1].reg.size == 16:
				a.emit(0x66)
				a.emitRM(true, []byte{0x0F, 0x7E}, ops[1].reg.num, ops[0], false, 0)
			default:
				a.fail("unsupported movq")
			}
		}
	case "addsd", "subsd", "mulsd", "divsd", "sqrtsd":
		if need(2) && ops[0].kind == 'r' && ops[1].kind == 'r' {
			op := map[string]byte{"addsd": 0x58, "subsd": 0x5C, "mulsd": 0x59, "divsd": 0x5E, "sqrtsd": 0x51}[mn]
			a.emit(0xF2)
			a.emitRM(false, []byte{0x0F, op}, ops[0].reg.num, ops[1], false, 0)
		}
	case "ucomisd":
		if need(2) && ops[0].kind == 'r' && ops[1].kind == 'r' {
			a.emit(0x66)
			a.emitRM(false, []byte{0x0F, 0x2E}, ops[0].reg.num, ops[1], false, 0)
		}
	case "cvtsi2sd":
		if need(2) && ops[0].kind == 'r' && ops[1].kind == 'r' {
			a.emit(0xF2)
			a.emitRM(true, []byte{0x0F, 0x2A}, ops[0].reg.num, ops[1], false, 0)
		}
	case "cvttsd2si":
		if need(2) && ops[0].kind == 'r' && ops[1].kind == 'r' {
			a.emit(0xF2)
			a.emitRM(true, []byte{0x0F, 0x2C}, ops[0].reg.num, ops[1], false, 0)
		}
	default:
		if strings.HasPrefix(mn, "set") {
			if cc, ok := ccCodes[mn[3:]]; ok && need(1) {
				a.emitRM(false, []byte{0x0F, 0x90 + cc}, 0, ops[0], false, 0)
				return
			}
		}
		if mn[0] == 'j' {
			if cc, ok := ccCodes[mn[1:]]; ok && need(1) && ops[0].kind == 'l' {
				a.emit(0x0F, 0x80+cc)
				a.relFixup(ops[0].label)
				return
			}
		}
		a.fail("unsupported instruction %q", mn)
	}
}

func (a *assembler) mov(abs bool, dst, src operand) {
	switch {
	case dst.kind == 'r' && src.kind == 'i':
		if dst.reg.size == 4 {
			a.rex(false, 0, dst.reg.num, false)
			a.emit(0xB8 + byte(dst.reg.num&7))
			a.imm32(src.imm)
		} else if !abs && fitsI32(src.imm) {
			a.emitRM(true, []byte{0xC7}, 0, dst, false, 4)
			a.imm32(src.imm)
		} else {
			a.rex(true, 0, dst.reg.num, false)
			a.emit(0xB8 + byte(dst.reg.num&7))
			var b [8]byte
			binary.LittleEndian.PutUint64(b[:], uint64(src.imm))
			a.emit(b[:]...)
		}
	case dst.kind == 'r' && src.kind == 'r':
		if dst.reg.size != src.reg.size {
			a.fail("mov between different register sizes")
			return
		}
		a.emitRM(dst.reg.size == 8, []byte{0x89}, src.reg.num, dst, false, 0)
	case dst.kind == 'r' && src.kind == 'm':
		if dst.reg.size != 8 {
			a.fail("only 64-bit register loads are supported")
			return
		}
		a.emitRM(true, []byte{0x8B}, dst.reg.num, src, false, 0)
	case dst.kind == 'm' && src.kind == 'r':
		if src.reg.size == 1 {
			a.emitRM(false, []byte{0x88}, src.reg.num, dst, is8Needing(src.reg), 0)
		} else {
			a.emitRM(src.reg.size == 8, []byte{0x89}, src.reg.num, dst, false, 0)
		}
	case dst.kind == 'm' && src.kind == 'i':
		if dst.msize != 8 {
			a.fail("mov [mem], imm needs QWORD PTR")
			return
		}
		a.emitRM(true, []byte{0xC7}, 0, dst, false, 4)
		a.imm32(src.imm)
	default:
		a.fail("unsupported mov operand combination")
	}
}

func (a *assembler) arith(mn string, dst, src operand) {
	f := arithBase[mn]
	switch {
	case src.kind == 'i':
		w := !(dst.kind == 'r' && dst.reg.size == 4)
		if fitsI8(src.imm) {
			a.emitRM(w, []byte{0x83}, f.digit, dst, false, 1)
			a.emit(byte(src.imm & 0xff))
		} else if fitsI32(src.imm) {
			a.emitRM(w, []byte{0x81}, f.digit, dst, false, 4)
			a.imm32(src.imm)
		} else {
			a.fail("immediate does not fit in 32 bits")
		}
	case src.kind == 'r' && (dst.kind == 'r' || dst.kind == 'm'): // r/m, r
		op := f.base + 1
		if src.reg.size == 1 {
			op = f.base // 8-bit form
		}
		a.emitRM(src.reg.size == 8, []byte{op}, src.reg.num, dst, is8Needing(src.reg), 0)
	case dst.kind == 'r' && src.kind == 'm': // r, r/m
		a.emitRM(dst.reg.size == 8, []byte{f.base + 3}, dst.reg.num, src, false, 0)
	default:
		a.fail("unsupported %s operands", mn)
	}
}

// ---- directives and driver ----

func splitOperands(s string) []string {
	var out []string
	depth, start := 0, 0
	for i := 0; i < len(s); i++ {
		switch s[i] {
		case '[', '(':
			depth++
		case ']', ')':
			depth--
		case ',':
			if depth == 0 {
				out = append(out, s[start:i])
				start = i + 1
			}
		}
	}
	return append(out, s[start:])
}

func (a *assembler) align(n int) {
	for a.pos()%n != 0 {
		if a.cur == secBss {
			a.bssLen++
		} else {
			a.emit(0)
		}
	}
}

func (a *assembler) directive(name, rest string) {
	switch name {
	case ".intel_syntax", ".globl":
	case ".text":
		a.cur = secText
	case ".bss":
		a.cur = secBss
	case ".section":
		switch strings.TrimSpace(strings.Split(rest, ",")[0]) {
		case ".rodata":
			a.cur = secRodata
		case ".text":
			a.cur = secText
		case ".bss":
			a.cur = secBss
		default:
			a.fail("unknown section %q", rest)
		}
	case ".balign":
		n, err := strconv.Atoi(strings.TrimSpace(rest))
		if err != nil || n <= 0 {
			a.fail("bad .balign")
			return
		}
		a.align(n)
	case ".zero":
		n, err := strconv.Atoi(strings.TrimSpace(rest))
		if err != nil {
			a.fail("bad .zero")
			return
		}
		if a.cur == secBss {
			a.bssLen += n
		} else {
			a.emit(make([]byte, n)...)
		}
	case ".quad":
		v, err := strconv.ParseInt(strings.TrimSpace(rest), 0, 64)
		if err != nil {
			a.fail("bad .quad (labels not supported)")
			return
		}
		var b [8]byte
		binary.LittleEndian.PutUint64(b[:], uint64(v))
		a.emit(b[:]...)
	case ".byte":
		for _, p := range strings.Split(rest, ",") {
			v, err := strconv.ParseInt(strings.TrimSpace(p), 0, 16)
			if err != nil || v < -128 || v > 255 {
				a.fail("bad .byte")
				return
			}
			a.emit(byte(v & 0xff))
		}
	case ".asciz":
		s, err := strconv.Unquote(strings.TrimSpace(rest))
		if err != nil {
			a.fail("bad .asciz: %v", err)
			return
		}
		a.emit([]byte(s)...)
		a.emit(0)
	default:
		a.fail("unsupported directive %s", name)
	}
}

// assemble translates the generated assembly text into section bytes and label addresses.
func assemble(src string) (*assembler, error) {
	a := &assembler{labels: map[string]labelDef{}}
	for i, raw := range strings.Split(src, "\n") {
		a.line = i + 1
		line := strings.TrimSpace(raw)
		if line == "" || a.err != nil {
			continue
		}
		if strings.HasSuffix(line, ":") && !strings.ContainsAny(line, " \t") {
			name := strings.TrimSuffix(line, ":")
			if _, dup := a.labels[name]; dup {
				a.fail("duplicate label %s", name)
			}
			a.labels[name] = labelDef{a.cur, a.pos()}
			continue
		}
		mn, rest := line, ""
		if k := strings.IndexAny(line, " \t"); k >= 0 {
			mn, rest = line[:k], strings.TrimSpace(line[k:])
		}
		if strings.HasPrefix(mn, ".") {
			a.directive(mn, rest)
			continue
		}
		var ops []operand
		if rest != "" {
			for _, p := range splitOperands(rest) {
				ops = append(ops, a.parseOperand(p))
			}
		}
		a.instr(mn, ops)
	}
	return a, a.err
}

// ---- linking: lay out sections and write an ELF64 static PIE ----

const pageSize = 4096

func alignUp(v, n int) int { return (v + n - 1) / n * n }

// BuildELF assembles src and returns a complete static x86-64 Linux executable.
func BuildELF(src string) ([]byte, error) {
	a, err := assemble(src)
	if err != nil {
		return nil, err
	}
	const hdrSize = 64 + 4*56
	textOff := hdrSize
	textEnd := textOff + len(a.data[secText])
	rodataOff := alignUp(textEnd, pageSize)
	rodataEnd := rodataOff + len(a.data[secRodata])
	bssAddr := alignUp(rodataEnd, pageSize)
	base := [nSecs]int{textOff, rodataOff, bssAddr}

	addr := func(l string) (int, error) {
		d, ok := a.labels[l]
		if !ok {
			return 0, fmt.Errorf("undefined symbol %q", l)
		}
		return base[d.sec] + d.off, nil
	}
	for _, f := range a.fixups {
		t, err := addr(f.label)
		if err != nil {
			return nil, err
		}
		rel := int64(t) + f.addend - int64(base[f.sec]+f.instEnd)
		if !fitsI32(rel) {
			return nil, fmt.Errorf("relocation to %s out of range", f.label)
		}
		binary.LittleEndian.PutUint32(a.data[f.sec][f.off:], uint32(rel&0xffffffff))
	}
	entry, err := addr("_start")
	if err != nil {
		return nil, err
	}

	out := make([]byte, rodataEnd)
	le := binary.LittleEndian
	copy(out, []byte{0x7f, 'E', 'L', 'F', 2, 1, 1, 0})
	le.PutUint16(out[16:], 3)    // ET_DYN: position independent, randomised by the kernel
	le.PutUint16(out[18:], 0x3e) // x86-64
	le.PutUint32(out[20:], 1)
	le.PutUint64(out[24:], uint64(entry))
	le.PutUint64(out[32:], 64) // program headers follow the ELF header
	le.PutUint16(out[52:], 64)
	le.PutUint16(out[54:], 56)
	le.PutUint16(out[56:], 4)
	le.PutUint16(out[58:], 64)
	ph := func(i int, typ, flags uint32, off, filesz, memsz, align int) {
		p := out[64+i*56:]
		le.PutUint32(p[0:], typ)
		le.PutUint32(p[4:], flags)
		le.PutUint64(p[8:], uint64(off))
		le.PutUint64(p[16:], uint64(off)) // vaddr == file offset
		le.PutUint64(p[24:], uint64(off))
		le.PutUint64(p[32:], uint64(filesz))
		le.PutUint64(p[40:], uint64(memsz))
		le.PutUint64(p[48:], uint64(align))
	}
	const pfX, pfW, pfR = 1, 2, 4
	ph(0, 1, pfR|pfX, 0, textEnd, textEnd, pageSize)                                   // headers + code
	ph(1, 1, pfR, rodataOff, len(a.data[secRodata]), len(a.data[secRodata]), pageSize) // constants
	ph(2, 1, pfR|pfW, bssAddr, 0, a.bssLen, pageSize)                                  // zero-initialised state
	ph(3, 0x6474e551, pfR|pfW, 0, 0, 0, 16)                                            // PT_GNU_STACK: non-executable
	copy(out[textOff:], a.data[secText])
	copy(out[rodataOff:], a.data[secRodata])
	return a.appendSections(out, base, textOff, rodataOff, bssAddr), nil
}

// appendSections adds section headers and a symbol table (not needed to run the program) so
// gdb, objdump, nm and perf can name functions. Appended after the loadable image.
func (a *assembler) appendSections(out []byte, base [nSecs]int, textOff, rodataOff, bssAddr int) []byte {
	le := binary.LittleEndian
	shstr := []byte{0}
	addStr := func(b *[]byte, s string) int { i := len(*b); *b = append(*b, s...); *b = append(*b, 0); return i }
	nText, nRo, nBss := addStr(&shstr, ".text"), addStr(&shstr, ".rodata"), addStr(&shstr, ".bss")
	nSym, nStr, nShs := addStr(&shstr, ".symtab"), addStr(&shstr, ".strtab"), addStr(&shstr, ".shstrtab")
	strtab := []byte{0}
	var syms []byte
	syms = append(syms, make([]byte, 24)...) // null symbol
	names := make([]string, 0, len(a.labels))
	for n := range a.labels {
		if !strings.HasPrefix(n, ".L") {
			names = append(names, n)
		}
	}
	sort.Strings(names)
	for _, n := range names {
		d := a.labels[n]
		var e [24]byte
		le.PutUint32(e[0:], uint32(addStr(&strtab, n)))
		info := byte(0x10) // GLOBAL NOTYPE
		if d.sec == secText && (strings.HasPrefix(n, "sable_") || n == "_start") {
			info = 0x12 // GLOBAL FUNC
		}
		e[4] = info
		le.PutUint16(e[6:], uint16(d.sec+1)) // section index: .text=1 .rodata=2 .bss=3
		le.PutUint64(e[8:], uint64(base[d.sec]+d.off))
		syms = append(syms, e[:]...)
	}
	align8 := func(b []byte) []byte {
		for len(b)%8 != 0 {
			b = append(b, 0)
		}
		return b
	}
	out = align8(out)
	symOff := len(out)
	out = append(out, syms...)
	strOff := len(out)
	out = append(out, strtab...)
	shsOff := len(out)
	out = append(out, shstr...)
	out = align8(out)
	shOff := len(out)
	sh := func(name int, typ uint32, flags uint64, addr, off, size int, link, info uint32, align, entsize int) {
		var h [64]byte
		le.PutUint32(h[0:], uint32(name))
		le.PutUint32(h[4:], typ)
		le.PutUint64(h[8:], flags)
		le.PutUint64(h[16:], uint64(addr))
		le.PutUint64(h[24:], uint64(off))
		le.PutUint64(h[32:], uint64(size))
		le.PutUint32(h[40:], link)
		le.PutUint32(h[44:], info)
		le.PutUint64(h[48:], uint64(align))
		le.PutUint64(h[56:], uint64(entsize))
		out = append(out, h[:]...)
	}
	sh(0, 0, 0, 0, 0, 0, 0, 0, 0, 0)
	sh(nText, 1, 6, base[secText], textOff, len(a.data[secText]), 0, 0, 16, 0)     // PROGBITS AX
	sh(nRo, 1, 2, base[secRodata], rodataOff, len(a.data[secRodata]), 0, 0, 16, 0) // PROGBITS A
	sh(nBss, 8, 3, bssAddr, bssAddr, a.bssLen, 0, 0, 4096, 0)                      // NOBITS WA
	sh(nSym, 2, 0, 0, symOff, len(syms), 5, 1, 8, 24)                              // SYMTAB, link=.strtab
	sh(nStr, 3, 0, 0, strOff, len(strtab), 0, 0, 1, 0)
	sh(nShs, 3, 0, 0, shsOff, len(shstr), 0, 0, 1, 0)
	le.PutUint64(out[40:], uint64(shOff)) // e_shoff
	le.PutUint16(out[60:], 7)             // e_shnum
	le.PutUint16(out[62:], 6)             // e_shstrndx
	return out
}

// symbolTable lists label addresses (for debugging tools and tests).
func (a *assembler) symbolTable() []string {
	var names []string
	for n := range a.labels {
		names = append(names, n)
	}
	sort.Strings(names)
	return names
}
