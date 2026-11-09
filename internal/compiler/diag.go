package compiler

import (
	"encoding/json"
	"fmt"
	"io"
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
}

func (d Diagnostic) Error() string {
	return fmt.Sprintf("%s:%d:%d: error[%s]: %s", d.File, d.Start.Line, d.Start.Col, d.Code, d.Message)
}

// Diagnostics collects errors; the checker keeps going after the first error.
type Diagnostics struct {
	File string
	List []Diagnostic
}

func (ds *Diagnostics) add(code, cat string, s, e Pos, msg string) *Diagnostic {
	ds.List = append(ds.List, Diagnostic{Code: code, Category: cat, File: ds.File, Start: s, End: e, Message: msg})
	return &ds.List[len(ds.List)-1]
}

func (ds *Diagnostics) HasErrors() bool { return len(ds.List) > 0 }

// WriteText prints human-readable diagnostics.
func (ds *Diagnostics) WriteText(w io.Writer) {
	for _, d := range ds.List {
		fmt.Fprintln(w, d.Error())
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
