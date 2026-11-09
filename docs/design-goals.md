# Design goals: cheap for AI to write, light on memory, fast on CPU and GPU

Target stated by the author: a language an AI agent can write in few tokens, that is powerful, uses little memory, runs fast
on CPU, can use the GPU, and suits front end, back end and APIs at high scale. Below: how each goal is pursued, **what is
measured so far, and what is only a plan.** None of the speed or scale goals are met yet.

## 1. Few tokens per program
Principles: one way to do each common thing; inference instead of annotations inside functions; no semicolons or
parentheses around conditions; short keywords; sugar only where it removes repeated tokens; errors carry the fix.
Measured (characters, a proxy; real tokenizers differ), same linked-list sum, `benchmarks/tokens/`:
Go 186, Sable 216 (was 294 before `while let`, `+=`), TypeScript 218, Rust 248.
So Sable is **not** the shortest; Go is. Planned token savers, in order of expected gain:
`for x in xs` / `for i in 0..n`, tail-expression returns (drop `return`), `?` error propagation, string interpolation,
expression-bodied `fn sq(x: Int) = x * x`, struct field shorthand. Each must be re-measured; a feature that does not
shrink real programs is dropped. A proper evaluation (tokens + pass rate with real models) is in the agent benchmark plan.
Risk: a new language has no training data, which can cost more tokens in retries than syntax saves [H].

## 2. Low memory
Done: compact 8-byte fields, 32-byte object header, arrays with a separate growable buffer, GC reclaims cycles.
Plan: smaller headers, value-type structs stored inline, arenas per request, memory budget in the runtime, allocation
profiler (`sable profile`). Not measured against Go/Rust yet.

## 3. Fast on CPU
Honest state: generated code is ~3.4x slower than `gcc -O2` on recursive fib. Plan: typed IR, register allocation, inlining,
bounds-check elimination, LLVM or a better native backend, then multi-core scheduler. Speed claims wait for benchmarks.

## 4. GPU
Nothing built. Plan (see research/ai-and-gpu-integration.md): first-class `Tensor` type, explicit device transfers, FFI to
CUDA driver API and ONNX Runtime, kernels via PTX or an external library at first; a Sable-to-GPU compiler is much later.

## 5. Front end, back end, API
Back end/API: needs threads, HTTP, JSON, database (Phases 3-4, not started). Front end: WebAssembly target plus a
small JS bridge (not started). One language for both is a goal, not a current capability.
