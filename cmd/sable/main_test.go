package main

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestNewTestFmtFlow(t *testing.T) {
	wd, _ := os.Getwd()
	defer os.Chdir(wd)
	os.Chdir(t.TempDir())
	if code := cmdNew([]string{"proj"}); code != 0 {
		t.Fatalf("sable new: exit %d", code)
	}
	os.Chdir("proj")
	if code := cmdTest(nil); code != 0 {
		t.Fatalf("sable test on a fresh project: exit %d", code)
	}
	if code := cmdFmt([]string{"--check"}); code != 0 {
		t.Fatalf("a fresh project should already be formatted: exit %d", code)
	}
	// a failing test makes `sable test` fail
	os.WriteFile("bad_test.sb", []byte("import \"std/test\"\n\nfn test_bad() {\n    assert_eq(1, 2)\n}\n"), 0o644)
	if code := cmdTest(nil); code != 1 {
		t.Fatalf("failing test should exit 1, got %d", code)
	}
	os.Remove("bad_test.sb")
	// unformatted code is detected, then fixed
	os.WriteFile(filepath.Join(".", "x.sb"), []byte("fn main() {\n   println(1)  \n}\n"), 0o644)
	if code := cmdFmt([]string{"--check"}); code != 1 {
		t.Fatalf("--check should flag unformatted code, got %d", code)
	}
	if code := cmdFmt(nil); code != 0 {
		t.Fatalf("fmt: exit %d", code)
	}
	if code := cmdFmt([]string{"--check"}); code != 0 {
		t.Fatalf("after fmt --check should pass, got %d", code)
	}
}

func TestLSPDiagnostics(t *testing.T) {
	frame := func(v string) string { return fmt.Sprintf("Content-Length: %d\r\n\r\n%s", len(v), v) }
	var in strings.Builder
	in.WriteString(frame(`{"jsonrpc":"2.0","id":1,"method":"initialize","params":{}}`))
	in.WriteString(frame(`{"jsonrpc":"2.0","method":"textDocument/didOpen","params":{"textDocument":{"uri":"file:///tmp/lsp_t.sb","text":"fn main() {\n    let x: Int = \"s\"\n}\n"}}}`))
	in.WriteString(frame(`{"jsonrpc":"2.0","method":"textDocument/didChange","params":{"textDocument":{"uri":"file:///tmp/lsp_t.sb"},"contentChanges":[{"text":"fn main() {\n    println(1)\n}\n"}]}}`))
	in.WriteString(frame(`{"jsonrpc":"2.0","id":2,"method":"shutdown"}`))
	in.WriteString(frame(`{"jsonrpc":"2.0","method":"exit"}`))
	var out strings.Builder
	if code := cmdLSP(strings.NewReader(in.String()), &out); code != 0 {
		t.Fatalf("exit %d", code)
	}
	o := out.String()
	for _, want := range []string{`"textDocumentSync"`, `"code":"E0210"`, `"line":1`, `"diagnostics":[]`} {
		if !strings.Contains(o, want) {
			t.Errorf("missing %s in:\n%s", want, o)
		}
	}
}

func TestStdlibReferenceIsCurrent(t *testing.T) {
	b, err := os.ReadFile("../../docs/stdlib.md")
	if err != nil {
		t.Fatal(err)
	}
	if string(b) != referenceDoc() {
		t.Fatal("docs/stdlib.md is out of date: run `go run ./cmd/sable doc reference > docs/stdlib.md`")
	}
}

func TestExplain(t *testing.T) {
	var b strings.Builder
	if code := cmdExplain([]string{"E0210"}, &b); code != 0 || !strings.Contains(b.String(), "type mismatch") {
		t.Fatalf("E0210: exit %d, output %q", code, b.String())
	}
	b.Reset()
	if code := cmdExplain([]string{"e0003"}, &b); code != 0 || !strings.Contains(b.String(), "unterminated string") {
		t.Fatalf("range lookup e0003: exit %d, output %q", code, b.String())
	}
	b.Reset()
	if code := cmdExplain([]string{"E9999"}, &b); code != 1 {
		t.Fatalf("unknown code should exit 1, got %d", code)
	}
}
