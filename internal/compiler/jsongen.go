package compiler

import (
	"fmt"
	"strings"
)

// Automatic JSON: std/json declares `to_json<T>(x: T) -> Json` and `from_json<T>(j: Json) -> T!` as stubs; for
// each type they are instantiated with, the checker replaces the body with Sable source generated here (the same
// technique as debug_string). Components are converted by calling to_json / from_json again, so one function is
// generated per distinct component type.
//
// Encoding: Int -> number, Float -> number, Bool, String; T? -> value or null; [T] -> array; {String: V} -> object;
// struct -> object keyed by field name; tuple -> array; enum -> "Variant" for a unit variant, {"Variant": v} for one
// field and {"Variant": [a, b]} for several.

func jsonLit(s string) string { return fmt.Sprintf("%q", s) }

// variantArity is the number of payload fields of v.
func variantArity(v *Variant) int {
	if len(v.Fields) > 0 {
		return len(v.Fields)
	}
	return len(v.Tys)
}

func (c *Checker) toJSONBody(t Type) string {
	if t.Opt {
		return "{\n    let r = if let v = x { to_json(v) } else { JNull }\n    r\n}"
	}
	switch t.Kind {
	case TInt:
		if isSized(t) {
			return "{\n    JNum(int(x))\n}"
		}
		return "{\n    JNum(x)\n}"
	case TFloat:
		return "{\n    JFloat(x)\n}"
	case TBool:
		return "{\n    JBool(x)\n}"
	case TString:
		return "{\n    JStr(x)\n}"
	case TArray, TEmptyArr:
		return "{\n    let parts: [Json] = []\n    for e in x {\n        parts.push(to_json(e))\n    }\n    JArr(parts)\n}"
	case TMap:
		k, _ := t.kv()
		key := "k"
		if k.Kind != TString {
			key = "debug_string(k)"
		}
		return "{\n    let m: {String: Json} = {}\n    for k in keys(x) {\n        m[" + key + "] = to_json(x[k])\n    }\n    JObj(m)\n}"
	case TStruct:
		sd := c.structs[t.Name]
		if sd == nil {
			return "{\n    JNull\n}"
		}
		if info, ok := instInfos[t.Name]; ok && strings.HasPrefix(info.base, "Tuple") {
			var b strings.Builder
			b.WriteString("{\n    let parts: [Json] = []\n")
			for i := range sd.Fields {
				fmt.Fprintf(&b, "    parts.push(to_json(x._%d))\n", i)
			}
			b.WriteString("    JArr(parts)\n}")
			return b.String()
		}
		var b strings.Builder
		b.WriteString("{\n    let m: {String: Json} = {}\n")
		for _, f := range sd.Fields {
			fmt.Fprintf(&b, "    m[%s] = to_json(x.%s)\n", jsonLit(f.Name), f.Name)
		}
		b.WriteString("    JObj(m)\n}")
		return b.String()
	case TEnum:
		ed := c.enums[t.Name]
		if ed == nil {
			return "{\n    JNull\n}"
		}
		var b strings.Builder
		b.WriteString("{\n    let r = match x {\n")
		for _, v := range ed.Variants {
			n := variantArity(v)
			if n == 0 {
				fmt.Fprintf(&b, "        %s => JStr(%s)\n", v.Name, jsonLit(v.Name))
				continue
			}
			var binds, parts []string
			for i := 0; i < n; i++ {
				binds = append(binds, fmt.Sprintf("a%d", i))
				parts = append(parts, fmt.Sprintf("to_json(a%d)", i))
			}
			payload := parts[0]
			if n > 1 {
				payload = "JArr([" + strings.Join(parts, ", ") + "])"
			}
			fmt.Fprintf(&b, "        %s(%s) => json_variant_obj(%s, %s)\n", v.Name, strings.Join(binds, ", "), jsonLit(v.Name), payload)
		}
		b.WriteString("    }\n    r\n}")
		return b.String()
	}
	return "{\n    JNull\n}"
}

// decodeField emits the statements that decode the Json expression src as type ft into variable name,
// returning an error prefixed with ctx when it fails.
func decodeField(b *strings.Builder, indent, name string, ft Type, src, ctx string) {
	fmt.Fprintf(b, "%slet r_%s: %s! = from_json(%s)\n", indent, name, ft, src)
	fmt.Fprintf(b, "%slet %s = json_ctx(r_%s, %s)?\n", indent, name, name, ctx)
}

func (c *Checker) fromJSONBody(t Type) string {
	if t.Opt {
		inner := t
		inner.Opt = false
		return fmt.Sprintf("{\n    if json_is_null(j) {\n        return none\n    }\n    let r: %s! = from_json(j)\n    let v = json_ctx(r, \"\")?\n    v\n}", inner)
	}
	switch t.Kind {
	case TInt:
		if isSized(t) {
			r := sizedInts[t.Name]
			return fmt.Sprintf("{\n    let n = json_as_int_range(j, %q, %d, %d)?\n    %s(n)\n}", t.Name, r.lo, r.hi, strings.ToLower(t.Name))
		}
		return "{\n    json_as_int(j)\n}"
	case TFloat:
		return "{\n    json_as_float(j)\n}"
	case TBool:
		return "{\n    json_as_bool(j)\n}"
	case TString:
		return "{\n    json_as_str(j)\n}"
	case TArray, TEmptyArr:
		var b strings.Builder
		fmt.Fprintf(&b, "{\n    let items = json_as_arr(j)?\n    let out: %s = []\n    var i = 0\n    for it in items {\n", t)
		decodeField(&b, "        ", "v", t.elem(), "it", "\"[\" + str(i) + \"]\"")
		b.WriteString("        out.push(v)\n        i += 1\n    }\n    out\n}")
		return b.String()
	case TMap:
		k, vt := t.kv()
		if k.Kind != TString {
			return "{\n    fail(\"JSON objects decode only into maps with String keys\")\n}"
		}
		var b strings.Builder
		fmt.Fprintf(&b, "{\n    let obj = json_as_obj(j)?\n    let out: %s = {}\n    for k in keys(obj) {\n", t)
		decodeField(&b, "        ", "v", vt, "obj[k]", "k")
		b.WriteString("        out[k] = v\n    }\n    out\n}")
		return b.String()
	case TStruct:
		sd := c.structs[t.Name]
		if sd == nil {
			return "{\n    fail(\"cannot decode this type\")\n}"
		}
		info, generic := instInfos[t.Name]
		var b strings.Builder
		if generic && strings.HasPrefix(info.base, "Tuple") {
			n := len(sd.Fields)
			fmt.Fprintf(&b, "{\n    let items = json_as_arr(j)?\n    if len(items) != %d {\n        return fail(\"expected an array of %d elements\")\n    }\n", n, n)
			var vals []string
			for i, f := range sd.Fields {
				decodeField(&b, "    ", fmt.Sprintf("a%d", i), f.Ty, fmt.Sprintf("items[%d]", i), jsonLit(fmt.Sprintf("[%d]", i)))
				vals = append(vals, fmt.Sprintf("a%d", i))
			}
			fmt.Fprintf(&b, "    (%s)\n}", strings.Join(vals, ", "))
			return b.String()
		}
		name := t.Name
		if generic {
			name = info.base
		}
		b.WriteString("{\n    let obj = json_as_obj(j)?\n")
		var inits []string
		for i, f := range sd.Fields {
			decodeField(&b, "    ", fmt.Sprintf("a%d", i), f.Ty, "json_field(obj, "+jsonLit(f.Name)+")", jsonLit(f.Name))
			inits = append(inits, fmt.Sprintf("%s: a%d", f.Name, i))
		}
		if len(inits) == 0 {
			fmt.Fprintf(&b, "    %s {}\n}", name)
		} else {
			fmt.Fprintf(&b, "    %s { %s }\n}", name, strings.Join(inits, ", "))
		}
		return b.String()
	case TEnum:
		ed := c.enums[t.Name]
		if ed == nil {
			return "{\n    fail(\"cannot decode this type\")\n}"
		}
		var b strings.Builder
		b.WriteString("{\n    let pv = json_variant(j)?\n    let name = pv._0\n    let payload = pv._1\n")
		for _, v := range ed.Variants {
			n := variantArity(v)
			fmt.Fprintf(&b, "    if name == %s {\n", jsonLit(v.Name))
			if n == 0 {
				fmt.Fprintf(&b, "        return %s\n    }\n", v.Name)
				continue
			}
			var args []string
			if n == 1 {
				decodeField(&b, "        ", "a0", v.Tys[0], "payload", jsonLit(v.Name))
				args = []string{"a0"}
			} else {
				fmt.Fprintf(&b, "        let items = json_as_arr(payload)?\n        if len(items) != %d {\n            return fail(%s)\n        }\n", n, jsonLit(fmt.Sprintf("%s takes %d values", v.Name, n)))
				for i := 0; i < n; i++ {
					decodeField(&b, "        ", fmt.Sprintf("a%d", i), v.Tys[i], fmt.Sprintf("items[%d]", i), jsonLit(fmt.Sprintf("%s[%d]", v.Name, i)))
					args = append(args, fmt.Sprintf("a%d", i))
				}
			}
			fmt.Fprintf(&b, "        return %s(%s)\n    }\n", v.Name, strings.Join(args, ", "))
		}
		b.WriteString("    fail(\"unknown variant \" + name)\n}")
		return b.String()
	}
	return "{\n    fail(\"this type cannot be decoded from JSON\")\n}"
}

// genJSONBody replaces the stub body of a to_json / from_json instance with source generated for its type.
func (c *Checker) genJSONBody(fn *FuncDecl, t Type) {
	var src string
	if fn.Name == "to_json" || strings.HasPrefix(fn.Name, "to_json") {
		src = "fn to_json(x: Int) -> Json " + c.toJSONBody(t) + "\n"
	} else {
		src = "fn from_json(j: Json) -> Int! " + c.fromJSONBody(t) + "\n"
	}
	ds := &Diagnostics{File: fn.File}
	f := Parse(Lex(src, ds), ds)
	if ds.HasErrors() || len(f.Funcs) != 1 {
		panic("internal error: generated JSON body does not parse for " + t.String() + ":\n" + src)
	}
	fn.Body = f.Funcs[0].Body
}
