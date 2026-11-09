package compiler_test

import (
	"bytes"
	"fmt"
	"math/rand"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"testing"

	"github.com/raktim94/sable/internal/compiler"
)

// Second differential test: random sequences of array / string / map operations (and plenty of garbage) run natively,
// including under GC stress, against a Go reference model. It exercises the runtime (allocator, collector, strings,
// arrays, hash maps) rather than the arithmetic code generator.

type dmodel struct {
	arrs [3][]int64
	strs [3]string
	m0   map[string]int64
	m1   map[int64]int64
	out  strings.Builder
}

type dgen struct {
	r    *rand.Rand
	m    *dmodel
	src  strings.Builder
	code int // 101 after a modelled panic
}

func (g *dgen) w(format string, a ...any) { fmt.Fprintf(&g.src, "    "+format+"\n", a...) }

func (g *dgen) word() string {
	n := 1 + g.r.Intn(4)
	b := make([]byte, n)
	for i := range b {
		b[i] = byte('a' + g.r.Intn(4))
	}
	return string(b)
}

func (g *dgen) stepK(k int) {
	m := g.m
	switch k {
	case 0, 1, 2:
		i, v := g.r.Intn(3), int64(g.r.Intn(100)-20)
		g.w("A%d.push(%d)", i, v)
		m.arrs[i] = append(m.arrs[i], v)
	case 3:
		i, n := g.r.Intn(3), 1+g.r.Intn(40)
		g.w("for j in 0..%d {\n        A%d.push(j * 3)\n    }", n, i)
		for j := 0; j < n; j++ {
			m.arrs[i] = append(m.arrs[i], int64(j*3))
		}
	case 4:
		i, idx, v := g.r.Intn(3), g.r.Intn(1000), int64(g.r.Intn(50))
		g.w("if len(A%d) > 0 {\n        A%d[%d %% len(A%d)] = %d\n    }", i, i, idx, i, v)
		if n := len(m.arrs[i]); n > 0 {
			m.arrs[i][idx%n] = v
		}
	case 5:
		i, idx := g.r.Intn(3), g.r.Intn(1000)
		g.w("if len(A%d) > 0 {\n        println(A%d[%d %% len(A%d)])\n    }", i, i, idx, i)
		if n := len(m.arrs[i]); n > 0 {
			fmt.Fprintln(&m.out, m.arrs[i][idx%n])
		}
	case 6:
		i := g.r.Intn(3)
		g.w("println(len(A%d))", i)
		fmt.Fprintln(&m.out, len(m.arrs[i]))
	case 7:
		i, w := g.r.Intn(3), g.word()
		g.w("S%d = S%d + %q", i, i, w)
		m.strs[i] += w
	case 8:
		i, j := g.r.Intn(3), g.r.Intn(3)
		g.w("S%d = S%d + S%d", i, i, j)
		if len(m.strs[i])+len(m.strs[j]) < 5000 {
			m.strs[i] += m.strs[j]
		} else {
			g.w("S%d = %q", i, "")
			m.strs[i] = ""
		}
	case 9:
		i, j := g.r.Intn(3), g.r.Intn(3)
		g.w("if len(S%d) >= 3 {\n        S%d = substr(S%d, 1, len(S%d) - 2)\n    }", j, i, j, j)
		if len(m.strs[j]) >= 3 {
			m.strs[i] = m.strs[j][1 : len(m.strs[j])-1]
		}
	case 10:
		i := g.r.Intn(3)
		g.w("println(S%d)", i)
		fmt.Fprintln(&m.out, m.strs[i])
	case 11:
		i, w := g.r.Intn(3), g.word()
		g.w("println(index_of(S%d, %q))", i, w)
		fmt.Fprintln(&m.out, strings.Index(m.strs[i], w))
	case 12:
		i, w := g.r.Intn(3), g.word()
		g.w("println(starts_with(S%d, %q))", i, w)
		fmt.Fprintln(&m.out, strings.HasPrefix(m.strs[i], w))
	case 13:
		i, j := g.r.Intn(3), g.r.Intn(3)
		g.w("println(S%d == S%d)", i, j)
		fmt.Fprintln(&m.out, m.strs[i] == m.strs[j])
	case 14:
		key, v := "k"+g.word(), int64(g.r.Intn(100))
		g.w("M0[%q] = %d", key, v)
		m.m0[key] = v
	case 15:
		key := "k" + g.word()
		g.w("println(get_or(M0, %q, -1))", key)
		if v, ok := m.m0[key]; ok {
			fmt.Fprintln(&m.out, v)
		} else {
			fmt.Fprintln(&m.out, -1)
		}
	case 16:
		key := "k" + g.word()
		g.w("remove(M0, %q)", key)
		delete(m.m0, key)
	case 17:
		key, v := int64(g.r.Intn(60)), int64(g.r.Intn(100))
		g.w("M1[%d] = %d", key, v)
		m.m1[key] = v
	case 18:
		key := int64(g.r.Intn(60))
		g.w("remove(M1, %d)", key)
		delete(m.m1, key)
	case 19:
		g.w("println(len(M0) * 1000 + len(M1))")
		fmt.Fprintln(&m.out, len(m.m0)*1000+len(m.m1))
	case 20: // order-insensitive checks over keys(): sums and a sorted listing
		g.w("{\n        var t = 0\n        for k in keys(M1) {\n            t += k * 7 + M1[k]\n        }\n        println(t)\n    }")
		var t int64
		for k, v := range m.m1 {
			t += k*7 + v
		}
		fmt.Fprintln(&m.out, t)
		g.w("{\n        let ks = keys(M0)\n        var tot = 0\n        for k in ks {\n            tot += len(k) + M0[k]\n        }\n        println(tot)\n    }")
		var tot int64
		keys := make([]string, 0, len(m.m0))
		for k, v := range m.m0 {
			tot += int64(len(k)) + v
			keys = append(keys, k)
		}
		sort.Strings(keys)
		fmt.Fprintln(&m.out, tot)
	default: // garbage: temporary strings, arrays and a throwaway map; the printed value is always 20 + 2
		g.w("{\n        let junk: [String] = []\n        for j in 0..30 {\n            junk.push(S0 + str(j) + S1)\n        }\n        let jm: {Int: String} = {}\n        for j in 0..20 {\n            jm[j] = junk[j]\n        }\n        println(len(jm) + len(junk[29]) - len(S0) - len(S1))\n    }")
		fmt.Fprintln(&m.out, 22)
	}
}

func dataProgram(seed int64) (string, string) {
	g := &dgen{r: rand.New(rand.NewSource(seed)), m: &dmodel{m0: map[string]int64{}, m1: map[int64]int64{}}}
	g.src.WriteString("fn main() {\n    let A0: [Int] = []\n    let A1: [Int] = []\n    let A2: [Int] = []\n    var S0 = \"\"\n    var S1 = \"x\"\n    var S2 = \"yz\"\n    let M0: {String: Int} = {}\n    let M1: {Int: Int} = {}\n")
	g.m.strs = [3]string{"", "x", "yz"}
	n := 25 + g.r.Intn(60)
	for i := 0; i < n; i++ {
		g.stepK(g.r.Intn(22))
	}
	g.w("println(len(A0) + len(A1) + len(A2))")
	fmt.Fprintln(&g.m.out, len(g.m.arrs[0])+len(g.m.arrs[1])+len(g.m.arrs[2]))
	g.src.WriteString("}\n")
	return g.src.String(), g.m.out.String()
}

func TestRandomDataStructuresAgainstModel(t *testing.T) {
	n := 120
	if testing.Short() {
		n = 20
	}
	if v, err := strconv.Atoi(os.Getenv("SABLE_RANDOM_N")); err == nil && v > 0 {
		n = v
	}
	dir := t.TempDir()
	for seed := int64(1); seed <= int64(n); seed++ {
		src, want := dataProgram(seed)
		path := filepath.Join(dir, fmt.Sprintf("d%d.sb", seed))
		os.WriteFile(path, []byte(src), 0o644)
		modes := []string{"plain"}
		if seed%2 == 0 {
			modes = append(modes, "stress")
		}
		for _, mode := range modes {
			exe := filepath.Join(dir, fmt.Sprintf("d%d_%s", seed, mode))
			ds, err := compiler.BuildOpts(path, src, exe, "", compiler.Options{})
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
			var out, errb bytes.Buffer
			cmd.Stdout, cmd.Stderr = &out, &errb
			err = cmd.Run()
			if err != nil || out.String() != want {
				t.Fatalf("seed %d (%s): err=%v stderr=%q\n--- got ---\n%s--- want ---\n%s--- program ---\n%s", seed, mode, err, errb.String(), out.String(), want, src)
			}
		}
	}
}
