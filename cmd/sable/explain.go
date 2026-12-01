package main

import (
	"fmt"
	"io"
	"regexp"
	"strconv"
	"strings"

	"github.com/raktim94/sable/docs"
)

var codeRe = regexp.MustCompile(`E\d{4}`)

// explainCode looks a diagnostic code up in the diagnostics table. A row's first cell may list codes
// ("E0211 / E0212"), or a range ("E0001-E0004").
func explainCode(table, code string) (cells []string, ok bool) {
	want, err := strconv.Atoi(strings.TrimPrefix(code, "E"))
	if err != nil {
		return nil, false
	}
	for _, line := range strings.Split(table, "\n") {
		if !strings.HasPrefix(line, "| E") {
			continue
		}
		parts := strings.Split(strings.Trim(line, "| "), "|")
		if len(parts) < 3 {
			continue
		}
		first := strings.TrimSpace(parts[0])
		found := codeRe.FindAllString(first, -1)
		for _, f := range found {
			if f == code {
				ok = true
			}
		}
		if strings.Contains(first, "-") && len(found) == 2 {
			lo, _ := strconv.Atoi(found[0][1:])
			hi, _ := strconv.Atoi(found[1][1:])
			if want >= lo && want <= hi {
				ok = true
			}
		}
		if ok {
			for _, p := range parts {
				cells = append(cells, strings.TrimSpace(p))
			}
			return cells, true
		}
	}
	return nil, false
}

func cmdExplain(args []string, w io.Writer) int {
	if len(args) != 1 {
		fmt.Fprintln(w, "usage: sable explain E0210")
		return 2
	}
	code := strings.ToUpper(args[0])
	cells, ok := explainCode(docs.Diagnostics, code)
	if !ok {
		fmt.Fprintf(w, "sable: unknown diagnostic code %s (see docs/diagnostics.md)\n", args[0])
		return 1
	}
	fmt.Fprintf(w, "%s (%s)\n\n%s\n", code, cells[1], cells[2])
	if cells[0] != code {
		fmt.Fprintf(w, "\nDocumented together with: %s\n", cells[0])
	}
	if long := explainLong(docs.Explain, code); long != "" {
		fmt.Fprintf(w, "\n%s\n", long)
	}
	fmt.Fprintln(w, "\nAll codes: https://github.com/Raktim94/sable/blob/main/docs/diagnostics.md")
	return 0
}

// explainLong returns the section of explain.md for code (without its heading), or "".
func explainLong(md, code string) string {
	parts := strings.Split("\n"+md, "\n## ")
	for _, p := range parts[1:] {
		head, body, _ := strings.Cut(p, "\n")
		if strings.TrimSpace(head) == code {
			return strings.TrimSpace(body)
		}
	}
	return ""
}
