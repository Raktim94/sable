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
	inRaw := false // inside a multi-line `raw string`: lines are copied verbatim
	for _, raw := range lines {
		if inRaw {
			if blank > 0 {
				for ; blank > 0; blank-- {
					out = append(out, "")
				}
			}
			out = append(out, raw)
			inRaw = rawOpenAfter(raw, true)
			continue
		}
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
		inRaw = rawOpenAfter(line, false)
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

// rawOpenAfter reports whether a raw string (backticks) is still open at the end of line, given the state at its start.
func rawOpenAfter(line string, open bool) bool {
	inStr := false
	for i := 0; i < len(line); i++ {
		c := line[i]
		switch {
		case open:
			if c == '`' {
				open = false
			}
		case inStr:
			if c == '\\' {
				i++
			} else if c == '"' {
				inStr = false
			}
		case c == '"':
			inStr = true
		case c == '`':
			open = true
		case c == '/' && i+1 < len(line) && line[i+1] == '/':
			return false
		case c == '\'':
			if j := charLitEnd(line, i); j > 0 {
				i = j
			}
		}
	}
	return open
}

// charLitEnd returns the index of the closing quote of a character literal starting at i, or -1.
func charLitEnd(line string, i int) int {
	for j := i + 2; j < len(line) && j <= i+6; j++ {
		if line[j] == '\'' && line[j-1] != '\\' {
			return j
		}
		if line[j] == '\'' && j-2 > i && line[j-2] == '\\' { // '\\'
			return j
		}
	}
	return -1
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
		case '`': // a raw string that opens (and maybe closes) on this line: skip to its end
			leading = false
			j := strings.IndexByte(line[i+1:], '`')
			if j < 0 {
				return
			}
			i += j + 1
		case '\'':
			leading = false
			if j := charLitEnd(line, i); j > 0 {
				i = j
			}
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
