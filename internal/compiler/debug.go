package compiler

import (
	"fmt"
	"strings"
)

// debugBody returns the Sable source of the body of debug_string<T> for the type t. Each component is rendered by a
// call to debug_string again, so the checker instantiates (and generates) one function per distinct component type.
func (c *Checker) debugBody(t Type) string {
	if t.Opt {
		return "{\n    let r = if let v = x { \"Some(\" + debug_string(v) + \")\" } else { \"none\" }\n    r\n}"
	}
	switch t.Kind {
	case TInt, TFloat, TBool:
		return "{\n    \"${x}\"\n}"
	case TString:
		return "{\n    \"\\\"\" + x + \"\\\"\"\n}"
	case TArray, TEmptyArr:
		return "{\n    let parts: [String] = []\n    for e in x {\n        parts.push(debug_string(e))\n    }\n    \"[\" + join_strings(parts, \", \") + \"]\"\n}"
	case TMap:
		k, _ := t.kv()
		sorter := "dbg_sort_ints"
		if k.Kind == TString {
			sorter = "dbg_sort_strs"
		}
		return "{\n    let parts: [String] = []\n    for k in " + sorter + "(keys(x)) {\n        parts.push(debug_string(k) + \": \" + debug_string(x[k]))\n    }\n    \"{\" + join_strings(parts, \", \") + \"}\"\n}"
	case TStruct:
		sd := c.structs[t.Name]
		if sd == nil {
			return "{\n    \"?\"\n}"
		}
		info, generic := instInfos[t.Name]
		if generic && strings.HasPrefix(info.base, "Tuple") {
			var parts []string
			for i := range sd.Fields {
				parts = append(parts, fmt.Sprintf("debug_string(x._%d)", i))
			}
			return "{\n    \"(\" + " + strings.Join(parts, " + \", \" + ") + " + \")\"\n}"
		}
		name := t.Name
		if generic {
			name = info.base
		}
		if len(sd.Fields) == 0 {
			return fmt.Sprintf("{\n    %q\n}", name+" {}")
		}
		var b strings.Builder
		fmt.Fprintf(&b, "{\n    %q", name+" { ")
		for i, f := range sd.Fields {
			sep := ""
			if i > 0 {
				sep = ", "
			}
			fmt.Fprintf(&b, " + %q + debug_string(x.%s)", sep+f.Name+": ", f.Name)
		}
		b.WriteString(" + \" }\"\n}")
		return b.String()
	case TEnum:
		ed := c.enums[t.Name]
		if ed == nil {
			return "{\n    \"?\"\n}"
		}
		var b strings.Builder
		b.WriteString("{\n    let r = match x {\n")
		for _, v := range ed.Variants {
			if len(v.Tys) == 0 && len(v.Fields) == 0 {
				fmt.Fprintf(&b, "        %s => %q\n", v.Name, v.Name)
				continue
			}
			n := len(v.Fields)
			if n == 0 {
				n = len(v.Tys)
			}
			var binds, parts []string
			for i := 0; i < n; i++ {
				binds = append(binds, fmt.Sprintf("a%d", i))
				parts = append(parts, fmt.Sprintf("debug_string(a%d)", i))
			}
			fmt.Fprintf(&b, "        %s(%s) => %q + %s + \")\"\n", v.Name, strings.Join(binds, ", "), v.Name+"(", strings.Join(parts, " + \", \" + "))
		}
		b.WriteString("    }\n    r\n}")
		return b.String()
	case TResult:
		return "{\n    let r = if let v = x { \"ok(\" + debug_string(v) + \")\" } else e { \"error(\" + err_msg(e) + \")\" }\n    r\n}"
	case TError:
		return "{\n    \"error(\" + err_msg(x) + \")\"\n}"
	case TUnit:
		return "{\n    \"()\"\n}"
	}
	return "{\n    \"<fn>\"\n}"
}

// genDebugBody replaces the stub body of an instance of debug_string with source generated for its type argument.
func (c *Checker) genDebugBody(fn *FuncDecl, t Type) {
	src := "fn debug_string(x: Int) -> String " + c.debugBody(t) + "\n"
	ds := &Diagnostics{File: fn.File}
	f := Parse(Lex(src, ds), ds)
	if ds.HasErrors() || len(f.Funcs) != 1 {
		panic("internal error: generated debug_string body does not parse for " + t.String() + ":\n" + src)
	}
	fn.Body = f.Funcs[0].Body
}
