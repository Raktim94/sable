// Package format implements `sable fmt`: a conservative, idempotent whitespace formatter.
//
// It re-indents by bracket depth (4 spaces), removes trailing whitespace, collapses runs of blank
// lines to one, strips blank lines at the start and end of the file, and ends the file with a single
// newline. It never changes tokens, line breaks inside a statement, or comments, so it cannot change
// the meaning of a program.
package format

import "strings"

const indentUnit = "    "

// Source formats a Sable source file.
func Source(src string) string {
	src = strings.ReplaceAll(src, "\r\n", "\n")
	lines := strings.Split(src, "\n")
	var out []string
	depth := 0
	blank := 0
	for _, raw := range lines {
		line := strings.TrimSpace(raw)
		if line == "" {
			blank++
			continue
		}
		if blank > 0 && len(out) > 0 {
			prev := out[len(out)-1]
			afterOpen := strings.HasSuffix(prev, "{") || strings.HasSuffix(prev, "(") || strings.HasSuffix(prev, "[")
			beforeClose := line[0] == '}' || line[0] == ')' || line[0] == ']'
			if !afterOpen && !beforeClose {
				out = append(out, "")
			}
		}
		blank = 0
		opens, closes, leadClose := scan(line)
		d := depth - leadClose
		if d < 0 {
			d = 0
		}
		out = append(out, strings.Repeat(indentUnit, d)+line)
		depth += opens - closes
		if depth < 0 {
			depth = 0
		}
	}
	if len(out) == 0 {
		return ""
	}
	return strings.Join(out, "\n") + "\n"
}

// scan counts bracket opens/closes outside strings and comments, and the closers that start the line.
// Brackets inside a line that both opens and closes cancel out, so only the net effect reaches the caller.
func scan(line string) (opens, closes, leadClose int) {
	leading := true
	inStr := false
	for i := 0; i < len(line); i++ {
		c := line[i]
		if inStr {
			if c == '\\' {
				i++
			} else if c == '"' {
				inStr = false
			}
			continue
		}
		switch c {
		case '"':
			inStr = true
			leading = false
		case '/':
			if i+1 < len(line) && line[i+1] == '/' {
				return
			}
			leading = false
		case '{', '(', '[':
			opens++
			leading = false
		case '}', ')', ']':
			if leading {
				leadClose++
			}
			closes++
		case ' ', '\t':
		default:
			leading = false
		}
	}
	return
}
