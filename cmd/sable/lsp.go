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

	"github.com/raktim94/sable/internal/compiler"
)

// cmdLSP runs a minimal language server on stdin/stdout: live diagnostics (errors with exact ranges and help text)
// for open .sb files. No completion, hover or go-to-definition yet.
func cmdLSP(in io.Reader, out io.Writer) int {
	rd := bufio.NewReader(in)
	docs := map[string]string{} // uri -> text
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
		_, ds := compiler.Frontend(path, src)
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
			} `json:"params"`
		}
		if json.Unmarshal(body, &msg) != nil {
			continue
		}
		uri := msg.Params.TextDocument.URI
		switch msg.Method {
		case "initialize":
			send(map[string]any{"jsonrpc": "2.0", "id": msg.ID, "result": map[string]any{
				"capabilities": map[string]any{"textDocumentSync": map[string]any{"openClose": true, "change": 1, "save": map[string]any{"includeText": false}}},
				"serverInfo":   map[string]any{"name": "sable", "version": version},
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
