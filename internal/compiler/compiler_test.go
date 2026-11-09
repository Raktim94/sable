package compiler_test

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"testing"

	"github.com/raktim94/sable/internal/compiler"
)

const progDir = "../../tests/programs"
const errDir = "../../tests/errors"

func build(t *testing.T, path string) string {
	t.Helper()
	src, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	out := filepath.Join(t.TempDir(), "prog")
	ds, err := compiler.Build(path, string(src), out, "")
	if err != nil {
		t.Fatal(err)
	}
	if ds.HasErrors() {
		var b bytes.Buffer
		ds.WriteText(&b)
		t.Fatalf("unexpected compile errors:\n%s", b.String())
	}
	return out
}

func run(t *testing.T, exe string, env ...string) (stdout string, code int) {
	t.Helper()
	cmd := exec.Command(exe)
	cmd.Env = append(os.Environ(), env...)
	var out bytes.Buffer
	cmd.Stdout = &out
	err := cmd.Run()
	if ee, ok := err.(*exec.ExitError); ok {
		return out.String(), ee.ExitCode()
	} else if err != nil {
		t.Fatal(err)
	}
	return out.String(), 0
}

// TestPrograms compiles every program, checks stdout and exit code, and then
// re-runs it with the collector forced to run on EVERY allocation. Identical
// behaviour under GC stress is the primary evidence that roots are precise.
func TestPrograms(t *testing.T) {
	files, _ := filepath.Glob(filepath.Join(progDir, "*.sb"))
	if len(files) == 0 {
		t.Fatal("no test programs found")
	}
	for _, f := range files {
		name := strings.TrimSuffix(filepath.Base(f), ".sb")
		t.Run(name, func(t *testing.T) {
			want, _ := os.ReadFile(strings.TrimSuffix(f, ".sb") + ".out")
			wantCode := 0
			if b, err := os.ReadFile(strings.TrimSuffix(f, ".sb") + ".exit"); err == nil {
				wantCode, _ = strconv.Atoi(strings.TrimSpace(string(b)))
			}
			exe := build(t, f)
			got, code := run(t, exe)
			if got != string(want) || code != wantCode {
				t.Fatalf("normal run: exit=%d (want %d)\n--- got ---\n%s--- want ---\n%s", code, wantCode, got, want)
			}
			if name == "deep_list" {
				return // 300k allocations x full GC each is quadratic; covered by normal run
			}
			got, code = run(t, exe, "SABLE_GC_STRESS=1")
			if got != string(want) || code != wantCode {
				t.Fatalf("GC-stress run: exit=%d (want %d)\n--- got ---\n%s--- want ---\n%s", code, wantCode, got, want)
			}
		})
	}
}

var wantRe = regexp.MustCompile(`//\s*expect-error:\s*(E\d{4})`)

// TestErrors checks that each file under tests/errors produces exactly the
// diagnostic codes listed in `// expect-error: Exxxx` comments.
func TestErrors(t *testing.T) {
	files, _ := filepath.Glob(filepath.Join(errDir, "*.sb"))
	if len(files) == 0 {
		t.Fatal("no error tests found")
	}
	for _, f := range files {
		t.Run(filepath.Base(f), func(t *testing.T) {
			src, _ := os.ReadFile(f)
			var want []string
			for _, m := range wantRe.FindAllStringSubmatch(string(src), -1) {
				want = append(want, m[1])
			}
			_, ds := compiler.Frontend(f, string(src))
			var got []string
			for _, d := range ds.List {
				got = append(got, d.Code)
				if d.File == "" || d.Start.Line == 0 || d.Message == "" || d.Category == "" {
					t.Errorf("incomplete diagnostic: %+v", d)
				}
			}
			if strings.Join(got, ",") != strings.Join(want, ",") {
				var b bytes.Buffer
				ds.WriteText(&b)
				t.Fatalf("codes: got %v want %v\n%s", got, want, b.String())
			}
		})
	}
}

func TestDeterministicOutput(t *testing.T) {
	src, _ := os.ReadFile(filepath.Join(progDir, "structs_list.sb"))
	a, _ := compiler.EmitAsm("x", string(src))
	b, _ := compiler.EmitAsm("x", string(src))
	if a != b || a == "" {
		t.Fatal("assembly output is not deterministic")
	}
}
