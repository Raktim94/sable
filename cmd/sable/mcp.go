package main

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"github.com/raktim94/sable/internal/compiler"
	"github.com/raktim94/sable/internal/format"
)

// sable mcp: a Model Context Protocol server on stdin/stdout (newline-delimited JSON-RPC 2.0) that gives an AI
// agent the compiler as tools: check (diagnostics with fixes), run, test, format, explain and doc. Nothing but
// protocol messages may be written to stdout.

type rpcRequest struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id,omitempty"`
	Method  string          `json:"method"`
	Params  json.RawMessage `json:"params,omitempty"`
}

type rpcError struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
}

type rpcResponse struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id"`
	Result  any             `json:"result,omitempty"`
	Error   *rpcError       `json:"error,omitempty"`
}

type toolDef struct {
	Name        string         `json:"name"`
	Description string         `json:"description"`
	InputSchema map[string]any `json:"inputSchema"`
}

func strProp(desc string) map[string]any {
	return map[string]any{"type": "string", "description": desc}
}

var sourceProps = map[string]any{
	"source": strProp("Sable source text. Use this or `path`."),
	"path":   strProp("Path of a .sb file on disk. Use this or `source`."),
}

func schema(props map[string]any, extra map[string]any) map[string]any {
	all := map[string]any{}
	for k, v := range props {
		all[k] = v
	}
	for k, v := range extra {
		all[k] = v
	}
	return map[string]any{"type": "object", "properties": all}
}

var mcpTools = []toolDef{
	{"sable_check", "Type-check Sable source and return diagnostics as JSON: code, span, message, expected/actual, help, and machine-applicable `fixes` (byte-offset edits). Fix errors by their code and help.", schema(sourceProps, nil)},
	{"sable_run", "Compile Sable source to a native executable and run it. Returns stdout, stderr and the exit code (101 = panic). Compile errors come back as diagnostics instead.", schema(sourceProps, map[string]any{
		"stdin":           strProp("Text to feed to the program's standard input."),
		"args":            map[string]any{"type": "array", "items": map[string]any{"type": "string"}, "description": "Command-line arguments."},
		"timeout_seconds": map[string]any{"type": "number", "description": "Kill the program after this many seconds (default 10, maximum 60)."},
	})},
	{"sable_test", "Run the test_* functions of *_test.sb files under a directory or file path and return the report.", schema(nil, map[string]any{"path": strProp("Directory or *_test.sb file (default: current directory).")})},
	{"sable_format", "Format Sable source text the canonical way and return it.", schema(nil, map[string]any{"source": strProp("Sable source text.")})},
	{"sable_explain", "Explain a diagnostic code (for example E0210): what it means, a failing example and the fix.", schema(nil, map[string]any{"code": strProp("A code such as E0210 or W0001.")})},
	{"sable_doc", "List the standard library: signatures and comments. Give a module such as `std/json`, or `all`.", schema(nil, map[string]any{"module": strProp("Module name or `all` (default `all`).")})},
}

func cmdMCP(in io.Reader, out io.Writer) int {
	sc := bufio.NewScanner(in)
	sc.Buffer(make([]byte, 1<<20), 16<<20)
	enc := json.NewEncoder(out)
	send := func(r rpcResponse) {
		r.JSONRPC = "2.0"
		enc.Encode(r)
	}
	for sc.Scan() {
		line := bytes.TrimSpace(sc.Bytes())
		if len(line) == 0 {
			continue
		}
		var req rpcRequest
		if err := json.Unmarshal(line, &req); err != nil {
			send(rpcResponse{ID: json.RawMessage("null"), Error: &rpcError{-32700, "parse error"}})
			continue
		}
		isNote := len(req.ID) == 0
		switch req.Method {
		case "initialize":
			var p struct {
				ProtocolVersion string `json:"protocolVersion"`
			}
			json.Unmarshal(req.Params, &p)
			if p.ProtocolVersion == "" {
				p.ProtocolVersion = "2024-11-05"
			}
			send(rpcResponse{ID: req.ID, Result: map[string]any{
				"protocolVersion": p.ProtocolVersion,
				"capabilities":    map[string]any{"tools": map[string]any{}},
				"serverInfo":      map[string]any{"name": "sable", "version": version},
				"instructions":    "Sable compiles .sb to native Linux executables. Call sable_check first, fix errors by code and help (apply `fixes` when present), then sable_run or sable_test.",
			}})
		case "ping":
			send(rpcResponse{ID: req.ID, Result: map[string]any{}})
		case "tools/list":
			send(rpcResponse{ID: req.ID, Result: map[string]any{"tools": mcpTools}})
		case "tools/call":
			var p struct {
				Name      string          `json:"name"`
				Arguments json.RawMessage `json:"arguments"`
			}
			if err := json.Unmarshal(req.Params, &p); err != nil {
				send(rpcResponse{ID: req.ID, Error: &rpcError{-32602, "bad params"}})
				continue
			}
			text, isErr, known := callTool(p.Name, p.Arguments)
			if !known {
				send(rpcResponse{ID: req.ID, Error: &rpcError{-32602, "unknown tool " + p.Name}})
				continue
			}
			send(rpcResponse{ID: req.ID, Result: map[string]any{"content": []map[string]any{{"type": "text", "text": text}}, "isError": isErr}})
		default:
			if !isNote {
				send(rpcResponse{ID: req.ID, Error: &rpcError{-32601, "method not found: " + req.Method}})
			}
		}
	}
	return 0
}

// toolSource resolves the `source` / `path` arguments to a file name and its text.
func toolSource(a map[string]any) (name, src string, err error) {
	if s, ok := a["source"].(string); ok && s != "" {
		return "snippet.sb", s, nil
	}
	if p, ok := a["path"].(string); ok && p != "" {
		b, err := os.ReadFile(p)
		return p, string(b), err
	}
	return "", "", fmt.Errorf("give `source` or `path`")
}

func diagJSON(ds *compiler.Diagnostics) string {
	var b bytes.Buffer
	ds.WriteJSON(&b)
	return b.String()
}

// callTool runs one tool; it returns the text result, whether it is an error, and whether the tool exists.
func callTool(name string, raw json.RawMessage) (text string, isErr bool, known bool) {
	var a map[string]any
	if len(raw) > 0 {
		json.Unmarshal(raw, &a)
	}
	if a == nil {
		a = map[string]any{}
	}
	switch name {
	case "sable_check":
		file, src, err := toolSource(a)
		if err != nil {
			return err.Error(), true, true
		}
		_, ds := compiler.Frontend(file, src)
		return diagJSON(ds), ds.HasErrors(), true
	case "sable_run":
		file, src, err := toolSource(a)
		if err != nil {
			return err.Error(), true, true
		}
		dir, _ := os.MkdirTemp("", "sable-mcp-")
		defer os.RemoveAll(dir)
		exe := filepath.Join(dir, "prog")
		ds, err := compiler.Build(file, src, exe, "")
		if err != nil {
			return err.Error(), true, true
		}
		if ds.HasErrors() {
			return diagJSON(ds), true, true
		}
		secs := 10.0
		if v, ok := a["timeout_seconds"].(float64); ok && v > 0 {
			secs = v
		}
		if secs > 60 {
			secs = 60
		}
		ctx, cancel := context.WithTimeout(context.Background(), time.Duration(secs*float64(time.Second)))
		defer cancel()
		var args []string
		if l, ok := a["args"].([]any); ok {
			for _, x := range l {
				args = append(args, fmt.Sprint(x))
			}
		}
		cmd := exec.CommandContext(ctx, exe, args...)
		if s, ok := a["stdin"].(string); ok {
			cmd.Stdin = strings.NewReader(s)
		}
		var so, se limitedBuffer
		cmd.Stdout, cmd.Stderr = &so, &se
		runErr := cmd.Run()
		code := 0
		timedOut := ctx.Err() != nil
		if ee, ok := runErr.(*exec.ExitError); ok {
			code = ee.ExitCode()
		} else if runErr != nil && !timedOut {
			return runErr.Error(), true, true
		}
		res := map[string]any{"exit_code": code, "stdout": so.String(), "stderr": se.String(), "timed_out": timedOut}
		if len(ds.List) > 0 {
			res["warnings"] = json.RawMessage(diagJSON(ds))
		}
		b, _ := json.MarshalIndent(res, "", "  ")
		return string(b), code != 0 || timedOut, true
	case "sable_test":
		path := "."
		if p, ok := a["path"].(string); ok && p != "" {
			path = p
		}
		self, err := os.Executable()
		if err != nil {
			return err.Error(), true, true
		}
		ctx, cancel := context.WithTimeout(context.Background(), 120*time.Second)
		defer cancel()
		cmd := exec.CommandContext(ctx, self, "test", path)
		var all limitedBuffer
		cmd.Stdout, cmd.Stderr = &all, &all
		err = cmd.Run()
		return all.String(), err != nil, true
	case "sable_format":
		src, _ := a["source"].(string)
		if src == "" {
			return "give `source`", true, true
		}
		return format.Source(src), false, true
	case "sable_explain":
		code, _ := a["code"].(string)
		var b strings.Builder
		rc := cmdExplain([]string{code}, &b)
		return b.String(), rc != 0, true
	case "sable_doc":
		mod, _ := a["module"].(string)
		if mod == "" {
			mod = "all"
		}
		var b strings.Builder
		rc := cmdDoc([]string{mod}, &b)
		return b.String(), rc != 0, true
	}
	return "", false, false
}

// limitedBuffer keeps at most 64 KiB of output (a program that prints forever must not exhaust memory).
type limitedBuffer struct {
	buf bytes.Buffer
}

const maxToolOutput = 64 << 10

func (l *limitedBuffer) Write(p []byte) (int, error) {
	if room := maxToolOutput - l.buf.Len(); room > 0 {
		if len(p) > room {
			l.buf.Write(p[:room])
			l.buf.WriteString("\n... output truncated ...")
		} else {
			l.buf.Write(p)
		}
	}
	return len(p), nil
}

func (l *limitedBuffer) String() string { return l.buf.String() }
