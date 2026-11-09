package format

import (
	"github.com/raktim94/sable/internal/compiler"
	"os"
	"path/filepath"
	"testing"
)

func TestFormatBasics(t *testing.T) {
	in := "fn main() {\n\n\n  let x = 1   \n\tif x > 0 {\nprintln(x)\n    }\n}\n\n\n"
	want := "fn main() {\n    let x = 1\n    if x > 0 {\n        println(x)\n    }\n}\n"
	if got := Source(in); got != want {
		t.Fatalf("got:\n%s\nwant:\n%s", got, want)
	}
}

func TestIdempotentOnRepo(t *testing.T) {
	var files []string
	for _, pat := range []string{"../../tests/programs/*.sb", "../../examples/*.sb", "../compiler/std/*.sb", "../compiler/rt/*.sb"} {
		m, _ := filepath.Glob(pat)
		files = append(files, m...)
	}
	if len(files) == 0 {
		t.Fatal("no files found")
	}
	for _, f := range files {
		b, _ := os.ReadFile(f)
		once := Source(string(b))
		if twice := Source(once); twice != once {
			t.Errorf("%s: formatter is not idempotent", f)
		}
	}
}

// Formatting must never change what a program compiles to.
func TestFormatPreservesMeaning(t *testing.T) {
	files, _ := filepath.Glob("../../tests/programs/*.sb")
	more, _ := filepath.Glob("../../examples/*.sb")
	files = append(files, more...)
	for _, f := range files {
		b, _ := os.ReadFile(f)
		a1, ds1 := compiler.EmitAsm(f, string(b))
		a2, ds2 := compiler.EmitAsm(f, Source(string(b)))
		if ds1.HasErrors() != ds2.HasErrors() || a1 != a2 {
			t.Errorf("%s: formatted program compiles differently", f)
		}
	}
}

func TestRawStringsAndCharsUntouched(t *testing.T) {
	in := "fn main() {\nlet a = `x\n   keep   this\n\n  { and this\n`\nlet q = '\"'\nlet b = '}'\nprintln(a)\n}\n"
	want := "fn main() {\n    let a = `x\n   keep   this\n\n  { and this\n`\n    let q = '\"'\n    let b = '}'\n    println(a)\n}\n"
	if got := Source(in); got != want {
		t.Fatalf("got:\n%q\nwant:\n%q", got, want)
	}
	if again := Source(want); again != want {
		t.Fatalf("not idempotent:\n%q", again)
	}
}
