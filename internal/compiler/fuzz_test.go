package compiler_test

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/raktim94/sable/internal/compiler"
)

// FuzzFrontend: arbitrary bytes must never panic or hang the lexer, parser, checker or
// code generator, and anything that checks cleanly must assemble.
//
//	go test ./internal/compiler -run xxx -fuzz FuzzFrontend -fuzztime 60s
func FuzzFrontend(f *testing.F) {
	for _, dir := range []string{progDir, errDir, "../../examples"} {
		files, _ := filepath.Glob(filepath.Join(dir, "*.sb"))
		for _, p := range files {
			b, _ := os.ReadFile(p)
			f.Add(string(b))
		}
	}
	f.Add("fn main() { let x = \"${1 +\" }")
	f.Add("fn f<T>(x: T) -> [T] { [x] }\nfn main() { f(f(1)) }")
	f.Add("enum O<T> { S(T)\n N }\nfn g<T>(o: O<T>) -> T { match o { S(v) => { return v } N => { return g(o) } } }\nfn main() { g(S(1)) }")
	f.Add("fn a(f: fn(Int) -> Int) -> Int = f(1)\nfn main() { a(a) }")
	f.Add("struct A { var a: A? }\nfn main() { let a = A { a: none } }")
	f.Fuzz(func(t *testing.T, src string) {
		if len(src) > 20000 {
			return
		}
		done := make(chan struct{})
		go func() {
			defer close(done)
			asm, ds := compiler.EmitAsm("fuzz.sb", src)
			if !ds.HasErrors() {
				if _, err := compiler.BuildELF(asm); err != nil {
					t.Errorf("checked program failed to assemble: %v", err)
				}
			}
		}()
		select {
		case <-done:
		case <-time.After(10 * time.Second):
			t.Fatal("front end hung")
		}
	})
}
