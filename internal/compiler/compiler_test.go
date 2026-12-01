package compiler_test

import (
	"bufio"
	"bytes"
	"compress/gzip"
	"debug/elf"
	"encoding/json"
	"fmt"
	"io"
	"math/rand"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/raktim94/sable/internal/compiler"
	"github.com/raktim94/sable/internal/format"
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

// TestHTTPServer runs the example HTTP server and talks to it over a real socket.
func TestHTTPServer(t *testing.T) {
	exe := build(t, "../../examples/http_server.sb")
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	port := ln.Addr().(*net.TCPAddr).Port
	ln.Close()
	cmd := exec.Command(exe)
	cmd.Env = append(os.Environ(), "PORT="+strconv.Itoa(port), "SABLE_MAX_REQUESTS=4", "SABLE_GC_STRESS=1")
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	defer cmd.Process.Kill()
	get := func(path string) (int, string) {
		var conn net.Conn
		for i := 0; i < 100; i++ {
			conn, err = net.Dial("tcp", "127.0.0.1:"+strconv.Itoa(port))
			if err == nil {
				break
			}
			time.Sleep(50 * time.Millisecond)
		}
		if err != nil {
			t.Fatal(err)
		}
		defer conn.Close()
		fmt.Fprintf(conn, "GET %s HTTP/1.1\r\nHost: x\r\n\r\n", path)
		b, _ := io.ReadAll(conn)
		resp := string(b)
		code, _ := strconv.Atoi(strings.Fields(resp)[1])
		return code, resp[strings.Index(resp, "\r\n\r\n")+4:]
	}
	for _, c := range []struct {
		path string
		code int
		body string
	}{
		{"/", 200, "hello from sable\n"},
		{"/fib/20", 200, "6765\n"},
		{"/fib/abc", 400, "n must be an integer 0..35\n"},
		{"/nope", 404, "not found\n"},
	} {
		code, body := get(c.path)
		if code != c.code || body != c.body {
			t.Errorf("GET %s = %d %q, want %d %q", c.path, code, body, c.code, c.body)
		}
	}
	cmd.Wait()
}

// TestHardenedBinary checks the produced executable is fully static (no dynamic loader,
// no shared libraries, so no LD_PRELOAD/loader attack surface) with a non-executable stack.
func TestHardenedBinary(t *testing.T) {
	exe := build(t, "../../examples/hello.sb")
	f, err := elf.Open(exe)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	sawStack := false
	for _, p := range f.Progs {
		switch p.Type {
		case elf.PT_INTERP, elf.PT_DYNAMIC:
			t.Errorf("binary is dynamically linked (%v)", p.Type)
		case elf.PT_GNU_STACK:
			sawStack = true
			if p.Flags&elf.PF_X != 0 {
				t.Errorf("executable stack")
			}
		}
	}
	if !sawStack {
		t.Errorf("missing PT_GNU_STACK: stack executability is unspecified")
	}
	if libs, _ := f.ImportedLibraries(); len(libs) != 0 {
		t.Errorf("links shared libraries: %v", libs)
	}
}

func buildOpts(t *testing.T, path string, o compiler.Options) string {
	t.Helper()
	src, _ := os.ReadFile(path)
	out := filepath.Join(t.TempDir(), "prog")
	ds, err := compiler.BuildOpts(path, string(src), out, "", o)
	if err != nil {
		t.Fatal(err)
	}
	if ds.HasErrors() {
		t.Fatal("compile errors")
	}
	return out
}

// TestDebugTrace checks that -g builds print an exact stack trace on panic.
func TestDebugTrace(t *testing.T) {
	exe := buildOpts(t, "../../tests/debug/trace_overflow.sb", compiler.Options{Debug: true})
	cmd := exec.Command(exe)
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	err := cmd.Run()
	ee, ok := err.(*exec.ExitError)
	if !ok || ee.ExitCode() != 101 {
		t.Fatalf("want exit 101, got %v", err)
	}
	want := "panic: integer overflow\n  at inner (trace_overflow.sb:3)\n  at middle (trace_overflow.sb:6)\n  at main (trace_overflow.sb:10)\n"
	if stderr.String() != want {
		t.Fatalf("trace mismatch\ngot:\n%s\nwant:\n%s", stderr.String(), want)
	}
}

// TestProgramsDebugBuild: debug instrumentation must not change behaviour.
func TestProgramsDebugBuild(t *testing.T) {
	files, _ := filepath.Glob(filepath.Join(progDir, "*.sb"))
	for _, f := range files {
		name := strings.TrimSuffix(filepath.Base(f), ".sb")
		t.Run(name, func(t *testing.T) {
			want, _ := os.ReadFile(strings.TrimSuffix(f, ".sb") + ".out")
			wantCode := 0
			if b, err := os.ReadFile(strings.TrimSuffix(f, ".sb") + ".exit"); err == nil {
				wantCode, _ = strconv.Atoi(strings.TrimSpace(string(b)))
			}
			got, code := run(t, buildOpts(t, f, compiler.Options{Debug: true}))
			if got != string(want) || code != wantCode {
				t.Fatalf("debug build differs: exit=%d want %d\n%s", code, wantCode, got)
			}
		})
	}
}

// TestSSG runs the static site generator and inspects the files it wrote.
func TestSSG(t *testing.T) {
	exe := build(t, "../../examples/ssg_site.sb")
	out := t.TempDir()
	cmd := exec.Command(exe)
	cmd.Env = append(os.Environ(), "OUT="+out+"/site", "SABLE_GC_STRESS=1")
	if b, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("%v\n%s", err, b)
	}
	read := func(p string) string {
		b, err := os.ReadFile(filepath.Join(out, "site", p))
		if err != nil {
			t.Fatal(err)
		}
		return string(b)
	}
	if s := read("posts/gc.html"); !strings.Contains(s, "Garbage &lt;collection&gt;") || strings.Contains(s, "<collection>") {
		t.Errorf("title not escaped:\n%s", s)
	}
	if s := read("index.html"); !strings.Contains(s, `href="/posts/hello.html"`) || !strings.HasPrefix(s, "<!doctype html>") {
		t.Errorf("bad index:\n%s", s)
	}
	// unwritable output must fail with a clear error and exit code 1
	bad := exec.Command(exe)
	bad.Env = append(os.Environ(), "OUT=/proc/nope/site")
	var stderr bytes.Buffer
	bad.Stderr = &stderr
	err := bad.Run()
	if ee, ok := err.(*exec.ExitError); !ok || ee.ExitCode() != 1 || !strings.Contains(stderr.String(), "error: cannot create directory") {
		t.Errorf("want exit 1 with error, got %v / %q", err, stderr.String())
	}
}

func startServer(t *testing.T, example string, env ...string) (port int, stop func()) {
	t.Helper()
	exe := build(t, example)
	ln, _ := net.Listen("tcp", "127.0.0.1:0")
	port = ln.Addr().(*net.TCPAddr).Port
	ln.Close()
	cmd := exec.Command(exe)
	cmd.Env = append(append(os.Environ(), "PORT="+strconv.Itoa(port)), env...)
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	return port, func() { cmd.Process.Kill(); cmd.Wait() }
}

func httpGet(t *testing.T, port int, raw string) string {
	t.Helper()
	var conn net.Conn
	var err error
	for i := 0; i < 100; i++ {
		if conn, err = net.Dial("tcp", "127.0.0.1:"+strconv.Itoa(port)); err == nil {
			break
		}
		time.Sleep(50 * time.Millisecond)
	}
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	conn.SetDeadline(time.Now().Add(10 * time.Second))
	// these tests read until the server closes the connection, so ask for that (keep-alive has its own test)
	if i := strings.Index(raw, "\r\n"); i > 0 && !strings.Contains(strings.ToLower(raw), "connection:") {
		raw = raw[:i+2] + "Connection: close\r\n" + raw[i+2:]
	}
	io.WriteString(conn, raw)
	b, _ := io.ReadAll(conn)
	return string(b)
}

// TestSSR exercises the server-rendered app, including XSS escaping and security headers.
func TestSSR(t *testing.T) {
	port, stop := startServer(t, "../../examples/ssr_app.sb", "WORKERS=3", "SABLE_GC_STRESS=1")
	defer stop()
	get := func(path string) string {
		return httpGet(t, port, "GET "+path+" HTTP/1.1\r\nHost: x\r\n\r\n")
	}
	cases := []struct{ path, status, contains, absent string }{
		{"/", "200", `href="/user/2">Grace Hopper</a>`, ""},
		{"/user/1", "200", "First programmer &lt;b&gt;ever&lt;/b&gt;", "<b>ever</b>"},
		{"/user/99", "404", "No such user", ""},
		{"/user/abc", "400", "Invalid user id", ""},
		{"/search?q=%3Cscript%3Ealert(1)%3C%2Fscript%3E", "200", "Results for &lt;script&gt;alert(1)&lt;/script&gt;", "<script>alert"},
		{"/healthz", "200", "ok", ""},
		{"/nothing", "404", "Not found", ""},
	}
	for _, c := range cases {
		r := get(c.path)
		if !strings.HasPrefix(r, "HTTP/1.1 "+c.status) || !strings.Contains(r, c.contains) || (c.absent != "" && strings.Contains(r, c.absent)) {
			t.Errorf("GET %s: unexpected response:\n%s", c.path, r)
		}
	}
	r := get("/")
	for _, hdr := range []string{"X-Content-Type-Options: nosniff", "X-Frame-Options: DENY", "Content-Security-Policy:"} {
		if !strings.Contains(r, hdr) {
			t.Errorf("missing header %q", hdr)
		}
	}
	if r := httpGet(t, port, "POST / HTTP/1.1\r\n\r\n"); !strings.HasPrefix(r, "HTTP/1.1 405") {
		t.Errorf("POST should be 405, got %q", r)
	}
	// a client that connects and sends nothing must not block other users (3 workers, timeout 3s)
	idle, _ := net.Dial("tcp", "127.0.0.1:"+strconv.Itoa(port))
	defer idle.Close()
	if r := get("/healthz"); !strings.Contains(r, "ok") {
		t.Errorf("server blocked by idle client: %q", r)
	}
}

// TestNoExternalToolchain builds and runs a program with an empty PATH: the compiler must not
// need gcc, as, ld or any other tool (ADR 0005).
func TestNoExternalToolchain(t *testing.T) {
	t.Setenv("PATH", "")
	exe := build(t, "../../examples/hello.sb")
	out, code := run(t, exe)
	if code != 0 || out != "hello from sable\n832040\n" {
		t.Fatalf("exit=%d out=%q", code, out)
	}
	f, err := elf.Open(exe)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	if f.Type != elf.ET_DYN {
		t.Errorf("want position-independent ET_DYN, got %v", f.Type)
	}
	syms, err := f.Symbols()
	if err != nil {
		t.Fatalf("no symbol table: %v", err)
	}
	found := map[string]bool{}
	for _, s := range syms {
		found[s.Name] = true
	}
	for _, want := range []string{"_start", "sable_fn_main", "sable_fn_fib", "sable_start"} {
		if !found[want] {
			t.Errorf("symbol %s missing", want)
		}
	}
}

// TestEpollServer: thousands of idle connections must not stop other clients, and requests
// split across several TCP writes (with a body) must be reassembled.
func TestEpollServer(t *testing.T) {
	port, stop := startServer(t, "../../examples/epoll_server.sb", "WORKERS=2", "SABLE_GC_STRESS=0")
	defer stop()
	addr := "127.0.0.1:" + strconv.Itoa(port)
	var idle []net.Conn
	defer func() {
		for _, c := range idle {
			c.Close()
		}
	}()
	// wait until up
	httpGet(t, port, "GET /healthz HTTP/1.1\r\n\r\n")
	for i := 0; i < 3000; i++ {
		c, err := net.Dial("tcp", addr)
		if err != nil {
			t.Fatalf("idle conn %d: %v", i, err)
		}
		idle = append(idle, c)
	}
	start := time.Now()
	for i := 0; i < 50; i++ {
		if r := httpGet(t, port, "GET /healthz HTTP/1.1\r\nHost: x\r\n\r\n"); !strings.HasSuffix(r, "ok") {
			t.Fatalf("request %d with 3000 idle connections open: %q", i, r)
		}
	}
	if d := time.Since(start); d > 5*time.Second {
		t.Errorf("50 requests took %v with idle connections open", d)
	}
	// request delivered in three pieces
	c, err := net.Dial("tcp", addr)
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	c.SetDeadline(time.Now().Add(5 * time.Second))
	for _, part := range []string{"GET / HT", "TP/1.1\r\nHost: x\r\nContent-Le", "ngth: 4\r\n\r\nbo", "dy"} {
		io.WriteString(c, part)
		time.Sleep(30 * time.Millisecond)
	}
	b, _ := io.ReadAll(c)
	if !strings.HasPrefix(string(b), "HTTP/1.1 200") || !strings.Contains(string(b), "hello from the event loop") {
		t.Errorf("split request not served: %q", b)
	}
	// oversized body declaration is rejected without buffering it
	if r := httpGet(t, port, "POST / HTTP/1.1\r\nContent-Length: 99999999\r\n\r\n"); !strings.HasPrefix(r, "HTTP/1.1 413") {
		t.Errorf("want 413, got %q", r)
	}
}

// TestTodoAPI exercises the JSON API example: closures carry the store into the handler,
// JSON is parsed and produced, routes use match on strings, and bad input gets 4xx answers.
func TestTodoAPI(t *testing.T) {
	port, stop := startServer(t, "../../examples/todo_api.sb", "SABLE_GC_STRESS=0")
	defer stop()
	call := func(method, path, body string) string {
		return httpGet(t, port, fmt.Sprintf("%s %s HTTP/1.1\r\nContent-Length: %d\r\n\r\n%s", method, path, len(body), body))
	}
	if r := call("POST", "/todos", `{"title":"write docs"}`); !strings.HasPrefix(r, "HTTP/1.1 201") || !strings.Contains(r, `"id":1`) {
		t.Errorf("create: %s", r)
	}
	call("POST", "/todos", `{"title":"ship it"}`)
	if r := call("GET", "/todos", ""); !strings.Contains(r, "write docs") || !strings.Contains(r, "ship it") {
		t.Errorf("list: %s", r)
	}
	if r := call("GET", "/todos/2", ""); !strings.HasPrefix(r, "HTTP/1.1 200") || !strings.Contains(r, "ship it") {
		t.Errorf("get: %s", r)
	}
	if r := call("DELETE", "/todos/1", ""); !strings.Contains(r, `"deleted":1`) {
		t.Errorf("delete: %s", r)
	}
	if r := call("GET", "/todos/1", ""); !strings.HasPrefix(r, "HTTP/1.1 404") {
		t.Errorf("deleted todo should be 404: %s", r)
	}
	if r := call("POST", "/todos", `not json`); !strings.HasPrefix(r, "HTTP/1.1 400") {
		t.Errorf("bad json should be 400: %s", r)
	}
	if r := call("POST", "/todos", `{"title":""}`); !strings.HasPrefix(r, "HTTP/1.1 400") {
		t.Errorf("empty title should be 400: %s", r)
	}
	if r := call("PUT", "/todos", ""); !strings.HasPrefix(r, "HTTP/1.1 405") {
		t.Errorf("PUT should be 405: %s", r)
	}
}

// TestTourCompiles type-checks every ```sable block in docs/tour.md (docs must not rot).
func TestTourCompiles(t *testing.T) {
	b, err := os.ReadFile("../../docs/tour.md")
	if err != nil {
		t.Fatal(err)
	}
	blocks := regexp.MustCompile("(?s)```sable\n(.*?)```").FindAllStringSubmatch(string(b), -1)
	if len(blocks) < 8 {
		t.Fatalf("expected many sable blocks, found %d", len(blocks))
	}
	for i, m := range blocks {
		_, ds := compiler.Frontend(fmt.Sprintf("tour_%d.sb", i), m[1])
		if ds.HasErrors() {
			var sb strings.Builder
			ds.WriteText(&sb)
			t.Errorf("tour block %d does not compile:\n%s\n%s", i, m[1], sb.String())
		}
	}
}

// TestStdinAndArgs: args(), read_line() (with CRLF and a missing final newline), read_stdin(), exit codes.
func TestStdinAndArgs(t *testing.T) {
	src := `fn main() {
    println("args=${args().len()} ${args()[0]}")
    var n = 0
    while let line = read_line() {
        n += 1
        println("[${line}]")
    }
    println("lines=${n}")
    exit(7)
}
`
	dir := t.TempDir()
	srcPath := filepath.Join(dir, "p.sb")
	os.WriteFile(srcPath, []byte(src), 0o644)
	exe := build(t, srcPath)
	cmd := exec.Command(exe, "hello world", "b")
	cmd.Stdin = strings.NewReader("first\nsecond\r\nlast")
	out, err := cmd.Output()
	ee, _ := err.(*exec.ExitError)
	if ee == nil || ee.ExitCode() != 7 {
		t.Fatalf("want exit 7, got %v", err)
	}
	want := "args=2 hello world\n[first]\n[second]\n[last]\nlines=3\n"
	if string(out) != want {
		t.Fatalf("got %q want %q", out, want)
	}
	src2 := "fn main() { let all = read_stdin()\n println(all.len()) }\n"
	srcPath2 := filepath.Join(dir, "q.sb")
	os.WriteFile(srcPath2, []byte(src2), 0o644)
	cmd = exec.Command(build(t, srcPath2))
	cmd.Stdin = strings.NewReader(strings.Repeat("x", 200000))
	out, _ = cmd.Output()
	if strings.TrimSpace(string(out)) != "200000" {
		t.Fatalf("read_stdin: got %q", out)
	}
}

// TestDiagnosticSnippet: text diagnostics show the source line with a caret range under the error.
func TestDiagnosticSnippet(t *testing.T) {
	_, ds := compiler.Frontend("snip.sb", "fn main() {\n    let x: Int = \"hello\"\n}\n")
	var sb strings.Builder
	ds.WriteText(&sb)
	out := sb.String()
	for _, want := range []string{"snip.sb:2:18", " 2 |     let x: Int = \"hello\"", "^^^^^^^"} {
		if !strings.Contains(out, want) {
			t.Errorf("missing %q in:\n%s", want, out)
		}
	}
}

// TestKeepAlive: several requests on one connection (also pipelined), HTTP/1.0 and "Connection: close" still close.
func TestKeepAlive(t *testing.T) {
	port, stop := startServer(t, "../../examples/epoll_server.sb", "WORKERS=1", "SABLE_GC_STRESS=0")
	defer stop()
	httpGet(t, port, "GET /healthz HTTP/1.1\r\n\r\n") // wait until up
	conn, err := net.Dial("tcp", "127.0.0.1:"+strconv.Itoa(port))
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	conn.SetDeadline(time.Now().Add(10 * time.Second))
	rd := bufio.NewReader(conn)
	read := func() (*http.Response, string) {
		resp, err := http.ReadResponse(rd, nil)
		if err != nil {
			t.Fatalf("read response: %v", err)
		}
		b, _ := io.ReadAll(resp.Body)
		return resp, string(b)
	}
	for i := 0; i < 3; i++ { // sequential requests reuse the connection
		io.WriteString(conn, "GET /healthz HTTP/1.1\r\nHost: x\r\n\r\n")
		if resp, body := read(); resp.StatusCode != 200 || body != "ok" {
			t.Fatalf("request %d: %d %q", i, resp.StatusCode, body)
		}
	}
	io.WriteString(conn, "GET /healthz HTTP/1.1\r\n\r\nGET /nope HTTP/1.1\r\n\r\nGET /healthz HTTP/1.1\r\n\r\n") // pipelined
	for i, want := range []int{200, 404, 200} {
		if resp, _ := read(); resp.StatusCode != want {
			t.Fatalf("pipelined %d: got %d want %d", i, resp.StatusCode, want)
		}
	}
	// split request across writes on a kept-alive connection
	io.WriteString(conn, "GET /heal")
	time.Sleep(50 * time.Millisecond)
	io.WriteString(conn, "thz HTTP/1.1\r\n\r\n")
	if resp, body := read(); resp.StatusCode != 200 || body != "ok" {
		t.Fatalf("split request: %d %q", resp.StatusCode, body)
	}
	// the client can ask to close
	io.WriteString(conn, "GET /healthz HTTP/1.1\r\nConnection: close\r\n\r\n")
	read()
	if _, err := rd.ReadByte(); err == nil {
		t.Fatal("connection should be closed after Connection: close")
	}
	// HTTP/1.0 closes by default
	if r := httpGet(t, port, "GET /healthz HTTP/1.0\r\n\r\n"); !strings.HasPrefix(r, "HTTP/1.1 200") {
		t.Fatalf("http/1.0: %q", r)
	}
}

// TestRequestSmugglingRejected: ambiguous request framing is refused (400) and the connection is closed.
func TestRequestSmugglingRejected(t *testing.T) {
	port, stop := startServer(t, "../../examples/epoll_server.sb", "WORKERS=1", "SABLE_GC_STRESS=0")
	defer stop()
	httpGet(t, port, "GET /healthz HTTP/1.1\r\n\r\n")
	bad := map[string]string{
		"chunked":     "POST / HTTP/1.1\r\nTransfer-Encoding: chunked\r\n\r\n0\r\n\r\n",
		"double CL":   "POST / HTTP/1.1\r\nContent-Length: 3\r\nContent-Length: 5\r\n\r\nabcde",
		"negative CL": "POST / HTTP/1.1\r\nContent-Length: -1\r\n\r\n",
		"non-numeric": "POST / HTTP/1.1\r\nContent-Length: abc\r\n\r\n",
		"TE with CL":  "POST / HTTP/1.1\r\nContent-Length: 4\r\nTransfer-Encoding: chunked\r\n\r\nabcd",
	}
	for name, raw := range bad {
		if r := httpGet(t, port, raw); !strings.HasPrefix(r, "HTTP/1.1 400") {
			t.Errorf("%s: want 400, got %q", name, r)
		}
	}
	if r := httpGet(t, port, "POST / HTTP/1.1\r\nContent-Length: 99999999\r\n\r\n"); !strings.HasPrefix(r, "HTTP/1.1 413") {
		t.Errorf("huge body: want 413, got %q", r)
	}
}

// TestWordfreqExample runs the stdin/args CLI example end to end.
func TestWordfreqExample(t *testing.T) {
	exe := build(t, "../../examples/wordfreq.sb")
	cmd := exec.Command(exe, "2")
	cmd.Stdin = strings.NewReader("b a b c b a")
	out, err := cmd.Output()
	if err != nil {
		t.Fatal(err)
	}
	if string(out) != "    3  b\n    2  a\n" {
		t.Fatalf("got %q", out)
	}
}

// TestCalcExample: recursive enums, results with `?`, match on char literals; also under GC stress.
func TestCalcExample(t *testing.T) {
	exe := build(t, "../../examples/calc.sb")
	in := "1 + 2 * (3 - 1) / 2\n-(4+4) % 3\n10 / (5 - 5)\n2 +\n(1 + 2\n\n7 7\n"
	want := "1 + 2 * (3 - 1) / 2 = 3\n-(4+4) % 3 = -2\n10 / (5 - 5): error: division by zero\n2 +: error: unexpected end of input at column 4\n(1 + 2: error: expected ')' at column 7\n7 7: error: unexpected '7' at column 3\n"
	for _, stress := range []string{"0", "1"} {
		cmd := exec.Command(exe)
		cmd.Env = append(os.Environ(), "SABLE_GC_STRESS="+stress)
		cmd.Stdin = strings.NewReader(in)
		out, err := cmd.Output()
		if err != nil || string(out) != want {
			t.Fatalf("stress=%s: err=%v got %q", stress, err, out)
		}
	}
}

// TestHTTPClient: a Sable program uses std/httpc against a Sable server (todo_api): POST, GET, 404, and a refused port.
func TestHTTPClient(t *testing.T) {
	port, stop := startServer(t, "../../examples/todo_api.sb", "SABLE_GC_STRESS=0")
	defer stop()
	httpGet(t, port, "GET /health HTTP/1.1\r\n\r\n") // wait until up
	src := fmt.Sprintf(`import "std/httpc"
import "std/json"

fn main() -> Unit! {
    let created = http_post("http://127.0.0.1:%[1]d/todos", "{\"title\":\"from sable\"}", "application/json")?
    println(created.status)
    let doc = json_parse(created.body)?
    println(json_str_or(json_get(doc, "title"), "?"))
    let got = http_get("http://localhost:%[1]d/todos/1")?
    println("${got.status} ${response_header(got, "content-type")}")
    let missing = http_get("http://127.0.0.1:%[1]d/todos/99")?
    println(missing.status)
    if let r = http_get("http://127.0.0.1:1/") { println(r.status) } else e { println("refused") }
}
`, port)
	p := filepath.Join(t.TempDir(), "client.sb")
	os.WriteFile(p, []byte(src), 0o644)
	exe := build(t, p)
	out, code := run(t, exe)
	want := "201\nfrom sable\n200 application/json\n404\nrefused\n"
	if code != 0 || out != want {
		t.Fatalf("exit=%d out=%q want %q", code, out, want)
	}
}

// TestLargeResponseKeepAlive: a multi-megabyte response (partial writes, EPOLLOUT) followed by another request on the
// same connection, plus a large request body.
func TestLargeResponseKeepAlive(t *testing.T) {
	src := `import "std/http"
import "std/serve"
import "std/str"

fn handle(req: String) -> String {
    if http_path(req) == "/big" {
        return http_text(200, repeat("0123456789", 300000))
    }
    if http_path(req) == "/echo" {
        return http_text(200, "got ${len(http_body(req))}")
    }
    http_text(200, "small")
}

fn main() {
    var port = 8080
    if is_int(env("PORT")) {
        port = parse_int(env("PORT"))
    }
    serve(port, 1, handle)
}
`
	p := filepath.Join(t.TempDir(), "big.sb")
	os.WriteFile(p, []byte(src), 0o644)
	port, stop := startServer(t, p, "SABLE_GC_STRESS=0")
	defer stop()
	httpGet(t, port, "GET /small HTTP/1.1\r\n\r\n")
	conn, err := net.Dial("tcp", "127.0.0.1:"+strconv.Itoa(port))
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	conn.SetDeadline(time.Now().Add(30 * time.Second))
	rd := bufio.NewReader(conn)
	for i := 0; i < 2; i++ {
		io.WriteString(conn, "GET /big HTTP/1.1\r\n\r\n")
		resp, err := http.ReadResponse(rd, nil)
		if err != nil {
			t.Fatal(err)
		}
		b, _ := io.ReadAll(resp.Body)
		if len(b) != 3000000 || !strings.HasPrefix(string(b), "0123456789012") {
			t.Fatalf("big response %d: %d bytes", i, len(b))
		}
		io.WriteString(conn, "GET /small HTTP/1.1\r\n\r\n")
		resp, _ = http.ReadResponse(rd, nil)
		if b, _ := io.ReadAll(resp.Body); string(b) != "small" {
			t.Fatalf("follow-up on the same connection: %q", b)
		}
	}
	body := strings.Repeat("y", 900000)
	io.WriteString(conn, fmt.Sprintf("POST /echo HTTP/1.1\r\nContent-Length: %d\r\n\r\n%s", len(body), body))
	resp, err := http.ReadResponse(rd, nil)
	if err != nil {
		t.Fatal(err)
	}
	if b, _ := io.ReadAll(resp.Body); string(b) != "got 900000" {
		t.Fatalf("large request body: %q", b)
	}
}

// TestLinearTimeStdlib: the string-building library functions must be linear. A 700 KB JSON string used to take
// 80 s to parse (char-by-char concatenation); here it must finish in a couple of seconds.
func TestLinearTimeStdlib(t *testing.T) {
	src := `import "std/json"
import "std/str"
import "std/crypto"
import "std/http"

fn main() -> Unit! {
    let big = "ab\"c\n".repeat(100000)
    let out = json_stringify(JObj({"text": JStr(big)}))
    let back = json_parse(out)?
    println(json_str_or(json_get(back, "text"), "") == big)
    let b64 = base64_encode(big)
    println(base64_decode(b64)? == big)
    println(to_hex(big).len())
    println(url_decode("%41+" + "x".repeat(500000)).len())
    println(join(split(big, "\n"), "|").len())
    println(replace(big, "b", "XY").len())
}
`
	p := filepath.Join(t.TempDir(), "lin.sb")
	os.WriteFile(p, []byte(src), 0o644)
	exe := build(t, p)
	done := make(chan string, 1)
	go func() {
		out, _ := run(t, exe)
		done <- out
	}()
	select {
	case out := <-done:
		if out != "true\ntrue\n1000000\n500002\n500000\n600000\n" {
			t.Fatalf("got %q", out)
		}
	case <-time.After(20 * time.Second):
		t.Fatal("string functions are not linear: timed out")
	}
}

// TestMapOrderIndependentOfSeed: the hash seed is random per process (hash-flooding defence) but must never
// leak into program-visible behaviour: keys(m) is insertion order whatever the seed.
func TestMapOrderIndependentOfSeed(t *testing.T) {
	src := `fn main() {
    let m: {String: Int} = {}
    for i in 0..16 {
        m["key${i}"] = i
    }
    var s = ""
    for k in keys(m) {
        s = s + k + " "
    }
    println(s)
}
`
	p := filepath.Join(t.TempDir(), "seed.sb")
	os.WriteFile(p, []byte(src), 0o644)
	exe := build(t, p)
	want := ""
	for i := 0; i < 16; i++ {
		want += fmt.Sprintf("key%d ", i)
	}
	want += "\n"
	for _, seed := range []string{"SABLE_HASH_SEED=1", "SABLE_HASH_SEED=5", "SABLE_HASH_SEED=99999", ""} {
		var env []string
		if seed != "" {
			env = append(env, seed)
		}
		if o, _ := run(t, exe, env...); o != want {
			t.Fatalf("seed %q: keys order %q, want insertion order %q", seed, o, want)
		}
	}
}

// TestSelfHostedLexer: the lexer written in Sable (selfhost/lexer.sb) must produce exactly the same tokens,
// positions and automatic semicolons as the Go lexer on every Sable source file in the repository.
func TestSelfHostedLexer(t *testing.T) {
	exe := build(t, "../../selfhost/lexer.sb")
	var files []string
	for _, pat := range []string{"../../tests/programs/*.sb", "../../examples/*.sb", "std/*.sb", "rt/*.sb", "../../selfhost/*.sb", "../../tests/errors/*.sb"} {
		m, _ := filepath.Glob(pat)
		files = append(files, m...)
	}
	checked := 0
	for _, f := range files {
		b, _ := os.ReadFile(f)
		want, ok := compiler.DumpTokens(string(b))
		if !ok {
			continue // files with lexical errors are the Go lexer's business
		}
		cmd := exec.Command(exe, f)
		out, err := cmd.Output()
		if err != nil {
			t.Fatalf("%s: %v", f, err)
		}
		if string(out) != want {
			wl, gl := strings.Split(want, "\n"), strings.Split(string(out), "\n")
			for i := 0; i < len(wl) && i < len(gl); i++ {
				if wl[i] != gl[i] {
					t.Fatalf("%s: token %d differs\n  go:   %q\n  sable: %q", f, i, wl[i], gl[i])
				}
			}
			t.Fatalf("%s: token counts differ (go %d, sable %d)", f, len(wl), len(gl))
		}
		checked++
	}
	if checked < 80 {
		t.Fatalf("only %d files compared", checked)
	}
	t.Logf("%d files lexed identically by the Go and the Sable lexer", checked)
}

// TestSelfHostedParser: the parser written in Sable (selfhost/parser.sb) must build the same syntax tree as the
// Go parser on every valid Sable source file in the repository (compared as s-expressions, one declaration per line).
func TestSelfHostedParser(t *testing.T) {
	exe := build(t, "../../selfhost/parser.sb")
	var files []string
	for _, pat := range []string{"../../tests/programs/*.sb", "../../examples/*.sb", "std/*.sb", "rt/*.sb", "../../selfhost/*.sb", "../../tests/errors/*.sb"} {
		m, _ := filepath.Glob(pat)
		files = append(files, m...)
	}
	checked := 0
	for _, f := range files {
		b, _ := os.ReadFile(f)
		want, ok := compiler.DumpAST(string(b))
		if !ok {
			continue // files with syntax errors are the Go parser's business (it recovers and reports them)
		}
		out, err := exec.Command(exe, f).Output()
		if err != nil {
			t.Fatalf("%s: %v", f, err)
		}
		if string(out) != want {
			wl, gl := strings.Split(want, "\n"), strings.Split(string(out), "\n")
			for i := 0; i < len(wl) && i < len(gl); i++ {
				if wl[i] != gl[i] {
					t.Fatalf("%s: declaration %d differs\n  go:    %s\n  sable: %s", f, i, wl[i], gl[i])
				}
			}
			t.Fatalf("%s: declaration counts differ (go %d, sable %d)", f, len(wl), len(gl))
		}
		checked++
	}
	if checked < 80 {
		t.Fatalf("only %d files compared", checked)
	}
	t.Logf("%d files parsed identically by the Go and the Sable parser", checked)
}

// TestTrickledRequests: requests that arrive a few bytes at a time (split headers, split bodies, a terminator split
// across reads) are still framed correctly, and an over-long header is rejected.
func TestTrickledRequests(t *testing.T) {
	port, stop := startServer(t, "../../examples/epoll_server.sb", "WORKERS=1", "SABLE_GC_STRESS=0")
	defer stop()
	httpGet(t, port, "GET /healthz HTTP/1.1\r\n\r\n") // wait until up
	conn, err := net.Dial("tcp", "127.0.0.1:"+strconv.Itoa(port))
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	conn.SetDeadline(time.Now().Add(20 * time.Second))
	rd := bufio.NewReader(conn)
	status := func() int {
		resp, err := http.ReadResponse(rd, nil)
		if err != nil {
			t.Fatalf("read response: %v", err)
		}
		io.Copy(io.Discard, resp.Body)
		return resp.StatusCode
	}
	trickle := func(raw string, step int) {
		for i := 0; i < len(raw); i += step {
			j := i + step
			if j > len(raw) {
				j = len(raw)
			}
			io.WriteString(conn, raw[i:j])
			time.Sleep(time.Millisecond)
		}
	}
	trickle("GET /healthz HTTP/1.1\r\nHost: x\r\n\r\n", 1) // the CRLFCRLF arrives one byte at a time
	if c := status(); c != 200 {
		t.Fatalf("byte-by-byte header: %d", c)
	}
	body := strings.Repeat("x", 3000)
	trickle("POST /healthz HTTP/1.1\r\nContent-Length: 3000\r\n\r\n"+body+"GET /nope HTTP/1.1\r\n\r\n", 500) // body split, then a pipelined request
	if c := status(); c != 200 {
		t.Fatalf("split body: %d", c)
	}
	if c := status(); c != 404 {
		t.Fatalf("request after a split body: %d", c)
	}
	io.WriteString(conn, "GET / HTTP/1.1\r\nX: "+strings.Repeat("a", 70000)) // header never ends
	if c := status(); c != 413 {
		t.Fatalf("oversized header: %d", c)
	}
}

// TestBigBodyBudget: only a bounded number of connections may be mid-upload with a body over 64 KiB; the rest get 503,
// and the budget is released when those connections finish or close.
func TestBigBodyBudget(t *testing.T) {
	port, stop := startServer(t, "../../examples/epoll_server.sb", "WORKERS=1", "SABLE_GC_STRESS=0")
	defer stop()
	httpGet(t, port, "GET /healthz HTTP/1.1\r\n\r\n")
	var held []net.Conn
	for i := 0; i < 64; i++ { // announce a 500 KB body and never send it
		c, err := net.Dial("tcp", "127.0.0.1:"+strconv.Itoa(port))
		if err != nil {
			t.Fatal(err)
		}
		io.WriteString(c, "POST /healthz HTTP/1.1\r\nContent-Length: 500000\r\n\r\n")
		held = append(held, c)
	}
	time.Sleep(300 * time.Millisecond)
	if r := httpGet(t, port, "POST /healthz HTTP/1.1\r\nContent-Length: 500000\r\n\r\n"); !strings.HasPrefix(r, "HTTP/1.1 503") {
		t.Fatalf("65th big upload should be refused, got %q", r)
	}
	if r := httpGet(t, port, "GET /healthz HTTP/1.1\r\n\r\n"); !strings.HasPrefix(r, "HTTP/1.1 200") {
		t.Fatalf("small requests must still work: %q", r)
	}
	for _, c := range held {
		c.Close()
	}
	time.Sleep(300 * time.Millisecond)
	if r := httpGet(t, port, "POST /healthz HTTP/1.1\r\nContent-Length: 70000\r\n\r\n"+strings.Repeat("x", 70000)); !strings.HasPrefix(r, "HTTP/1.1 200") {
		t.Fatalf("budget not released after close: %q", r)
	}
}

// TestWorkerRestarted: a request that crashes a worker (panic in the handler) must not take the service down;
// the supervisor starts a replacement worker.
func TestWorkerRestarted(t *testing.T) {
	src := `import "std/http"
import "std/serve"

fn handle(req: String) -> String {
    if http_path(req) == "/boom" {
        let xs: [Int] = []
        return http_text(200, str(xs[3]))
    }
    http_text(200, "alive")
}

fn main() {
    var port = 8080
    if is_int(env("PORT")) {
        port = parse_int(env("PORT"))
    }
    serve(port, 1, handle)
}
`
	p := filepath.Join(t.TempDir(), "boom.sb")
	os.WriteFile(p, []byte(src), 0o644)
	port, stop := startServer(t, p, "SABLE_GC_STRESS=0")
	defer stop()
	if r := httpGet(t, port, "GET / HTTP/1.1\r\n\r\n"); !strings.Contains(r, "alive") {
		t.Fatalf("first request: %q", r)
	}
	httpGet(t, port, "GET /boom HTTP/1.1\r\n\r\n") // kills the worker
	deadline := time.Now().Add(10 * time.Second)
	for {
		r := httpGet(t, port, "GET / HTTP/1.1\r\n\r\n")
		if strings.Contains(r, "alive") {
			return
		}
		if time.Now().After(deadline) {
			t.Fatalf("service did not come back after a worker crash: %q", r)
		}
		time.Sleep(100 * time.Millisecond)
	}
}

func TestUnusedVariableWarning(t *testing.T) {
	src := "fn main() {\n    let unused = 1\n    let _ignored = 2\n    var n = 0\n    n += 1\n    let f = fn(x: Int) -> Int = x + n\n    println(f(1))\n}\n"
	_, ds := compiler.Frontend("w.sb", src)
	if ds.HasErrors() {
		t.Fatalf("warnings must not be errors: %v", ds.List)
	}
	if len(ds.List) != 1 || ds.List[0].Code != "W0001" || ds.List[0].Start.Line != 2 || !ds.List[0].IsWarning() {
		t.Fatalf("want exactly one W0001 at line 2, got %+v", ds.List)
	}
	if ds.Warnings() != 1 || ds.Errors() != 0 {
		t.Fatalf("counts: %d warnings, %d errors", ds.Warnings(), ds.Errors())
	}
}

// TestSelfHostedAssembler: the assembler and ELF writer written in Sable (selfhost/asm.sb) must produce exactly the
// same executable bytes as the Go assembler for the code generator's output, plain and with -g debug data.
func TestSelfHostedAssembler(t *testing.T) {
	exe := build(t, "../../selfhost/asm.sb")
	var files []string
	for _, pat := range []string{"../../tests/programs/*.sb", "../../examples/*.sb", "../../selfhost/*.sb"} {
		m, _ := filepath.Glob(pat)
		files = append(files, m...)
	}
	dir := t.TempDir()
	checked := 0
	for i, f := range files {
		b, _ := os.ReadFile(f)
		for _, debug := range []bool{false, true} {
			if debug && i%4 != 0 {
				continue // -g adds the .asciz name tables; sample a quarter of the programs
			}
			asm, ds := compiler.EmitAsmOpts(f, string(b), compiler.Options{Debug: debug})
			if ds.HasErrors() || asm == "" {
				continue
			}
			want, err := compiler.BuildELF(asm)
			if err != nil {
				t.Fatalf("%s: go assembler: %v", f, err)
			}
			in, outp := filepath.Join(dir, "in.s"), filepath.Join(dir, "out.elf")
			os.WriteFile(in, []byte(asm), 0o644)
			os.Remove(outp)
			if out, err := exec.Command(exe, in, outp).CombinedOutput(); err != nil {
				t.Fatalf("%s: sable assembler: %v\n%s", f, err, out)
			}
			got, _ := os.ReadFile(outp)
			if !bytes.Equal(got, want) {
				n := 0
				for n < len(got) && n < len(want) && got[n] == want[n] {
					n++
				}
				t.Fatalf("%s (debug=%v): ELF differs: %d vs %d bytes, first difference at offset %d", f, debug, len(got), len(want), n)
			}
			checked++
		}
	}
	if checked < 50 {
		t.Fatalf("only %d programs compared", checked)
	}
}

// TestSelfHostedFormatter: the formatter written in Sable (selfhost/fmt.sb) must print exactly what the Go formatter does,
// for every source file in the repository and for deliberately mangled versions of it (no indentation, CRLF, extra blank
// lines and trailing spaces).
func TestSelfHostedFormatter(t *testing.T) {
	exe := build(t, "../../selfhost/fmt.sb")
	var files []string
	for _, pat := range []string{"../../tests/programs/*.sb", "../../tests/errors/*.sb", "../../examples/*.sb", "std/*.sb", "rt/*.sb", "../../selfhost/*.sb"} {
		m, _ := filepath.Glob(pat)
		files = append(files, m...)
	}
	dir := t.TempDir()
	in := filepath.Join(dir, "in.sb")
	checked := 0
	for _, f := range files {
		b, _ := os.ReadFile(f)
		src := string(b)
		stripped := regexp.MustCompile(`(?m)^[ \t]+`).ReplaceAllString(src, "")
		variants := []string{
			src,
			stripped,
			strings.ReplaceAll(src, "\n", "\r\n"),
			"\n\n" + strings.ReplaceAll(stripped, "\n", "  \n\n\n") + "\n\n",
		}
		for vi, v := range variants {
			os.WriteFile(in, []byte(v), 0o644)
			got, err := exec.Command(exe, in).Output()
			if err != nil {
				t.Fatalf("%s variant %d: %v", f, vi, err)
			}
			if want := format.Source(v); string(got) != want {
				t.Fatalf("%s variant %d: formatter output differs from the Go formatter (%d vs %d bytes)", f, vi, len(got), len(want))
			}
			checked++
		}
	}
	if checked < 400 {
		t.Fatalf("only %d inputs compared", checked)
	}
}

// TestGracefulShutdown: SIGTERM (and SIGINT) make a std/serve server stop accepting, close idle keep-alive connections,
// and exit with status 0 within a moment, with its workers gone too.
func TestGracefulShutdown(t *testing.T) {
	exe := build(t, "../../examples/epoll_server.sb")
	for _, sig := range []syscall.Signal{syscall.SIGTERM, syscall.SIGINT} {
		ln, _ := net.Listen("tcp", "127.0.0.1:0")
		port := ln.Addr().(*net.TCPAddr).Port
		ln.Close()
		cmd := exec.Command(exe)
		cmd.Env = append(os.Environ(), "PORT="+strconv.Itoa(port), "WORKERS=2")
		if err := cmd.Start(); err != nil {
			t.Fatal(err)
		}
		if r := httpGet(t, port, "GET /healthz HTTP/1.1\r\nHost: x\r\n\r\n"); !strings.HasPrefix(r, "HTTP/1.1 200") {
			cmd.Process.Kill()
			t.Fatalf("server not healthy: %s", r)
		}
		idle, err := net.Dial("tcp", "127.0.0.1:"+strconv.Itoa(port)) // an idle connection must not delay shutdown
		if err != nil {
			t.Fatal(err)
		}
		defer idle.Close()
		start := time.Now()
		cmd.Process.Signal(sig)
		done := make(chan error, 1)
		go func() { done <- cmd.Wait() }()
		select {
		case err := <-done:
			if err != nil {
				t.Fatalf("%v: server should exit 0, got %v", sig, err)
			}
			if d := time.Since(start); d > 3*time.Second {
				t.Errorf("%v: shutdown took %v", sig, d)
			}
		case <-time.After(8 * time.Second):
			cmd.Process.Kill()
			t.Fatalf("%v: server did not exit", sig)
		}
		if c, err := net.DialTimeout("tcp", "127.0.0.1:"+strconv.Itoa(port), time.Second); err == nil {
			c.Close()
			t.Errorf("%v: port still accepting after shutdown", sig)
		}
	}
}

// applyFixes applies the first fix of every diagnostic that has one (edits are byte-offset replacements).
func applyFixes(src string, ds *compiler.Diagnostics) string {
	type ed struct {
		a, b int
		t    string
	}
	var eds []ed
	for _, d := range ds.List {
		if len(d.Fixes) > 0 {
			for _, e := range d.Fixes[0].Edits {
				eds = append(eds, ed{e.Start.Off, e.End.Off, e.Text})
			}
		}
	}
	sort.Slice(eds, func(i, j int) bool { return eds[i].a > eds[j].a })
	for _, e := range eds {
		src = src[:e.a] + e.t + src[e.b:]
	}
	return src
}

// TestMachineApplicableFixes: the fixes in check --json repair the program they were reported for.
func TestMachineApplicableFixes(t *testing.T) {
	cases := map[string]string{
		"let to var": "fn main() {\n    let n = 1\n    n = 2\n    println(n)\n}\n",
		"unused":     "fn main() {\n    let unused = 5\n    println(1)\n}\n",
	}
	for name, src := range cases {
		_, ds := compiler.Frontend("fix.sb", src)
		if len(ds.List) == 0 {
			t.Fatalf("%s: expected a diagnostic", name)
		}
		fixed := applyFixes(src, ds)
		if fixed == src {
			t.Fatalf("%s: no fix was offered for %+v", name, ds.List)
		}
		if _, ds2 := compiler.Frontend("fix.sb", fixed); len(ds2.List) != 0 {
			t.Fatalf("%s: still reports %+v after the fix:\n%s", name, ds2.List, fixed)
		}
	}
}

// TestGzipDifferential checks std/gzip against Go's compress/gzip in both directions on assorted inputs: what Sable
// compresses Go must read back, and what Go compresses (all levels, so stored, fixed and dynamic blocks) Sable must read.
func TestGzipDifferential(t *testing.T) {
	exe := build(t, "../../tests/tools/gzip_tool.sb")
	runTool := func(mode string, in []byte) ([]byte, error) {
		cmd := exec.Command(exe, mode)
		cmd.Stdin = bytes.NewReader(in)
		var out, errb bytes.Buffer
		cmd.Stdout, cmd.Stderr = &out, &errb
		err := cmd.Run()
		if err != nil {
			err = fmt.Errorf("%v: %s", err, errb.String())
		}
		return out.Bytes(), err
	}
	rng := rand.New(rand.NewSource(7))
	random := make([]byte, 5000)
	rng.Read(random)
	text := []byte(strings.Repeat("The quick brown fox jumps over the lazy dog. ", 400))
	mixed := append(append([]byte{}, text[:3000]...), random[:2000]...)
	runs := bytes.Repeat([]byte{'a'}, 100000)
	bin := make([]byte, 70000) // more than one stored block
	for i := range bin {
		bin[i] = byte(rng.Intn(256))
	}
	inputs := map[string][]byte{"empty": {}, "one": {'x'}, "text": text, "random": random, "mixed": mixed, "runs": runs, "binary": bin,
		"json": []byte(strings.Repeat(`{"id":123,"name":"abc","tags":["x","y"],"ok":true},`, 300))}
	for name, data := range inputs {
		gz, err := runTool("c", data)
		if err != nil {
			t.Fatalf("%s: compress: %v", name, err)
		}
		zr, err := gzip.NewReader(bytes.NewReader(gz))
		if err != nil {
			t.Fatalf("%s: Go cannot open Sable's gzip: %v", name, err)
		}
		back, err := io.ReadAll(zr)
		if err != nil || !bytes.Equal(back, data) {
			t.Fatalf("%s: Go read back %d bytes (err %v), want %d", name, len(back), err, len(data))
		}
		if len(data) > 1000 && name != "random" && name != "binary" && len(gz) >= len(data) {
			t.Errorf("%s: %d bytes compressed to %d", name, len(data), len(gz))
		}
		for _, level := range []int{gzip.NoCompression, gzip.BestSpeed, gzip.DefaultCompression, gzip.BestCompression, gzip.HuffmanOnly} {
			var buf bytes.Buffer
			w, _ := gzip.NewWriterLevel(&buf, level)
			w.Write(data)
			w.Close()
			got, err := runTool("d", buf.Bytes())
			if err != nil || !bytes.Equal(got, data) {
				t.Fatalf("%s level %d: Sable read back %d bytes (err %v), want %d", name, level, len(got), err, len(data))
			}
		}
	}
	// corrupt input is an error, never a crash or wrong data
	good, _ := runTool("c", text)
	bad := append([]byte{}, good...)
	bad[len(bad)-6] ^= 0xff // CRC
	if _, err := runTool("d", bad); err == nil {
		t.Error("a corrupt CRC was accepted")
	}
	if _, err := runTool("d", good[:len(good)/2]); err == nil {
		t.Error("a truncated stream was accepted")
	}
	if _, err := runTool("d", []byte("not gzip at all, really not")); err == nil {
		t.Error("garbage was accepted")
	}
	// a decompression bomb is refused by the output limit
	var bomb bytes.Buffer
	w := gzip.NewWriter(&bomb)
	w.Write(bytes.Repeat([]byte{0}, 300<<20))
	w.Close()
	if _, err := runTool("d", bomb.Bytes()); err == nil {
		t.Error("a 300 MiB decompression bomb was accepted")
	}
}

// TestPostgresIntegration runs std/postgres against a real server when SABLE_TEST_PG=host:port is set (trust
// authentication, user and database "postgres"); otherwise it is skipped. See tests/tools/pg_check.sb.
func TestPostgresIntegration(t *testing.T) {
	addr := os.Getenv("SABLE_TEST_PG")
	if addr == "" {
		t.Skip("set SABLE_TEST_PG=host:port to test std/postgres against a server")
	}
	exe := build(t, "../../tests/tools/pg_check.sb")
	got, code := run(t, exe, "SABLE_TEST_PG="+addr)
	want, _ := os.ReadFile("../../tests/tools/pg_check.out")
	if code != 0 || got != string(want) {
		t.Fatalf("exit %d\n--- got ---\n%s--- want ---\n%s", code, got, want)
	}
}

// TestTZDifferential compares std/tz with Go's time package for many zones and instants (before 1970, inside the
// stored transitions, and far past 2037 where the POSIX footer rule decides). Skipped without a system tz database.
func TestTZDifferential(t *testing.T) {
	if _, err := os.Stat("/usr/share/zoneinfo/America/New_York"); err != nil {
		t.Skip("no system tz database")
	}
	exe := build(t, "../../tests/tools/tz_tool.sb")
	zones := []string{"UTC", "Asia/Kolkata", "America/New_York", "America/Los_Angeles", "Europe/London", "Europe/Berlin", "Australia/Sydney",
		"Asia/Tokyo", "Asia/Kathmandu", "America/Sao_Paulo", "Africa/Cairo", "Pacific/Auckland", "Asia/Tehran", "America/St_Johns", "Europe/Moscow", "Australia/Lord_Howe", "Pacific/Chatham"}
	rng := rand.New(rand.NewSource(11))
	var in, want strings.Builder
	for _, name := range zones {
		loc, err := time.LoadLocation(name)
		if err != nil {
			t.Skipf("Go cannot load %s: %v", name, err)
		}
		for i := 0; i < 400; i++ {
			var sec int64
			switch i % 4 {
			case 0:
				sec = rng.Int63n(2208988800) - 1000000000 // 1938 .. 2040
			case 1:
				sec = 1577836800 + rng.Int63n(15*365*86400) // 2020 .. 2035
			case 2:
				sec = 2208988800 + rng.Int63n(80*365*86400) // 2040 .. 2120 (footer rule)
			default:
				sec = -2000000000 + rng.Int63n(1000000000) // 1906 .. 1938
			}
			tm := time.Unix(sec, 0).In(loc)
			abbr, off := tm.Zone()
			dst := 0
			if tm.IsDST() {
				dst = 1
			}
			fmt.Fprintf(&in, "%s %d\n", name, sec)
			fmt.Fprintf(&want, "%d %s %d\n", off, abbr, dst)
		}
	}
	cmd := exec.Command(exe)
	cmd.Stdin = strings.NewReader(in.String())
	var out, errb bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &errb
	if err := cmd.Run(); err != nil {
		t.Fatalf("%v: %s", err, errb.String())
	}
	got := strings.Split(strings.TrimSpace(out.String()), "\n")
	exp := strings.Split(strings.TrimSpace(want.String()), "\n")
	ins := strings.Split(strings.TrimSpace(in.String()), "\n")
	if len(got) != len(exp) {
		t.Fatalf("got %d lines, want %d", len(got), len(exp))
	}
	bad := 0
	for i := range exp {
		if got[i] != exp[i] {
			bad++
			if bad <= 10 {
				t.Errorf("%s: got %q, want %q", ins[i], got[i], exp[i])
			}
		}
	}
	if bad > 0 {
		t.Fatalf("%d of %d instants differ", bad, len(exp))
	}
}

// TestSSEStreaming serves Server-Sent Events from std/web and reads them with Go's HTTP client: the chunks must arrive
// one by one (not all at the end), in order, and the server must keep answering ordinary requests afterwards.
func TestSSEStreaming(t *testing.T) {
	exe := build(t, "../../tests/tools/sse_server.sb")
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Skip("no loopback")
	}
	port := ln.Addr().(*net.TCPAddr).Port
	ln.Close()
	cmd := exec.Command(exe)
	cmd.Env = append(os.Environ(), fmt.Sprintf("SSE_PORT=%d", port))
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	defer func() { cmd.Process.Kill(); cmd.Wait() }()
	url := fmt.Sprintf("http://127.0.0.1:%d", port)
	var resp *http.Response
	for i := 0; i < 50; i++ {
		resp, err = http.Get(url + "/events")
		if err == nil {
			break
		}
		time.Sleep(100 * time.Millisecond)
	}
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if ct := resp.Header.Get("Content-Type"); ct != "text/event-stream" || len(resp.TransferEncoding) == 0 || resp.TransferEncoding[0] != "chunked" {
		t.Fatalf("content type %q, transfer encoding %v", ct, resp.TransferEncoding)
	}
	if resp.Header.Get("X-Sable-Stream") != "" {
		t.Error("the internal stream header leaked to the client")
	}
	rd := bufio.NewReader(resp.Body)
	start := time.Now()
	var arrivals []time.Duration
	var got []string
	for {
		line, err := rd.ReadString('\n')
		if err != nil {
			break
		}
		if strings.HasPrefix(line, "data:") {
			got = append(got, strings.TrimSpace(strings.TrimPrefix(line, "data:")))
			arrivals = append(arrivals, time.Since(start))
		}
	}
	if strings.Join(got, "|") != "number 1|number 2|number 3" {
		t.Fatalf("events %v", got)
	}
	if arrivals[2]-arrivals[0] < 200*time.Millisecond {
		t.Errorf("events were not delivered progressively: %v", arrivals)
	}
	r2, err := http.Get(url + "/ping")
	if err != nil {
		t.Fatal(err)
	}
	b, _ := io.ReadAll(r2.Body)
	r2.Body.Close()
	if string(b) != "pong\n" {
		t.Errorf("ping after a stream: %q", b)
	}
}

// TestLLMClient runs std/llm against a mock OpenAI-compatible / Anthropic server: plain chat, the Anthropic Messages
// shape, an API error, and a token stream delivered in separate chunked-transfer chunks.
func TestLLMClient(t *testing.T) {
	exe := build(t, "../../tests/tools/llm_tool.sb")
	mux := http.NewServeMux()
	mux.HandleFunc("/v1/chat/completions", func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer k1" {
			w.WriteHeader(401)
			io.WriteString(w, `{"error":{"message":"bad key"}}`)
			return
		}
		var req struct {
			Model    string `json:"model"`
			Stream   bool   `json:"stream"`
			Messages []struct{ Role, Content string }
		}
		json.NewDecoder(r.Body).Decode(&req)
		if req.Model != "test-model" || len(req.Messages) != 2 || req.Messages[1].Content != "Say \"hi\"\nnow" {
			w.WriteHeader(400)
			io.WriteString(w, `{"error":{"message":"bad request"}}`)
			return
		}
		if !req.Stream {
			io.WriteString(w, `{"choices":[{"message":{"role":"assistant","content":"hello there"}}]}`)
			return
		}
		w.Header().Set("Content-Type", "text/event-stream")
		fl := w.(http.Flusher)
		for _, tok := range []string{"Hel", "lo", " wor", "ld"} {
			fmt.Fprintf(w, "data: {\"choices\":[{\"delta\":{\"content\":%q}}]}\n\n", tok)
			fl.Flush()
			time.Sleep(20 * time.Millisecond)
		}
		fmt.Fprint(w, "data: {\"choices\":[{\"delta\":{}}]}\n\ndata: [DONE]\n\n")
		fl.Flush()
	})
	mux.HandleFunc("/v1/messages", func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("x-api-key") != "k2" || r.Header.Get("anthropic-version") == "" {
			w.WriteHeader(401)
			return
		}
		var req struct {
			System    string `json:"system"`
			MaxTokens int    `json:"max_tokens"`
		}
		json.NewDecoder(r.Body).Decode(&req)
		fmt.Fprintf(w, `{"content":[{"type":"text","text":"claude says system=%s max=%d"}]}`, req.System, req.MaxTokens)
	})
	srv := httptest.NewServer(mux)
	defer srv.Close()
	cases := map[string]string{
		"chat":   "hello there\n",
		"claude": "claude says system=Be brief. max=64\n",
		"error":  "llm: HTTP 401: bad key\n",
		"stream": "4 tokens: Hello world\n",
	}
	for mode, want := range cases {
		cmd := exec.Command(exe, mode)
		cmd.Env = append(os.Environ(), "LLM_URL="+srv.URL)
		var out, errb bytes.Buffer
		cmd.Stdout, cmd.Stderr = &out, &errb
		if err := cmd.Run(); err != nil || out.String() != want {
			t.Errorf("%s: got %q (err %v, stderr %q), want %q", mode, out.String(), err, errb.String(), want)
		}
	}
}
