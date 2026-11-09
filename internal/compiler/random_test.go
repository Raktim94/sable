package compiler_test

import (
	"bytes"
	"fmt"
	"math"
	"math/rand"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/raktim94/sable/internal/compiler"
)

// Differential testing of the whole compiler: random programs over Int variables, arithmetic, comparisons, if/else,
// for loops, if-expressions and function calls are run natively and evaluated by an independent reference interpreter
// written in Go. Output and exit status (101 for overflow / division by zero) must match exactly.

type rexpr interface {
	src() string
	eval(*renv) int64
}

type rbool interface {
	src() string
	eval(*renv) bool
}

type renv struct {
	vars  [6]int64
	loops []int64
	out   strings.Builder
	funcs []*rfunc
}

type rpanic struct{}

type rlit struct{ v int64 }
type rvar struct{ i int }
type rloopvar struct{ depth int }
type rbin struct {
	op   string
	l, r rexpr
}
type rneg struct{ x rexpr }
type rcall struct {
	f    int
	a, b rexpr
}
type rifx struct {
	c    rbool
	a, b rexpr
}
type rcmp struct {
	op   string
	l, r rexpr
}
type rlogic struct {
	op   string
	l, r rbool
}
type rnot struct{ x rbool }

type rfunc struct {
	body rexpr // over params a, b stored as loops[0], loops[1] of a fresh env frame
}
type rparam struct{ i int }

func (e rlit) src() string {
	if e.v < 0 {
		return fmt.Sprintf("(%d)", e.v)
	}
	return fmt.Sprint(e.v)
}
func (e rlit) eval(*renv) int64 { return e.v }
func (e rvar) src() string      { return fmt.Sprintf("v%d", e.i) }
func (e rvar) eval(env *renv) int64 {
	return env.vars[e.i]
}
func (e rloopvar) src() string          { return fmt.Sprintf("k%d", e.depth) }
func (e rloopvar) eval(env *renv) int64 { return env.loops[e.depth] }
func (e rparam) src() string            { return []string{"a", "b"}[e.i] }
func (e rparam) eval(env *renv) int64   { return env.loops[e.i] }
func (e rneg) src() string              { return "(-" + e.x.src() + ")" }
func (e rneg) eval(env *renv) int64 {
	v := e.x.eval(env)
	if v == math.MinInt64 {
		panic(rpanic{})
	}
	return -v
}
func (e rbin) src() string { return "(" + e.l.src() + " " + e.op + " " + e.r.src() + ")" }
func (e rbin) eval(env *renv) int64 {
	a := e.l.eval(env)
	b := e.r.eval(env)
	switch e.op {
	case "+":
		c := a + b
		if (c > a) != (b > 0) {
			panic(rpanic{})
		}
		return c
	case "-":
		c := a - b
		if (c < a) != (b > 0) {
			panic(rpanic{})
		}
		return c
	case "*":
		if a == 0 || b == 0 {
			return 0
		}
		c := a * b
		if c/b != a || (a == -1 && b == math.MinInt64) || (b == -1 && a == math.MinInt64) {
			panic(rpanic{})
		}
		return c
	case "/":
		if b == 0 || (a == math.MinInt64 && b == -1) {
			panic(rpanic{})
		}
		return a / b
	case "%":
		if b == 0 {
			panic(rpanic{})
		}
		if b == -1 {
			return 0
		}
		return a % b
	case "&":
		return a & b
	case "|":
		return a | b
	case "^":
		return a ^ b
	}
	panic("bad op " + e.op)
}
func (e rcall) src() string { return fmt.Sprintf("f%d(%s, %s)", e.f, e.a.src(), e.b.src()) }
func (e rcall) eval(env *renv) int64 {
	a := e.a.eval(env)
	b := e.b.eval(env)
	saved := env.loops
	env.loops = []int64{a, b}
	defer func() { env.loops = saved }()
	return env.funcs[e.f].body.eval(env)
}
func (e rifx) src() string {
	return "(if " + e.c.src() + " { " + e.a.src() + " } else { " + e.b.src() + " })"
}
func (e rifx) eval(env *renv) int64 {
	if e.c.eval(env) {
		return e.a.eval(env)
	}
	return e.b.eval(env)
}
func (e rcmp) src() string { return "(" + e.l.src() + " " + e.op + " " + e.r.src() + ")" }
func (e rcmp) eval(env *renv) bool {
	a, b := e.l.eval(env), e.r.eval(env)
	switch e.op {
	case "<":
		return a < b
	case "<=":
		return a <= b
	case ">":
		return a > b
	case ">=":
		return a >= b
	case "==":
		return a == b
	}
	return a != b
}
func (e rlogic) src() string { return "(" + e.l.src() + " " + e.op + " " + e.r.src() + ")" }
func (e rlogic) eval(env *renv) bool {
	if e.op == "&&" {
		return e.l.eval(env) && e.r.eval(env)
	}
	return e.l.eval(env) || e.r.eval(env)
}
func (e rnot) src() string         { return "(!" + e.x.src() + ")" }
func (e rnot) eval(env *renv) bool { return !e.x.eval(env) }

type rstmt interface {
	src(indent string) string
	exec(*renv)
}
type rassign struct {
	v  int
	op string // "=", "+=", ...
	e  rexpr
}
type rprint struct{ e rexpr }
type rif struct {
	c         rbool
	then, els []rstmt
}
type rfor struct {
	n    int
	d    int // nesting depth: the loop variable is k<d>
	body []rstmt
}

func (s rassign) src(in string) string { return fmt.Sprintf("%sv%d %s %s\n", in, s.v, s.op, s.e.src()) }
func (s rassign) exec(env *renv) {
	switch s.op {
	case "=":
		env.vars[s.v] = s.e.eval(env)
	default:
		env.vars[s.v] = rbin{string(s.op[0]), rvar{s.v}, s.e}.eval(env)
	}
}
func (s rprint) src(in string) string { return fmt.Sprintf("%sprintln(%s)\n", in, s.e.src()) }
func (s rprint) exec(env *renv)       { fmt.Fprintln(&env.out, s.e.eval(env)) }
func srcBlock(b []rstmt, in string) string {
	var sb strings.Builder
	for _, s := range b {
		sb.WriteString(s.src(in + "    "))
	}
	return sb.String()
}
func (s rif) src(in string) string {
	r := fmt.Sprintf("%sif %s {\n%s%s}", in, s.c.src(), srcBlock(s.then, in), in)
	if s.els != nil {
		r += fmt.Sprintf(" else {\n%s%s}", srcBlock(s.els, in), in)
	}
	return r + "\n"
}
func (s rif) exec(env *renv) {
	if s.c.eval(env) {
		for _, x := range s.then {
			x.exec(env)
		}
	} else {
		for _, x := range s.els {
			x.exec(env)
		}
	}
}
func (s rfor) src(in string) string {
	return fmt.Sprintf("%sfor k%d in 0..%d {\n%s%s}\n", in, s.d, s.n, srcBlock(s.body, in), in)
}
func (s rfor) exec(env *renv) {
	for i := 0; i < s.n; i++ {
		env.loops = append(env.loops, int64(i))
		for _, x := range s.body {
			x.exec(env)
		}
		env.loops = env.loops[:len(env.loops)-1]
	}
}

type gen struct {
	r     *rand.Rand
	depth int // loop nesting (loop variable names are k<depth>)
	nfn   int
}

func (g *gen) lit() int64 {
	switch g.r.Intn(8) {
	case 0:
		return math.MaxInt64 - int64(g.r.Intn(4))
	case 1:
		return int64(g.r.Intn(1<<20)) << uint(g.r.Intn(40))
	case 2:
		return -int64(g.r.Intn(1 << 30))
	}
	return int64(g.r.Intn(21) - 10)
}

func (g *gen) expr(d int, inFn bool) rexpr {
	if d <= 0 || g.r.Intn(4) == 0 {
		switch g.r.Intn(4) {
		case 0:
			return rlit{g.lit()}
		case 1:
			if inFn {
				return rparam{g.r.Intn(2)}
			}
			if g.depth > 0 {
				return rloopvar{g.r.Intn(g.depth)}
			}
			fallthrough
		default:
			if inFn {
				return rparam{g.r.Intn(2)}
			}
			return rvar{g.r.Intn(6)}
		}
	}
	switch g.r.Intn(9) {
	case 0:
		return rneg{g.expr(d-1, inFn)}
	case 1:
		if !inFn && g.nfn > 0 {
			return rcall{g.r.Intn(g.nfn), g.expr(d-1, inFn), g.expr(d-1, inFn)}
		}
		fallthrough
	case 2:
		return rifx{g.cond(d-1, inFn), g.expr(d-1, inFn), g.expr(d-1, inFn)}
	}
	ops := []string{"+", "-", "*", "/", "%", "&", "|", "^"}
	return rbin{ops[g.r.Intn(len(ops))], g.expr(d-1, inFn), g.expr(d-1, inFn)}
}

func (g *gen) cond(d int, inFn bool) rbool {
	if d > 0 && g.r.Intn(4) == 0 {
		switch g.r.Intn(3) {
		case 0:
			return rnot{g.cond(d-1, inFn)}
		case 1:
			return rlogic{"&&", g.cond(d-1, inFn), g.cond(d-1, inFn)}
		}
		return rlogic{"||", g.cond(d-1, inFn), g.cond(d-1, inFn)}
	}
	ops := []string{"<", "<=", ">", ">=", "==", "!="}
	return rcmp{ops[g.r.Intn(len(ops))], g.expr(d-1, inFn), g.expr(d-1, inFn)}
}

func (g *gen) block(d, n int) []rstmt {
	var out []rstmt
	for i := 0; i < n; i++ {
		switch k := g.r.Intn(10); {
		case k < 4:
			out = append(out, rassign{g.r.Intn(6), "=", g.expr(3, false)})
		case k < 6:
			ops := []string{"+=", "-=", "*=", "/=", "%="}
			out = append(out, rassign{g.r.Intn(6), ops[g.r.Intn(len(ops))], g.expr(2, false)})
		case k < 7:
			out = append(out, rprint{g.expr(3, false)})
		case k < 9 && d > 0:
			s := rif{c: g.cond(2, false), then: g.block(d-1, 1+g.r.Intn(3))}
			if g.r.Intn(2) == 0 {
				s.els = g.block(d-1, 1+g.r.Intn(3))
			}
			out = append(out, s)
		case d > 0 && g.depth < 2:
			n := 1 + g.r.Intn(4)
			g.depth++
			out = append(out, rfor{n, g.depth - 1, g.block(d-1, 1+g.r.Intn(3))})
			g.depth--
		default:
			out = append(out, rprint{rvar{g.r.Intn(6)}})
		}
	}
	return out
}

func genProgram(seed int64) (string, string, int) {
	g := &gen{r: rand.New(rand.NewSource(seed))}
	env := &renv{}
	var sb strings.Builder
	nf := 1 + g.r.Intn(3)
	for i := 0; i < nf; i++ {
		body := g.expr(3, true)
		env.funcs = append(env.funcs, &rfunc{body})
		fmt.Fprintf(&sb, "fn f%d(a: Int, b: Int) -> Int = %s\n\n", i, body.src())
	}
	g.nfn = nf
	sb.WriteString("fn main() {\n")
	for i := 0; i < 6; i++ {
		v := g.lit()
		env.vars[i] = v
		fmt.Fprintf(&sb, "    var v%d = %s\n", i, rlit{v}.src())
	}
	stmts := g.block(2, 6+g.r.Intn(8))
	sb.WriteString(srcBlock(stmts, ""))
	for i := 0; i < 6; i++ {
		fmt.Fprintf(&sb, "    println(v%d)\n", i)
	}
	sb.WriteString("}\n")
	code := 0
	func() {
		defer func() {
			if r := recover(); r != nil {
				if _, ok := r.(rpanic); !ok {
					panic(r)
				}
				code = 101
			}
		}()
		for _, s := range stmts {
			s.exec(env)
		}
		for i := 0; i < 6; i++ {
			fmt.Fprintln(&env.out, env.vars[i])
		}
	}()
	return sb.String(), env.out.String(), code
}

func TestRandomProgramsAgainstReference(t *testing.T) {
	n := 250
	if testing.Short() {
		n = 40
	}
	if v, err := strconv.Atoi(os.Getenv("SABLE_RANDOM_N")); err == nil && v > 0 {
		n = v // e.g. SABLE_RANDOM_N=5000 for a long soak
	}
	first := int64(1)
	if v, err := strconv.Atoi(os.Getenv("SABLE_RANDOM_FIRST")); err == nil && v > 0 {
		first = int64(v)
	}
	dir := t.TempDir()
	panics := 0
	for seed := first; seed < first+int64(n); seed++ {
		src, wantOut, wantCode := genProgram(seed)
		if wantCode != 0 {
			panics++
		}
		path := filepath.Join(dir, fmt.Sprintf("r%d.sb", seed))
		os.WriteFile(path, []byte(src), 0o644)
		for _, mode := range []string{"plain", "stress", "debug"} {
			if mode != "plain" && seed%5 != 0 {
				continue
			}
			exe := filepath.Join(dir, fmt.Sprintf("r%d_%s", seed, mode))
			ds, err := compiler.BuildOpts(path, src, exe, "", compiler.Options{Debug: mode == "debug"})
			if err != nil || ds.HasErrors() {
				var b bytes.Buffer
				if ds != nil {
					ds.WriteText(&b)
				}
				t.Fatalf("seed %d: does not compile: %v\n%s\n%s", seed, err, b.String(), src)
			}
			cmd := exec.Command(exe)
			if mode == "stress" {
				cmd.Env = append(os.Environ(), "SABLE_GC_STRESS=1")
			}
			var out bytes.Buffer
			cmd.Stdout = &out
			code := 0
			if err := cmd.Run(); err != nil {
				ee, ok := err.(*exec.ExitError)
				if !ok {
					t.Fatal(err)
				}
				code = ee.ExitCode()
			}
			if code != wantCode || out.String() != wantOut {
				t.Fatalf("seed %d (%s): exit %d want %d\n--- got ---\n%s--- want ---\n%s--- program ---\n%s", seed, mode, code, wantCode, out.String(), wantOut, src)
			}
		}
	}
	t.Logf("%d programs agreed with the reference interpreter (%d ended in a panic)", n, panics)
}
