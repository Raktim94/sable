// Command sable is the Sable compiler driver.
package main

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"

	"github.com/raktim94/sable/internal/compiler"
)

// version is set at release time with -ldflags "-X main.version=...".
var version = "0.2.0"

const usage = `sable ` + "%s" + ` - a native, self-contained language (no gcc, no libc)

usage:
  sable new <name>                 create a project (main.sb, a library, a test)
  sable run [-g] file.sb [args]    build to a temp file and run it
  sable build [-g] [-o out] file.sb  compile to a static native executable (-g: stack traces on panics)
  sable test [-v] [path...]        run test_* functions in *_test.sb files (default: current directory)
  sable fmt [--check] [path...]    format .sb files in place (default: current directory)
  sable check [--json] file.sb     type-check only; --json gives machine-readable diagnostics
  sable asm file.sb                print the generated x86-64 assembly
  sable doc [module|all]           list the standard library (signatures and comments)
  sable explain E0210              describe a diagnostic code
  sable lsp                        language server on stdin/stdout (live diagnostics)
  sable mcp                        MCP server for AI agents on stdin/stdout (check, run, test, format, explain, doc)
  sable version

docs: https://github.com/Raktim94/sable (docs/tour.md)
`

func printUsage() { fmt.Fprintf(os.Stderr, usage, version) }

func main() {
	if len(os.Args) < 2 {
		printUsage()
		os.Exit(2)
	}
	cmd, args := os.Args[1], os.Args[2:]
	switch cmd {
	case "version", "--version", "-v":
		fmt.Println("sable", version)
		return
	case "help", "--help", "-h":
		printUsage()
		return
	case "new":
		os.Exit(cmdNew(args))
	case "fmt":
		os.Exit(cmdFmt(args))
	case "test":
		os.Exit(cmdTest(args))
	case "doc":
		os.Exit(cmdDoc(args, os.Stdout))
	case "explain":
		os.Exit(cmdExplain(args, os.Stdout))
	case "lsp":
		os.Exit(cmdLSP(os.Stdin, os.Stdout))
	case "mcp":
		os.Exit(cmdMCP(os.Stdin, os.Stdout))
	case "check", "asm", "build", "run":
		os.Exit(cmdCompile(cmd, args))
	}
	printUsage()
	os.Exit(2)
}

func cmdCompile(cmd string, args []string) int {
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
		printUsage()
		return 2
	}
	file := rest[0]
	srcB, err := os.ReadFile(file)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 2
	}
	src := string(srcB)
	report := func(ds *compiler.Diagnostics) {
		if jsonOut {
			ds.WriteJSON(os.Stdout)
		} else {
			ds.WriteText(os.Stderr)
			summary(ds)
		}
	}
	switch cmd {
	case "check":
		_, ds := compiler.Frontend(file, src)
		if jsonOut || len(ds.List) > 0 {
			report(ds)
		}
		if ds.HasErrors() {
			return 1
		}
	case "asm":
		asm, ds := compiler.EmitAsm(file, src)
		if len(ds.List) > 0 {
			report(ds)
		}
		if ds.HasErrors() {
			return 1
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
			return 3
		}
		if len(ds.List) > 0 {
			report(ds)
		}
		if ds.HasErrors() {
			return 1
		}
		if cmd == "run" {
			if runtime.GOOS != "linux" || runtime.GOARCH != "amd64" {
				fmt.Fprintf(os.Stderr, "sable run needs Linux x86-64 (this is %s/%s). The program was compiled; use `sable build -o app file.sb` and run it on a Linux x86-64 machine.\n", runtime.GOOS, runtime.GOARCH)
				return 3
			}
			c := exec.Command(target, rest[1:]...)
			c.Stdin, c.Stdout, c.Stderr = os.Stdin, os.Stdout, os.Stderr
			if err := c.Run(); err != nil {
				if ee, ok := err.(*exec.ExitError); ok {
					return ee.ExitCode()
				}
				return 3
			}
		}
	}
	return 0
}

// summary prints the "N error(s), M warning(s)" line after text diagnostics.
func summary(ds *compiler.Diagnostics) {
	switch e, w := ds.Errors(), ds.Warnings(); {
	case e > 0 && w > 0:
		fmt.Fprintf(os.Stderr, "%d error(s), %d warning(s)\n", e, w)
	case e > 0:
		fmt.Fprintf(os.Stderr, "%d error(s)\n", e)
	default:
		fmt.Fprintf(os.Stderr, "%d warning(s)\n", w)
	}
}
