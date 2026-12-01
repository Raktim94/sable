package compiler

import (
	"encoding/json"
	"fmt"
	"io"
	"strings"
)

// Pos is a source position (1-based line/column, 0-based byte offset).
type Pos struct {
	Off  int `json:"off"`
	Line int `json:"line"`
	Col  int `json:"col"`
}

// Diagnostic is a machine-readable compiler message. Every diagnostic has a
// stable code (see docs/diagnostics.md), exact source range, and optional
// expected/actual types and help text.
type Diagnostic struct {
	Code     string `json:"code"`
	Category string `json:"category"` // syntax | type | name | mutability | resolution
	File     string `json:"file"`
	Start    Pos    `json:"start"`
	End      Pos    `json:"end"`
	Message  string `json:"message"`
	Expected string `json:"expected,omitempty"`
	Actual   string `json:"actual,omitempty"`
	Help     string `json:"help,omitempty"`
	Severity string `json:"severity,omitempty"` // "warning"; empty means error
	Fixes    []Fix  `json:"fixes,omitempty"`    // machine-applicable edits that resolve the diagnostic
}

// Fix is one safe, mechanical resolution of a diagnostic: apply all of its edits (non-overlapping, any order).
type Fix struct {
	Title string `json:"title"`
	Edits []Edit `json:"edits"`
}

// Edit replaces the source between Start and End (byte offsets) with Text.
type Edit struct {
	Start Pos    `json:"start"`
	End   Pos    `json:"end"`
	Text  string `json:"text"`
}

// IsWarning reports whether d is a non-fatal warning.
func (d Diagnostic) IsWarning() bool { return d.Severity == "warning" }

func (d Diagnostic) Error() string {
	kind := "error"
	if d.IsWarning() {
		kind = "warning"
	}
	return fmt.Sprintf("%s:%d:%d: %s[%s]: %s", d.File, d.Start.Line, d.Start.Col, kind, d.Code, d.Message)
}

// Diagnostics collects errors; the checker keeps going after the first error.
type Diagnostics struct {
	File    string
	List    []Diagnostic
	Sources map[string]string // file name -> source text, for snippets in text output
}

// SetSource records a file's text so text diagnostics can show the offending line.
func (ds *Diagnostics) SetSource(name, src string) {
	if ds.Sources == nil {
		ds.Sources = map[string]string{}
	}
	ds.Sources[name] = src
}

// snippet renders the source line of d with a caret underline, or "" if the source is unknown.
func (ds *Diagnostics) snippet(d Diagnostic) string {
	src, ok := ds.Sources[d.File]
	if !ok || d.Start.Line < 1 {
		return ""
	}
	lines := strings.Split(src, "\n")
	if d.Start.Line > len(lines) {
		return ""
	}
	line := strings.TrimRight(lines[d.Start.Line-1], "\r")
	col := d.Start.Col - 1
	if col < 0 || col > len(line) {
		col = 0
	}
	width := 1
	if d.End.Line == d.Start.Line && d.End.Col > d.Start.Col {
		width = d.End.Col - d.Start.Col
	} else if d.End.Line > d.Start.Line {
		width = len(line) - col
	}
	if width < 1 {
		width = 1
	}
	if col+width > len(line) && len(line) > col {
		width = len(line) - col
	}
	pad := make([]byte, col)
	for i := range pad {
		pad[i] = ' '
		if line[i] == '\t' {
			pad[i] = '\t'
		}
	}
	num := fmt.Sprint(d.Start.Line)
	gutter := strings.Repeat(" ", len(num))
	return fmt.Sprintf(" %s | %s\n %s | %s%s\n", num, line, gutter, pad, strings.Repeat("^", width))
}

func (ds *Diagnostics) add(code, cat string, s, e Pos, msg string) *Diagnostic {
	ds.List = append(ds.List, Diagnostic{Code: code, Category: cat, File: ds.File, Start: s, End: e, Message: msg})
	return &ds.List[len(ds.List)-1]
}

// warn records a non-fatal warning; it never makes a build fail.
func (ds *Diagnostics) warn(code, cat string, s, e Pos, msg string) *Diagnostic {
	d := ds.add(code, cat, s, e, msg)
	d.Severity = "warning"
	return d
}

// HasErrors reports whether any diagnostic is an error (warnings do not count).
func (ds *Diagnostics) HasErrors() bool { return ds.Errors() > 0 }

// Errors counts the error diagnostics.
func (ds *Diagnostics) Errors() int {
	n := 0
	for _, d := range ds.List {
		if !d.IsWarning() {
			n++
		}
	}
	return n
}

// Warnings counts the warning diagnostics.
func (ds *Diagnostics) Warnings() int { return len(ds.List) - ds.Errors() }

// WriteText prints human-readable diagnostics.
func (ds *Diagnostics) WriteText(w io.Writer) {
	for _, d := range ds.List {
		fmt.Fprintln(w, d.Error())
		io.WriteString(w, ds.snippet(d))
		if d.Expected != "" || d.Actual != "" {
			fmt.Fprintf(w, "    expected: %s, found: %s\n", d.Expected, d.Actual)
		}
		if d.Help != "" {
			fmt.Fprintf(w, "    help: %s\n", d.Help)
		}
	}
}

// WriteJSON prints diagnostics as a JSON document for tools and AI agents.
func (ds *Diagnostics) WriteJSON(w io.Writer) {
	out := struct {
		Version     int          `json:"version"`
		Diagnostics []Diagnostic `json:"diagnostics"`
	}{1, ds.List}
	if out.Diagnostics == nil {
		out.Diagnostics = []Diagnostic{}
	}
	enc := json.NewEncoder(w)
	enc.SetIndent("", "  ")
	enc.Encode(out)
}
