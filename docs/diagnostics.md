# Diagnostics

`sable check --json file.sb` prints `{"version":1,"diagnostics":[...]}`. Each diagnostic has: `code`, `category`, `file`,
`start`/`end` (`off`,`line`,`col`), `message`, optional `expected`, `actual`, `help`. Codes are stable; never reused.
No automatic fix is emitted yet (`help` is advice, not a patch). Warnings (codes `Wxxxx`) carry `"severity":"warning"` and never fail a build.
`sable explain E0210` prints a code's entry from this table.

| Code | Category | Meaning |
|---|---|---|
| E0001-E0004 | syntax | bad char, int literal out of range, unterminated string, bad escape |
| E0101-E0104 | syntax | unexpected token, expected token, missing statement end, expected expression |
| E0201 / E0205 / E0208 / E0215 | name | duplicate struct / function / field / local |
| E0202 / E0213 / E0242 / E0243 | name | unknown type / name / field; field set twice |
| E0203 | type | a function type cannot be optional |
| E0204 | resolution | too many fields (>64) |
| E0207 | - | retired: functions may have more than six parameters (the rest are passed on the stack) |
| E0206 | resolution | missing or malformed `main` |
| E0210 | type | type mismatch (carries expected/actual) |
| E0211 / E0212 / E0214 | type | bad return / `if let` on non-optional / bad comparison |
| E0220 | mutability | assignment to `let` or non-`var` field |
| E0221 / E0222 / E0223 | type/syntax | cannot infer from `none` / Unit binding / bad assignment target |
| E0230 | type | function may fall off the end without returning |
| E0231 | type | wrong argument count |
| E0240 / E0241 | type | field access on non-struct / on optional |
| E0244 | name | missing field in struct literal |
| E0260 / E0264 | name/resolution | variant name clash / enum with no variants |
| E0261 | type | variant that needs arguments used bare |
| E0262-E0263 | type | `match` on a type other than enum/Int/String/Bool, or an optional / non-exhaustive match |
| E0269 | type | literal pattern on an enum, or variant pattern on Int/String/Bool |
| E0109 / E0110 | syntax | `if` used as a value without `else` / bad literal pattern after `\|` |
| E0315 | type | an if/match branch used as a value does not end in an expression |
| E0265-E0268 | syntax/name/type | unreachable or duplicate arm, `_` with bindings, unknown variant, wrong binding count |
| E0250 | syntax | `break`/`continue` outside loop |
| E0296 | type | operator not defined for Float (`%`, bit operators) |
| E0300 | type | cannot infer a generic type parameter |
| E0301 | type | wrong number of type arguments / missing type arguments / arguments on a non-generic type |
| E0302 | resolution | runaway generic instantiation (limit 2000) |
| E0310 | type | generic function used as a value |
| E0311 | type | calling something that is not a function |
| E0295 | type | map key type is not Int, Bool, String, or a struct/enum/array of those |
| E0270 | type | indexing a non-array or optional array |
| E0271 | type | `for` over something that is not an array or range |
| E0280 / E0283 | type | `?` on a non-result / in a function that does not return a result |
| E0281 | type | `else name` binding on something that is not a `T!` |
| E0282 | type | unused `T!` value (errors must be handled) |
| E0284 | type | nested results `T!!` |
| E0312 | - | retired: closures may now capture `var` variables (by reference) |
| E0313 | type | function value with more than 5 arguments |
| E0314 | type | cannot infer a lambda's parameter or result type; write it |
| E0316 | syntax | `for i, x in` over a range (the index form needs an array) |
| E0317 | syntax | a tuple type, literal or pattern with fewer than 2 or more than 4 elements |
| E0318 | syntax/type | `defer` operand is not a call, or the deferred call returns a value |
| E0319 | type | `format` misuse: not a string literal, verb/value count or type mismatch, unknown verb, or `std/fmt` not imported |
| E0320 | name | unknown trait, unknown or generic `impl` target type, or trait bounds on a struct/enum |
| E0321 | type | an `impl` does not match its trait: missing method, extra method, wrong parameter count, or implemented twice |
| E0322 | type | a type argument does not implement a trait required by a generic bound |
| E0323 | type | slice `x[a:b]` on something that is not an array or String |
| E0324 | type | `a ?? b` where `a` is not optional |
| E0327 | type | an integer literal does not fit the sized integer type it is used as |
| E0326 | type | malformed `impl` for a generic type (needs `impl<T> ... for Box<T>`) |
| E0325 | type | `dyn Trait` with no implementing type, or a method that mentions `Self` |
| W0001 | name (warning) | unused `let`/`var` variable; non-fatal, silence by renaming it `_name` |
