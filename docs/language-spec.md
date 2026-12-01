# Sable language reference (implemented subset)

For a guided introduction read [tour.md](tour.md); this file is the terse reference.

Everything below compiles and is tested. Anything else in the project brief is **planned, not implemented**.

```
struct Node { var value: Int, var next: Node? }      // fields immutable unless `var`
fn fib(n: Int) -> Int { if n < 2 { return n }; return fib(n-1) + fib(n-2) }
fn main() { let x = 5; var i = 0; while i < x { i = i + 1 }; println(i) }
```
Strings compare with `== != < <= > >=` (bytewise, then by length). Types: `Int` (64-bit signed, overflow/div-by-zero panic with exit 101), `Bool`, `String` (immutable, `+` concatenates),
structs (GC heap), `T?` for any type (`Int?`, `Float?`, `Bool?`, `String?`, structs, ...; `none`, `x == none`, `if let v = x { } else { }`, `while let`). A plain `T` converts to `T?` implicitly; the reverse needs `if let`. Int/Float/Bool optionals are one-word heap boxes, so `Int?` holding `0` is present, not `none`. `[1, none, 3]` is an `[Int?]`. Function types cannot be optional (E0203). `T?!` is a result whose success value is optional. `a ?? b` is `a` if present, else `b` (evaluated only then); lowest precedence, below `||`; `a` must be optional (E0324).
Enums (tagged unions, heap-allocated): `enum Shape { Circle(Int)\n Rect(Int, Int)\n Empty }`; construct with `Circle(2)` / `Empty`;
consume with `match s { Circle(r) => { ... } Empty => 0 }`. Matches must be exhaustive (or have `_`);
variant names are global; no nested patterns or guards yet.
Statements: `let`/`var`, assignment, `if`/`else`/`else if`, `while`, `break`, `continue`, `return`, calls.
Text: strings are byte sequences and `len(s)` counts bytes; `import "std/utf8"` adds `utf8_len`, `runes`, `rune_string`, `utf8_chars`, `utf8_substr`, `utf8_valid` and basic case mapping.

Slices: `xs[a:b]`, `xs[a:]`, `xs[:b]`, `xs[:]` on arrays and strings return a copy of the half-open range; both bounds are checked (`0 <= a <= b <= len`), a violation panics with `slice bounds out of range`. They compile to the runtime helpers `slice_array` / `slice_string`.

Traits (static dispatch): `trait Shape { fn area(self) -> Int  fn describe(self) -> String { "area ${self.area()}" } }` declares methods; a method without a body is required, one with a body is a default. `impl Shape for Circle { fn area(self) -> Int { ... } }` implements it; `impl Circle { fn grow(self) -> Circle { ... } fn unit() -> Circle { ... } }` adds inherent methods and associated functions. `self` is the first parameter and has the impl's type. Call `c.area()` (resolves to the impl for the receiver's type, before any plain function of that name) or `Circle.unit()`. Builtin types can be implemented too: `impl Show for Int { ... }`, then `5.show()`. A generic function bounds its parameter, `fn total<T: Shape + Show>(xs: [T])`, and each instantiation is checked against the impls (E0322); the body is checked per concrete type, so `x.area()` inside it always resolves statically. Trait objects: `dyn Shape` is a value of any type that implements `Shape`: `let xs: [dyn Shape] = [Circle { r: 1 }, Rect { w: 2, h: 3 }]`, `fn f(s: dyn Shape)`, struct fields, returns. A concrete value converts implicitly where a `dyn` is expected, and `s.area()` dispatches at run time. It is implemented as a generated enum (`dyn__Shape` with one variant `dyn__Shape__Circle(Circle)` per implementor, closed over the whole program) and a generated function per method, so a `dyn` can also be taken apart with `match`. Methods that take or return `Self`, are generic, or have no `self` cannot be called through a `dyn` (E0325). Generic impls: `impl<T: Show> Show for Box<T> { ... }` and `impl<T> Box<T> { fn get(self) -> T { ... } }` (every argument is a distinct type parameter; an impl for one instance such as `Box<Int>` is E0326). Methods become generic functions, so the bounds are checked per use. Structs and enums take bounds too: `struct Labeled<T: Show> { v: T }`, checked wherever an instance is named or built (E0322). Limit: a `dyn Trait` cannot include a generic implementor.

`defer call(...)` registers a call that runs when the enclosing block exits, whichever way it exits (falling off the end, `return`, `?`, `break`, `continue`), in last-in first-out order. Arguments are evaluated when the call runs, not when `defer` executes (capture a value in a `let` first if you need the earlier one). The deferred call must return nothing (E0318). A `panic` or `exit` does not run defers.
Built-ins: `print println str len gc heap_objects heap_bytes gc_cycles assert`. Newline ends a statement (Go rule).
Sized integers: `U8`, `U16`, `U32`, `I8`, `I16`, `I32` are distinct types (a sign-extended 64-bit register underneath). A literal takes the type the context wants (`let b: U8 = 200`; out of range is E0327), operators need both sides the same type (a literal adapts, a shift count is an Int) and every `+ - * / % <<` and unary `-` is range-checked: leaving the range panics like Int overflow (exit 101). Conversions are explicit: `u8(n)` (n an Int; panics if it does not fit), `u8_wrap(n)` (keeps the low bits), `int(x)` and `float(x)` widen. They work in structs, arrays, maps (as keys), generics, `println`, `${}` and JSON (a number out of range is a decode error). No 64-bit unsigned type yet. Limits: <=6 params documented elsewhere; modules with visibility are not there yet.
Struct `==` is rejected (identity vs structural undecided). Diagnostics: docs/diagnostics.md.

Arrays: type `[T]`, literal `[1, 2]`, `let xs: [Int] = []`, `xs[i]` (bounds-checked, panic exit 101), `xs[i] = v`, `push(xs, v)`, `len(xs)`.
Loops: `for i in 0..n { }` (end exclusive), `for x in array { }`. A function body ending in an expression returns it; `fn f(x: Int) -> Int = x * x`.
Arrays are reference values (aliasing) and always mutable. Sugar: `while let n = opt { }`, `x += e` (target must be a variable, field or simple index).
`push` and other built-in names are reserved.

Float: 64-bit IEEE-754 double, literals `1.5`, `2e-3`. Arithmetic `+ - * /` and comparisons follow IEEE (x/0 = inf, NaN != NaN, comparisons with NaN are
false); `%` and bit operators are Int-only. **No implicit Int/Float conversion**: `float(i)`, `int(f)` (truncates; panics on NaN/out of range),
`sqrt`, `floor`, `ceil`. Printing gives the shortest decimal text that reads back as the same Float, e.g. `1.0 / 3.0` prints `0.3333333333333333` (scientific outside 1e-5..1e15); use `fmt_float(f, n)` for a fixed number of digits. Floats are not optional-able.

Maps: type `{K: V}` with Int, Bool, String, struct, enum or array keys (structural), literal `{"a": 1}`, `let m: {String: Int} = {}`, `m[k]` (panics if missing, exit 101),
`m[k] = v`, `m[k] += 1`, `has(m, k)`, `remove(m, k)`, `get_or(m, k, default)`, `keys(m) -> [K]`, `len(m)`. Open-addressing hash table
implemented in the Sable runtime; `keys(m)` is in insertion order (re-setting a key keeps its place; remove then insert moves it to the end), independent of the per-process random hash seed that defends against hash flooding (`SABLE_HASH_SEED=<n>` pins it). Maps are reference values.

## Generics (implemented)
`fn first<T>(xs: [T]) -> Option<T>`, `struct Pair<A, B> { a: A  b: B }`, `enum Option<T> { Some(T)  None }`. Type arguments of calls,
struct literals and enum variants are **inferred** from the arguments (`first([1, 2])`, `Pair { a: 1, b: "x" }`, `Some(5)`); types
are written `Pair<Int, String>`, `Box<Box<Int>>`. A bare `None` fits any `Option<T>` but needs context (`let o: Option<Int> = None`).
Implemented by monomorphization: each distinct instantiation is compiled like hand-written code (no boxing, no runtime cost).
There are no trait bounds: operations are checked per instance, so `biggest<String>` using `>` is an error that names the instance.
Limits: no explicit call-site type arguments, generic functions cannot be used as values, at most 2000 instances per program (E0302).

## Expressions: `if`, `match`, method calls (implemented)
`if c { a } else { b }`, `if let v = f() { a } else e { b }` and `match x { ... }` are expressions when every branch ends in an
expression (an `else` is then required); all branches must have one type (or the context's type, e.g. the declared
return type). A function whose body ends in an `if`/`match` returns it. `match` arms may be `Pattern => expr` or
`Pattern => { block }`; patterns are variants, `_`, or Int / String / Bool literals (`1 | 2 => ...`, `-1`, `"en"`, `true`).
Literal matches need `_` unless both Bool values appear. An arm may carry a guard, `Circle(r) if r > 10 => ...` or `_ if n < 0 => ...`: it matches only when the Bool guard is true (bindings are visible in the guard), and a guarded arm never counts toward exhaustiveness, so a final unguarded arm or `_` is still required. Variants may be written qualified, `Shape.Circle(r)`. Patterns nest: inside `Variant( ... )` each field takes `_`, a binding name, a literal, or another variant pattern (`Painted(Red, Circle(0))`, `Some(Some(x))`, `Move(x, 0)`); a bare name that is a variant of the field's enum (`Red`) is that variant, any other name binds. Exhaustiveness is checked across the nested patterns, so `Some(Some(x))` plus `Some(None)` plus `None` needs no `_`. Compound assignment: `+= -= *= /= %=`.
`x.f(a, b)` is sugar for `f(x, a, b)` when `x` has no field `f` (works for user functions, generics and built-ins:
`xs.push(1)`, `s.len()`, `xs.map(g)`).

## Function values and closures (implemented)
Type `fn(A, B) -> R` (at most 5 parameters). A named top-level function is a value (`apply(double, 21)`, `{"d": double}`, struct fields); call through
a variable or expression (`f(x)`, `op.run(10)`). Lambdas: `fn(x: Int) -> Int { x + n }`, `fn(x) = x * k`; parameter and result types
may be omitted where the context fixes them (call arguments, annotated `let`, struct fields, array elements, returns).
A lambda **captures `let` variables and parameters by value and `var` variables by reference** (a captured `var` lives in a one-field heap cell shared by the function and every closure that captured it; each loop iteration declares a fresh variable). Implementation: a function value is a
GC-managed closure object `[code, captures...]`, called with the object in `rdi` (named functions go through a tiny shim).
`panic(msg)` stops the program (exit 101, trace in `-g`) and counts as never returning.

## Errors (implemented)
`T!` is "a `T` or an `Error`" (`Unit!` for procedures). `fail("msg")` / `fail_code(code, "msg")` create failures; returning a plain
`T` from a `T!` function succeeds. `x?` unwraps or returns the error to the caller, appending `at fn (file:line)` to the error's
trace. Handle with `if let v = f() { ... } else e { ... }`. `err_msg(e)`, `err_code(e)`, `err_trace(e)` inspect an `Error`;
`fail_err(e)` re-raises; `err_wrap(e, "context")` returns a new Error with message `context: <old message>` (trace and code kept). **Ignoring a `T!` value is a compile error (E0282).** `fn main() -> Unit!` exits 1 and prints
`error: msg (code N)` plus the trace to stderr. No exceptions, no hidden control flow. Panics (overflow, bounds, divide by zero,
`assert`) are for bugs and exit 101.

## Debugging
`sable run -g` / `sable build -g` instruments functions and statements; a panic then prints `at fn (file:line)` for the whole
call stack. Cost: a few stores per statement (use for development). `SABLE_GC_STRESS=1`, `SABLE_GC_STATS=1` for memory bugs.
`sable asm` shows generated code; `sable check --json` gives machine-readable diagnostics.

## OS and network built-ins (blocking, single-threaded; no async yet)
`substr index_of starts_with char_at is_int parse_int read_file env tcp_listen tcp_accept tcp_read tcp_write tcp_close`.
`tcp_read` returns at most 64 KiB per call; `read_file` returns "" on failure and reads at most 64 MiB. See `examples/http_server.sb`.

## Small syntax (implemented)
Character literals `'a'`, `'\n'`, `'é'` are `Int` code points (compare with `char_at(s, i)`, which returns a byte). Raw strings
use backticks, may span lines and have no escapes or interpolation. Struct literals accept the shorthand `P { x, y }` for
`P { x: x, y: y }`. `println(x)` / `print(x)` accept any value: Int, Float, Bool and String print as themselves, everything else goes through `debug_string(x)`, which the compiler generates per type (`User { id: 7, name: "ann" }`, `[1, 2]`, `{"a": 1}` in insertion order, `(1, "x")`, `Some(5)`, `ok(5)`, `error(msg)`, `<fn>`; strings in quotes, unescaped). Tuples of 2 to 4 elements: type `(Int, String)`, literal `(1, "a")`, destructuring `let (a, b) = f()` (`_` skips an element; `var (a, b)` makes mutable bindings), element access `t.0`. They are sugar for the generic structs `Tuple2`..`Tuple4` in `rt/tuple.sb` (fields `_0`, `_1`, ...), so they work in arrays, maps, generics and function types. No tuple patterns in `match` yet. Struct update copies the unlisted fields from another value of the same type: `P { ..p, x: 1 }` (the base is evaluated once; listed fields override; generic structs take their type arguments from the base). `for i, x in xs { }` binds the index too (arrays only).
