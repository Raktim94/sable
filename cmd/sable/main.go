// Command sable is the Sable compiler driver.
package main

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"github.com/raktim94/sable/internal/compiler"
)

const usage = `sable 0.1.0-dev

usage:
  sable check [--json] file.sb     type-check only
  sable build [-g] [-o out] file.sb   compile to a native executable (-g: stack traces on panics)
  sable run [-g] file.sb [args...]    build to a temp file and run it
  sable asm file.sb                print generated x86-64 assembly
`

func main() {
	if len(os.Args) < 3 {
		fmt.Fprint(os.Stderr, usage)
		os.Exit(2)
	}
	cmd, args := os.Args[1], os.Args[2:]
	jsonOut := false
	debug := false
	out := ""
	var rest []string
	for i := 0; i < len(args); i++ {
		switch {
		case args[i] == "--json":
			jsonOut = true
		case args[i] == "-g":
			debug = true
		case args[i] == "-o" && i+1 < len(args):
			out = args[i+1]
			i++
		default:
			rest = append(rest, args[i])
		}
	}
	if len(rest) == 0 {
		fmt.Fprint(os.Stderr, usage)
		os.Exit(2)
	}
	file := rest[0]
	srcB, err := os.ReadFile(file)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(2)
	}
	src := string(srcB)
	report := func(ds *compiler.Diagnostics) {
		if jsonOut {
			ds.WriteJSON(os.Stdout)
		} else {
			ds.WriteText(os.Stderr)
			fmt.Fprintf(os.Stderr, "%d error(s)\n", len(ds.List))
		}
	}
	switch cmd {
	case "check":
		_, ds := compiler.Frontend(file, src)
		if jsonOut || ds.HasErrors() {
			report(ds)
		}
		if ds.HasErrors() {
			os.Exit(1)
		}
	case "asm":
		asm, ds := compiler.EmitAsm(file, src)
		if ds.HasErrors() {
			report(ds)
			os.Exit(1)
		}
		fmt.Print(asm)
	case "build", "run":
		target := out
		if cmd == "run" {
			d, _ := os.MkdirTemp("", "sable-run-")
			defer os.RemoveAll(d)
			target = filepath.Join(d, "prog")
		} else if target == "" {
			target = strings.TrimSuffix(filepath.Base(file), filepath.Ext(file))
		}
		ds, err := compiler.BuildOpts(file, src, target, "", compiler.Options{Debug: debug})
		if err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(3)
		}
		if ds.HasErrors() {
			report(ds)
			os.Exit(1)
		}
		if cmd == "run" {
			c := exec.Command(target, rest[1:]...)
			c.Stdin, c.Stdout, c.Stderr = os.Stdin, os.Stdout, os.Stderr
			if err := c.Run(); err != nil {
				if ee, ok := err.(*exec.ExitError); ok {
					os.Exit(ee.ExitCode())
				}
				os.Exit(3)
			}
		}
	default:
		fmt.Fprint(os.Stderr, usage)
		os.Exit(2)
	}
}
