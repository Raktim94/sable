package main

import (
	"bufio"
	"encoding/json"
	"fmt"
	"io"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/raktim94/sable/internal/compiler"
)

// cmdLSP runs a language server on stdin/stdout: live diagnostics (errors with exact ranges and help text), hover
// (signature, type, doc comment), go-to-definition, completion (keywords, built-ins, declarations, locals in scope)
// and the document outline, for open .sb files.
func cmdLSP(in io.Reader, out io.Writer) int {
	rd := bufio.NewReader(in)
	docs := map[string]string{} // uri -> text
	indexes := map[string]*compiler.Index{}
	send := func(v any) {
		b, _ := json.Marshal(v)
		fmt.Fprintf(out, "Content-Length: %d\r\n\r\n%s", len(b), b)
	}
	publish := func(uri string) {
		path := uriToPath(uri)
		src, ok := docs[uri]
		if !ok {
			send(map[string]any{"jsonrpc": "2.0", "method": "textDocument/publishDiagnostics", "params": map[string]any{"uri": uri, "diagnostics": []any{}}})
			return
		}
		ast, ds := compiler.Frontend(path, src)
		indexes[uri] = compiler.BuildIndex(ast, ds)
		diags := []any{}
		for _, d := range ds.List {
			if d.File != path {
				continue // errors in imported files show up when those files are opened
			}
			msg := d.Message
			if d.Help != "" {
				msg += "\nhelp: " + d.Help
			}
			sev := 1
			if d.IsWarning() {
				sev = 2
			}
			diags = append(diags, map[string]any{
				"range": map[string]any{
					"start": map[string]any{"line": max(d.Start.Line-1, 0), "character": max(d.Start.Col-1, 0)},
					"end":   map[string]any{"line": max(d.End.Line-1, 0), "character": max(d.End.Col-1, 0)},
				},
				"severity": sev, "code": d.Code, "source": "sable", "message": msg,
			})
		}
		send(map[string]any{"jsonrpc": "2.0", "method": "textDocument/publishDiagnostics", "params": map[string]any{"uri": uri, "diagnostics": diags}})
	}
	shutdown := false
	for {
		n := -1
		for {
			line, err := rd.ReadString('\n')
			if err != nil {
				return 0
			}
			line = strings.TrimRight(line, "\r\n")
			if line == "" {
				break
			}
			if v, ok := strings.CutPrefix(strings.ToLower(line), "content-length:"); ok {
				n, _ = strconv.Atoi(strings.TrimSpace(v))
			}
		}
		if n < 0 || n > 64<<20 {
			return 1
		}
		body := make([]byte, n)
		if _, err := io.ReadFull(rd, body); err != nil {
			return 0
		}
		var msg struct {
			ID     json.RawMessage `json:"id"`
			Method string          `json:"method"`
			Params struct {
				TextDocument struct {
					URI  string `json:"uri"`
					Text string `json:"text"`
				} `json:"textDocument"`
				ContentChanges []struct {
					Text string `json:"text"`
				} `json:"contentChanges"`
				Position struct {
					Line      int `json:"line"`
					Character int `json:"character"`
				} `json:"position"`
			} `json:"params"`
		}
		if json.Unmarshal(body, &msg) != nil {
			continue
		}
		uri := msg.Params.TextDocument.URI
		switch msg.Method {
		case "initialize":
			send(map[string]any{"jsonrpc": "2.0", "id": msg.ID, "result": map[string]any{
				"capabilities": map[string]any{
					"textDocumentSync":       map[string]any{"openClose": true, "change": 1, "save": map[string]any{"includeText": false}},
					"hoverProvider":          true,
					"definitionProvider":     true,
					"documentSymbolProvider": true,
					"completionProvider":     map[string]any{"triggerCharacters": []string{"."}},
				},
				"serverInfo": map[string]any{"name": "sable", "version": version},
			}})
		case "textDocument/didOpen":
			docs[uri] = msg.Params.TextDocument.Text
			publish(uri)
		case "textDocument/didChange":
			if k := len(msg.Params.ContentChanges); k > 0 {
				docs[uri] = msg.Params.ContentChanges[k-1].Text
				publish(uri)
			}
		case "textDocument/didSave":
			if b, err := os.ReadFile(uriToPath(uri)); err == nil && docs[uri] == "" {
				docs[uri] = string(b)
			}
			publish(uri)
		case "textDocument/didClose":
			delete(docs, uri)
			publish(uri)
		case "textDocument/hover", "textDocument/definition", "textDocument/completion", "textDocument/documentSymbol":
			send(map[string]any{"jsonrpc": "2.0", "id": msg.ID, "result": lspQuery(msg.Method, uri, docs[uri], indexes[uri], msg.Params.Position.Line, msg.Params.Position.Character)})
		case "shutdown":
			shutdown = true
			send(map[string]any{"jsonrpc": "2.0", "id": msg.ID, "result": nil})
		case "exit":
			if shutdown {
				return 0
			}
			return 1
		default:
			if len(msg.ID) > 0 && msg.Method != "" { // unknown request: answer "method not found"
				send(map[string]any{"jsonrpc": "2.0", "id": msg.ID, "error": map[string]any{"code": -32601, "message": "method not supported"}})
			}
		}
	}
}

func uriToPath(uri string) string {
	if u, err := url.Parse(uri); err == nil && u.Scheme == "file" {
		return filepath.FromSlash(u.Path)
	}
	return uri
}

// lspPos converts a 1-based compiler position to an LSP position.
func lspPos(p compiler.Pos) map[string]any {
	return map[string]any{"line": max(p.Line-1, 0), "character": max(p.Col-1, 0)}
}

// offsetAt converts an LSP line/character to a byte offset in src (characters counted as runes).
func offsetAt(src string, line, char int) int {
	off := 0
	for i := 0; i < line; i++ {
		n := strings.IndexByte(src[off:], '\n')
		if n < 0 {
			return len(src)
		}
		off += n + 1
	}
	for c := 0; c < char && off < len(src) && src[off] != '\n'; c++ {
		_, size := utf8.DecodeRuneInString(src[off:])
		off += size
	}
	return off
}

func isIdentByte(b byte) bool {
	return b == '_' || b >= '0' && b <= '9' || b >= 'a' && b <= 'z' || b >= 'A' && b <= 'Z'
}

// wordAt returns the identifier containing or ending at off, and its byte range.
func wordAt(src string, off int) (string, int, int) {
	if off > len(src) {
		off = len(src)
	}
	a, b := off, off
	for a > 0 && isIdentByte(src[a-1]) {
		a--
	}
	for b < len(src) && isIdentByte(src[b]) {
		b++
	}
	return src[a:b], a, b
}

// lspQuery answers hover, definition, completion and documentSymbol from the document's index.
func lspQuery(method, uri, src string, ix *compiler.Index, line, char int) any {
	if ix == nil {
		return nil
	}
	path := uriToPath(uri)
	off := offsetAt(src, line, char)
	switch method {
	case "textDocument/hover":
		word, a, b := wordAt(src, off)
		if word == "" {
			return nil
		}
		e := ix.Lookup(path, off, word)
		if e == nil {
			return nil
		}
		text := "```sable\n" + e.Detail + "\n```"
		if e.Doc != "" {
			text += "\n\n" + e.Doc
		}
		toPos := func(o int) map[string]any {
			l, c := 0, 0
			for i := 0; i < o && i < len(src); i++ {
				if src[i] == '\n' {
					l, c = l+1, 0
				} else if src[i]&0xC0 != 0x80 {
					c++
				}
			}
			return map[string]any{"line": l, "character": c}
		}
		return map[string]any{"contents": map[string]any{"kind": "markdown", "value": text}, "range": map[string]any{"start": toPos(a), "end": toPos(b)}}
	case "textDocument/definition":
		word, _, _ := wordAt(src, off)
		if word == "" {
			return nil
		}
		e := ix.Lookup(path, off, word)
		if e == nil {
			return nil
		}
		target := uri
		if e.File != path {
			if _, err := os.Stat(e.File); err != nil {
				return nil // embedded standard library: no file to open
			}
			abs, _ := filepath.Abs(e.File)
			target = (&url.URL{Scheme: "file", Path: filepath.ToSlash(abs)}).String()
		}
		return map[string]any{"uri": target, "range": map[string]any{"start": lspPos(e.Start), "end": lspPos(e.End)}}
	case "textDocument/completion":
		kinds := map[string]int{"function": 3, "struct": 22, "enum": 13, "variant": 20, "const": 21, "trait": 8, "variable": 6, "parameter": 6}
		items := []any{}
		seen := map[string]bool{}
		add := func(label string, kind int, detail string) {
			if !seen[label] {
				seen[label] = true
				items = append(items, map[string]any{"label": label, "kind": kind, "detail": detail})
			}
		}
		for _, l := range ix.Visible(path, off) {
			add(l.Name, kinds[l.Kind], l.Detail)
		}
		for _, d := range ix.Decls {
			if !strings.Contains(d.Name, "__") {
				add(d.Name, kinds[d.Kind], d.Detail)
			}
		}
		for _, k := range compiler.Keywords() {
			add(k, 14, "keyword")
		}
		for _, n := range compiler.BuiltinNames() {
			add(n, 3, "built-in")
		}
		return map[string]any{"isIncomplete": false, "items": items}
	case "textDocument/documentSymbol":
		kinds := map[string]int{"function": 12, "struct": 23, "enum": 10, "variant": 22, "const": 14, "trait": 11}
		syms := []any{}
		for _, d := range ix.Decls {
			if d.File != path || kinds[d.Kind] == 0 {
				continue
			}
			syms = append(syms, map[string]any{"name": d.Name, "kind": kinds[d.Kind], "detail": d.Detail,
				"location": map[string]any{"uri": uri, "range": map[string]any{"start": lspPos(d.Start), "end": lspPos(d.End)}}})
		}
		return syms
	}
	return nil
}
