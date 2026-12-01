# Long-form diagnostic explanations

`sable explain E0210` prints the table row from [diagnostics.md](diagnostics.md) followed by the section here, if there is one.
Each section has a `bad` example that produces the code and a `fixed` version; the test suite compiles both, so they stay true.

## E0210
A value has a different type from the one the context needs: an argument, a `return`, a variable with an annotation, an operand of `+`.
Sable never converts silently: `Int` and `Float` are separate (use `float(x)` / `int(x)`), and a `T?` is not a `T` until you unwrap it.
```bad
fn main() {
    let n: Int = "5"
    println(n)
}
```
```fixed
fn main() {
    let n: Int = parse_int("5")
    println(n)
}
```

## E0212
`if let` and `while let` unwrap an optional (`T?`) or a result (`T!`). The value on the right is neither, so there is nothing to unwrap.
```bad
fn main() {
    let n = 5
    if let v = n { println(v) }
}
```
```fixed
fn main() {
    let n: Int? = 5
    if let v = n { println(v) }
}
```

## E0213
A name is used that is not a variable or function in scope. Check the spelling, that the `let` comes before the use and is in an enclosing block, and that the module is imported (`import "std/json"`).
```bad
fn main() {
    println(total)
}
```
```fixed
fn main() {
    let total = 3
    println(total)
}
```

## E0220
Variables made with `let` and struct fields without `var` cannot be assigned after creation. Declare them mutable if they should change.
```bad
fn main() {
    let n = 1
    n = 2
    println(n)
}
```
```fixed
fn main() {
    var n = 1
    n = 2
    println(n)
}
```

## E0230
A function with a return type can reach its closing brace without returning a value on some path (often an `if` without `else`). End every path with a value or `return`.
```bad
fn sign(n: Int) -> Int {
    if n > 0 { return 1 }
}
fn main() { println(sign(3)) }
```
```fixed
fn sign(n: Int) -> Int {
    if n > 0 { return 1 }
    0
}
fn main() { println(sign(3)) }
```

## E0231
A call passes the wrong number of arguments.
```bad
fn add(a: Int, b: Int) -> Int = a + b
fn main() { println(add(1)) }
```
```fixed
fn add(a: Int, b: Int) -> Int = a + b
fn main() { println(add(1, 2)) }
```

## E0241
A field of an optional struct (`T?`) cannot be read: it might be `none`. Unwrap first with `if let` (or `??` for a default).
```bad
struct P { x: Int }
fn main() {
    let p: P? = P { x: 1 }
    println(p.x)
}
```
```fixed
struct P { x: Int }
fn main() {
    let p: P? = P { x: 1 }
    if let q = p { println(q.x) }
}
```

## E0263
`match` needs an exhaustive set of arms: every variant of an enum (or a `_` arm). The error names the missing variants.
```bad
enum Color { Red, Green, Blue }
fn name(c: Color) -> String {
    match c {
        Red => "red"
        Green => "green"
    }
}
fn main() { println(name(Red)) }
```
```fixed
enum Color { Red, Green, Blue }
fn name(c: Color) -> String {
    match c {
        Red => "red"
        Green => "green"
        Blue => "blue"
    }
}
fn main() { println(name(Red)) }
```

## E0280
`?` propagates an error, so the value in front of it must be a `T!`.
```bad
fn f() -> Int! {
    let n = 5?
    n
}
fn main() { if let v = f() { println(v) } }
```
```fixed
fn f() -> Int! {
    let n = parse_int("5")
    n
}
fn main() { if let v = f() { println(v) } }
```

## E0282
A `T!` value must be handled: unwrap it with `?`, `if let ... else e { }`, or return it. Dropping it would hide an error.
```bad
fn load() -> Int! { 5 }
fn main() {
    load()
}
```
```fixed
fn load() -> Int! { 5 }
fn main() {
    if let n = load() { println(n) } else e { println(err_msg(e)) }
}
```

## E0283
`?` returns the error from the enclosing function, so that function must itself return a result (`T!`, or `Unit!` for `main`).
```bad
fn load() -> Int! { 5 }
fn main() {
    let n = load()?
    println(n)
}
```
```fixed
fn load() -> Int! { 5 }
fn main() -> Unit! {
    let n = load()?
    println(n)
}
```

## E0300
A generic function's type parameter appears only in its result (or nowhere the arguments reveal), so the compiler cannot pick it. Say what you expect with a type annotation.
```bad
fn empty<T>() -> [T] { [] }
fn main() {
    let xs = empty()
    println(len(xs))
}
```
```fixed
fn empty<T>() -> [T] { [] }
fn main() {
    let xs: [Int] = empty()
    println(len(xs))
}
```

## E0318
`defer` runs a call when the block exits, and the result of that call is thrown away, so the deferred call must not return a value.
```bad
fn make() -> Int { 1 }
fn main() {
    defer make()
}
```
```fixed
fn note() { println("done") }
fn main() {
    defer note()
}
```

## E0319
A `format` string must match its arguments: every `%` verb needs a value of a suitable type and every value needs a verb. The check happens at compile time, so a wrong `format` never reaches production.
```bad
import "std/fmt"
fn main() {
    println(format("%d items", "three"))
}
```
```fixed
import "std/fmt"
fn main() {
    println(format("%d items", 3))
}
```

## E0320
A trait name is unknown, or `impl` / `dyn` refers to something that is not a trait or type. Declare the trait (`trait Name { ... }`) before using it.
```bad
struct P { x: Int }
impl Missing for P { fn f(self) -> Int { 1 } }
fn main() {}
```
```fixed
trait Has { fn f(self) -> Int }
struct P { x: Int }
impl Has for P { fn f(self) -> Int { 1 } }
fn main() {}
```

## E0321
An `impl Trait for Type` must provide every method of the trait that has no default body, with the same parameters and result, and may not define a method the trait lacks.
```bad
trait Shape { fn area(self) -> Int  fn name(self) -> String }
struct C { r: Int }
impl Shape for C { fn area(self) -> Int { 3 } }
fn main() {}
```
```fixed
trait Shape { fn area(self) -> Int  fn name(self) -> String }
struct C { r: Int }
impl Shape for C {
    fn area(self) -> Int { 3 }
    fn name(self) -> String { "c" }
}
fn main() {}
```

## E0322
A generic function (or generic struct or enum) bounds a type parameter with a trait, `T: Show`, and the type you used does not implement it. Add the `impl`.
```bad
trait Show { fn show(self) -> String }
fn show_all<T: Show>(xs: [T]) -> Int { len(xs) }
fn main() { println(show_all([1, 2])) }
```
```fixed
trait Show { fn show(self) -> String }
impl Show for Int { fn show(self) -> String { "int" } }
fn show_all<T: Show>(xs: [T]) -> Int { len(xs) }
fn main() { println(show_all([1, 2])) }
```

## E0324
`a ?? b` supplies a default for an optional `a`. A plain value is never `none`, so the default would never be used.
```bad
fn main() {
    let n = 5
    println(n ?? 1)
}
```
```fixed
fn main() {
    let n: Int? = none
    println(n ?? 1)
}
```

## E0325
`dyn Trait` is a value of any type that implements the trait. It needs at least one implementor, and every method you call through it must avoid `Self` in its signature (a `dyn` has no single concrete type to return).
```bad
trait Shape { fn area(self) -> Int }
fn f(s: dyn Shape) -> Int = s.area()
fn main() {}
```
```fixed
trait Shape { fn area(self) -> Int }
struct C { r: Int }
impl Shape for C { fn area(self) -> Int { 3 } }
fn f(s: dyn Shape) -> Int = s.area()
fn main() { println(f(C { r: 1 })) }
```

## E0326
An `impl` for a generic type must be generic over all of its parameters: `impl<T> Show for Box<T>`. An impl for one instance, such as `Box<Int>`, is not supported.
```bad
struct Box<T> { v: T }
trait Show { fn show(self) -> String }
impl Show for Box<Int> { fn show(self) -> String { "b" } }
fn main() {}
```
```fixed
struct Box<T> { v: T }
trait Show { fn show(self) -> String }
impl<T> Show for Box<T> { fn show(self) -> String { "b" } }
fn main() {}
```

## E0295
Map keys must be hashable: Int, Bool, String, or a struct, enum or array made of those. Float, function, map and optional keys are not supported (use an Int or String form of the key).
```bad
fn main() {
    let m: {Float: Int} = {}
}
```
```fixed
fn main() {
    let m: {Int: Int} = {}
    println(len(m))
}
```
