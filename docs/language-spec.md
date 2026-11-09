# Sable language v0.1 (implemented subset)

Everything below compiles and is tested. Anything else in the project brief is **planned, not implemented**.

```
struct Node { var value: Int, var next: Node? }      // fields immutable unless `var`
fn fib(n: Int) -> Int { if n < 2 { return n }; return fib(n-1) + fib(n-2) }
fn main() { let x = 5; var i = 0; while i < x { i = i + 1 }; println(i) }
```
Types: `Int` (64-bit signed, overflow/div-by-zero panic with exit 101), `Bool`, `String` (immutable, `+` concatenates),
structs (GC heap), `T?` for String/struct only (non-null otherwise; `none`, `x == none`, `if let v = x { } else { }`).
Enums (tagged unions, heap-allocated): `enum Shape { Circle(Int)\n Rect(Int, Int)\n Empty }`; construct with `Circle(2)` / `Empty`;
consume with statement-form `match s { Circle(r) => { ... } Empty => { ... } _ => { ... } }`. Matches must be exhaustive (or have `_`);
variant names are global in v0.1; no `match` expressions, nested patterns or guards yet.
Statements: `let`/`var`, assignment, `if`/`else`/`else if`, `while`, `break`, `continue`, `return`, calls.
Built-ins: `print println str len gc heap_objects heap_bytes gc_cycles assert`. Newline ends a statement (Go rule).
Limits: <=6 params, <=64 fields, no generics/traits/arrays/maps/closures/modules/errors-as-values/async.
Struct `==` is rejected (identity vs structural undecided). Diagnostics: docs/diagnostics.md.

Arrays: type `[T]`, literal `[1, 2]`, `let xs: [Int] = []`, `xs[i]` (bounds-checked, panic exit 101), `xs[i] = v`, `push(xs, v)`, `len(xs)`.
Loops: `for i in 0..n { }` (end exclusive), `for x in array { }`. A function body ending in an expression returns it; `fn f(x: Int) -> Int = x * x`.
Arrays are reference values (aliasing) and always mutable. Sugar: `while let n = opt { }`, `x += e` (target must be a variable, field or simple index).
`push` and other built-in names are reserved.
