package main

import (
	"bytes"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"time"

	"github.com/raktim94/sable/internal/compiler"
	"github.com/raktim94/sable/internal/format"
)

// sbFiles expands paths (files or directories, recursively) into .sb files; no paths means ".".
func sbFiles(paths []string, suffix string) ([]string, error) {
	if len(paths) == 0 {
		paths = []string{"."}
	}
	var out []string
	for _, p := range paths {
		st, err := os.Stat(p)
		if err != nil {
			return nil, err
		}
		if !st.IsDir() {
			out = append(out, p)
			continue
		}
		err = filepath.WalkDir(p, func(path string, d fs.DirEntry, err error) error {
			if err != nil {
				return err
			}
			if d.IsDir() && path != p && (strings.HasPrefix(d.Name(), ".") || d.Name() == "node_modules") {
				return filepath.SkipDir
			}
			if !d.IsDir() && strings.HasSuffix(path, suffix) {
				out = append(out, path)
			}
			return nil
		})
		if err != nil {
			return nil, err
		}
	}
	sort.Strings(out)
	return out, nil
}

func cmdFmt(args []string) int {
	check := false
	var paths []string
	for _, a := range args {
		if a == "--check" {
			check = true
		} else {
			paths = append(paths, a)
		}
	}
	files, err := sbFiles(paths, ".sb")
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 2
	}
	changed := 0
	for _, f := range files {
		b, err := os.ReadFile(f)
		if err != nil {
			fmt.Fprintln(os.Stderr, err)
			return 2
		}
		out := format.Source(string(b))
		if out == string(b) {
			continue
		}
		changed++
		if check {
			fmt.Println(f)
			continue
		}
		if err := os.WriteFile(f, []byte(out), 0o644); err != nil {
			fmt.Fprintln(os.Stderr, err)
			return 2
		}
		fmt.Println("formatted", f)
	}
	if check && changed > 0 {
		fmt.Fprintf(os.Stderr, "%d file(s) need formatting (run `sable fmt`)\n", changed)
		return 1
	}
	return 0
}

var testFnRe = regexp.MustCompile(`(?m)^fn (test_[A-Za-z0-9_]*)\(\)(\s*->\s*Unit!)?`)

// cmdTest builds each *_test.sb file once with a generated main that runs the test selected by
// the SABLE_TEST environment variable, then runs every test in its own process.
func cmdTest(args []string) int {
	verbose := false
	var paths []string
	for _, a := range args {
		if a == "-v" {
			verbose = true
		} else {
			paths = append(paths, a)
		}
	}
	files, err := sbFiles(paths, "_test.sb")
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 2
	}
	dir, _ := os.MkdirTemp("", "sable-test-")
	defer os.RemoveAll(dir)
	passed, failed, nfiles := 0, 0, 0
	start := time.Now()
	for _, f := range files {
		if !strings.HasSuffix(f, "_test.sb") {
			continue
		}
		b, err := os.ReadFile(f)
		if err != nil {
			fmt.Fprintln(os.Stderr, err)
			return 2
		}
		ms := testFnRe.FindAllStringSubmatch(string(b), -1)
		if len(ms) == 0 {
			continue
		}
		nfiles++
		var sb strings.Builder
		sb.Write(b)
		sb.WriteString("\n\nfn main() -> Unit! {\n    match env(\"SABLE_TEST\") {\n")
		for _, m := range ms {
			if m[2] != "" {
				fmt.Fprintf(&sb, "        %q => { %s()? }\n", m[1], m[1])
			} else {
				fmt.Fprintf(&sb, "        %q => { %s() }\n", m[1], m[1])
			}
		}
		sb.WriteString("        _ => { return fail(\"unknown test\") }\n    }\n}\n")
		bin := filepath.Join(dir, fmt.Sprintf("t%d", nfiles))
		ds, err := compiler.BuildOpts(f, sb.String(), bin, "", compiler.Options{Debug: true})
		if err != nil {
			fmt.Fprintln(os.Stderr, err)
			return 3
		}
		if ds.HasErrors() {
			ds.WriteText(os.Stderr)
			fmt.Printf("FAIL  %s (does not compile)\n", f)
			failed++
			continue
		}
		for _, m := range ms {
			c := exec.Command(bin)
			c.Env = append(os.Environ(), "SABLE_TEST="+m[1])
			var buf bytes.Buffer
			c.Stdout, c.Stderr = &buf, &buf
			t0 := time.Now()
			runErr := c.Run()
			el := time.Since(t0).Round(time.Millisecond)
			if runErr == nil {
				passed++
				fmt.Printf("ok    %s %s (%v)\n", f, m[1], el)
				if verbose && buf.Len() > 0 {
					fmt.Print(indent(buf.String()))
				}
			} else {
				failed++
				fmt.Printf("FAIL  %s %s (%v)\n%s", f, m[1], el, indent(buf.String()))
			}
		}
	}
	if nfiles == 0 {
		fmt.Println("no tests found (functions named test_* in files named *_test.sb)")
		return 0
	}
	fmt.Printf("\n%d passed, %d failed in %v\n", passed, failed, time.Since(start).Round(time.Millisecond))
	if failed > 0 {
		return 1
	}
	return 0
}

func indent(s string) string {
	s = strings.TrimRight(s, "\n")
	if s == "" {
		return ""
	}
	return "      " + strings.ReplaceAll(s, "\n", "\n      ") + "\n"
}

const newMain = `// %[1]s: a small web service. Run it with:  sable run main.sb
import "std/serve"
import "app.sb"

fn main() {
    var port = 8080
    if is_int(env("PORT")) {
        port = parse_int(env("PORT"))
    }
    println("listening on http://127.0.0.1:${port}")
    serve(port, 1, handle)
}
`

const newApp = `// app.sb: the application logic, kept apart from main.sb so tests can import it.
import "std/http"

fn handle(req: String) -> String {
    match http_path(req) {
        "/" => http_text(200, "Hello from %[1]s!\n")
        "/health" => http_text(200, "ok\n")
        _ => http_text(404, "not found\n")
    }
}
`

const newTest = `import "std/test"
import "app.sb"

fn test_health_is_ok() {
    let resp = handle("GET /health HTTP/1.1\r\n\r\n")
    assert_true(starts_with(resp, "HTTP/1.1 200"), "health returns 200")
}

fn test_unknown_path_is_404() {
    let resp = handle("GET /nope HTTP/1.1\r\n\r\n")
    assert_true(starts_with(resp, "HTTP/1.1 404"), "unknown path returns 404")
}
`

func cmdNew(args []string) int {
	if len(args) != 1 || strings.ContainsAny(args[0], "/\\ ") {
		fmt.Fprintln(os.Stderr, "usage: sable new <name>")
		return 2
	}
	name := args[0]
	if _, err := os.Stat(name); err == nil {
		fmt.Fprintf(os.Stderr, "%s already exists\n", name)
		return 1
	}
	if err := os.MkdirAll(name, 0o755); err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	files := map[string]string{
		"main.sb":     fmt.Sprintf(newMain, name),
		"app.sb":      fmt.Sprintf(newApp, name),
		"app_test.sb": newTest,
		".gitignore":  "/" + name + "\n",
	}
	for f, c := range files {
		if err := os.WriteFile(filepath.Join(name, f), []byte(c), 0o644); err != nil {
			fmt.Fprintln(os.Stderr, err)
			return 1
		}
	}
	fmt.Printf("created %s/\n  cd %s && sable test && sable run main.sb\n", name, name)
	return 0
}
