package main

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/raktim94/sable/docs"
	"github.com/raktim94/sable/internal/compiler"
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

// TestExplainExamples: every long-form explanation has a `bad` example that reports exactly its code and a
// `fixed` example that compiles, so the explanations cannot rot.
func TestExplainExamples(t *testing.T) {
	sections := strings.Split("\n"+docs.Explain, "\n## ")[1:]
	if len(sections) < 20 {
		t.Fatalf("only %d explanations", len(sections))
	}
	block := regexp.MustCompile("(?s)```(bad|fixed)\\n(.*?)```")
	for _, sec := range sections {
		code, body, _ := strings.Cut(sec, "\n")
		code = strings.TrimSpace(code)
		if _, ok := explainCode(docs.Diagnostics, code); !ok {
			t.Errorf("%s: explained but not in diagnostics.md", code)
		}
		seen := map[string]bool{}
		for _, m := range block.FindAllStringSubmatch(body, -1) {
			seen[m[1]] = true
			_, ds := compiler.Frontend(code+"_"+m[1]+".sb", m[2])
			var got []string
			for _, d := range ds.List {
				if d.Severity == "" {
					got = append(got, d.Code)
				}
			}
			if m[1] == "bad" {
				found := false
				for _, g := range got {
					found = found || g == code
				}
				if !found {
					t.Errorf("%s: bad example gives %v", code, got)
				}
			} else if len(got) > 0 {
				t.Errorf("%s: fixed example gives %v", code, got)
			}
		}
		if !seen["bad"] || !seen["fixed"] {
			t.Errorf("%s: needs a bad and a fixed example", code)
		}
	}
}

// TestMCP drives `sable mcp` through a short session: handshake, tool list, and every tool once.
func TestMCP(t *testing.T) {
	call := func(id int, tool, args string) string {
		return fmt.Sprintf(`{"jsonrpc":"2.0","id":%d,"method":"tools/call","params":{"name":%q,"arguments":%s}}`, id, tool, args)
	}
	lines := []string{
		`{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2025-03-26"}}`,
		`{"jsonrpc":"2.0","method":"notifications/initialized"}`,
		`{"jsonrpc":"2.0","id":2,"method":"tools/list"}`,
		call(3, "sable_run", `{"source":"fn main() { println(40 + 2) }"}`),
		call(4, "sable_check", `{"source":"fn main() {\n let n = 1\n n = 2\n}"}`),
		call(5, "sable_format", `{"source":"fn main() {\nprintln(1)\n}"}`),
		call(6, "sable_explain", `{"code":"E0210"}`),
		call(7, "sable_doc", `{"module":"std/set"}`),
		call(8, "sable_run", `{"source":"fn main() { while true { } }","timeout_seconds":1}`),
		call(9, "sable_run", `{"source":"fn main() { println(undefined_name) }"}`),
		call(10, "nope", `{}`),
		`{"jsonrpc":"2.0","id":11,"method":"bogus"}`,
		`not json`,
	}
	var out strings.Builder
	if rc := cmdMCP(strings.NewReader(strings.Join(lines, "\n")+"\n"), &out); rc != 0 {
		t.Fatalf("exit %d", rc)
	}
	resp := map[int]map[string]any{}
	for _, l := range strings.Split(strings.TrimSpace(out.String()), "\n") {
		var m map[string]any
		if err := json.Unmarshal([]byte(l), &m); err != nil {
			t.Fatalf("stdout carries a non-JSON line %q", l)
		}
		if id, ok := m["id"].(float64); ok {
			resp[int(id)] = m
		}
	}
	text := func(id int) (string, bool) {
		r, _ := resp[id]["result"].(map[string]any)
		c, _ := r["content"].([]any)
		if len(c) == 0 {
			return "", false
		}
		isErr, _ := r["isError"].(bool)
		return c[0].(map[string]any)["text"].(string), isErr
	}
	if r := resp[1]["result"].(map[string]any); r["serverInfo"].(map[string]any)["name"] != "sable" || r["protocolVersion"] != "2025-03-26" {
		t.Errorf("initialize: %v", r)
	}
	if tools := resp[2]["result"].(map[string]any)["tools"].([]any); len(tools) != 6 {
		t.Errorf("want 6 tools, got %d", len(tools))
	}
	if s, bad := text(3); bad || !strings.Contains(s, `"stdout": "42\n"`) {
		t.Errorf("run: %s", s)
	}
	if s, bad := text(4); !bad || !strings.Contains(s, "E0220") || !strings.Contains(s, `"fixes"`) {
		t.Errorf("check: %s", s)
	}
	if s, _ := text(5); !strings.Contains(s, "\n    println(1)\n") {
		t.Errorf("format: %q", s)
	}
	if s, _ := text(6); !strings.Contains(s, "type mismatch") {
		t.Errorf("explain: %q", s)
	}
	if s, _ := text(7); !strings.Contains(s, "set_new") {
		t.Errorf("doc: %q", s)
	}
	if s, bad := text(8); !bad || !strings.Contains(s, `"timed_out": true`) {
		t.Errorf("timeout: %s", s)
	}
	if s, bad := text(9); !bad || !strings.Contains(s, "E0213") {
		t.Errorf("compile error: %s", s)
	}
	if resp[10]["error"] == nil || resp[11]["error"] == nil {
		t.Errorf("unknown tool/method must be JSON-RPC errors: %v %v", resp[10], resp[11])
	}
}

// TestLSPNavigation: hover, go-to-definition, completion and outline over a small program.
func TestLSPNavigation(t *testing.T) {
	frame := func(v string) string { return fmt.Sprintf("Content-Length: %d\r\n\r\n%s", len(v), v) }
	src := "// Adds one.\nfn inc(n: Int) -> Int {\n    let m = n + 1\n    m\n}\n\nstruct P { x: Int }\n\nfn main() {\n    let r = inc(2)\n    println(r)\n}\n"
	srcJSON, _ := json.Marshal(src)
	uri := "file:///tmp/lsp_nav.sb"
	at := func(id int, method string, line, char int) string {
		return frame(fmt.Sprintf(`{"jsonrpc":"2.0","id":%d,"method":%q,"params":{"textDocument":{"uri":%q},"position":{"line":%d,"character":%d}}}`, id, method, uri, line, char))
	}
	var in strings.Builder
	in.WriteString(frame(`{"jsonrpc":"2.0","id":1,"method":"initialize","params":{}}`))
	in.WriteString(frame(fmt.Sprintf(`{"jsonrpc":"2.0","method":"textDocument/didOpen","params":{"textDocument":{"uri":%q,"text":%s}}}`, uri, srcJSON)))
	in.WriteString(at(2, "textDocument/hover", 9, 13))      // `inc` in inc(2)
	in.WriteString(at(3, "textDocument/hover", 10, 13))     // `r` in println(r)
	in.WriteString(at(4, "textDocument/definition", 9, 13)) // jump to fn inc
	in.WriteString(at(5, "textDocument/completion", 10, 4))
	in.WriteString(at(6, "textDocument/documentSymbol", 0, 0))
	in.WriteString(frame(`{"jsonrpc":"2.0","id":7,"method":"shutdown"}`))
	in.WriteString(frame(`{"jsonrpc":"2.0","method":"exit"}`))
	var out strings.Builder
	if code := cmdLSP(strings.NewReader(in.String()), &out); code != 0 {
		t.Fatalf("exit %d", code)
	}
	o := out.String()
	for _, want := range []string{
		`"hoverProvider":true`,
		"fn inc(n: Int)", "Adds one.", // hover with signature and doc comment
		"r: Int",                                                               // hover on a local
		`"start":{"character":3,"line":1}`,                                     // definition at `inc` on line 2
		`"label":"inc"`, `"label":"r"`, `"label":"match"`, `"label":"println"`, // completion
		`"name":"P"`, `"name":"main"`, // outline
	} {
		if !strings.Contains(o, want) {
			t.Errorf("missing %s in:\n%s", want, o)
		}
	}
}
