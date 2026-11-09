# Research report: A native programming language for AI-assisted cloud software

**Research date:** 9 November 2026  
**Status:** Preliminary research and design proposal; not a peer-reviewed paper, systematic review, or proof of performance.  
**Scope:** Language and runtime limitations, compiler implementation choices, AI-assisted development, cloud scalability, and a testable research plan.

## Abstract

This report investigates how to design a native programming language for cloud services that is approachable for developers and AI coding agents, memory-safe by default, and efficient in CPU time and memory. We compare ten widely used or strategically important languages and distinguish language semantics, runtime behavior, libraries, and deployment architecture. Evidence includes project documentation, developer surveys, and selected research papers. The recommendation is to build an independent statically typed language with native compilation, clear value semantics, explicit effects and error handling, an approachable ownership model, structured concurrency, and a small secure standard library. Rust is recommended for the initial compiler implementation, with LLVM as an optional initial backend; the proposed language is neither Rust nor C and compiled applications need not run on either language's runtime. A self-hosted compiler and independently developed backend are later possibilities. Claims of superiority to Rust require controlled comparative benchmarks; no universal superiority is demonstrated here.

## 1. Research questions and boundaries

1. Which recurring language, runtime, tooling, and ecosystem problems matter for infrastructure and cloud applications?
2. Which problems can be reduced by language design, and which require runtime, library, operational, or organizational solutions?
3. How might a new native language reduce human and AI coding mistakes without sacrificing predictable performance?
4. Which initial compiler implementation and research experiments minimize project risk?

This is a targeted narrative review, not an exhaustive crawl of the internet. Language selection is purposive and is **not** a statistically established top-ten infrastructure ranking. There is no universal definition or public census of “critical infrastructure usage.” Sources include official project documentation, project surveys, and primary research, which provide different kinds of evidence. Surveys describe participating respondents, not all developers; documentation describes intended behavior, and papers measure particular workloads and populations. Interpret design recommendations as hypotheses, not proven improvements. Source dates and URLs are included below for verification.

## 2. Terminology and feasibility

- **A language** defines syntax and semantics. **A compiler** translates it. **A runtime** provides services such as scheduling or allocation. A toolchain may use libraries and linkers implemented in other languages without making the language itself C, JavaScript, or Rust.
- Native compilation means the program becomes machine code for a target such as x86-64 or ARM64. Normal user-mode programs still call operating system interfaces; direct hardware access requires suitable privileges and environment. Drivers and kernels need additional bare-metal/privileged support.
- LLVM is reusable compiler infrastructure that performs target code generation, not a requirement to express the new language as C or JavaScript. Using LLVM still means a dependency on an existing code generation project. If independence of *all* backend tools is a requirement, write an independent backend, accepting substantial cost, maturity, and performance risk. [R1]
- Browser applications face a separate constraint: a native operating-system binary cannot ordinarily execute directly as an ordinary web page. A WebAssembly target and browser integration, potentially involving JavaScript glue for browser APIs, is the realistic initial web path. This does not make the server language a JavaScript-based language. [R2]
- “Faster than Rust” and “less memory than Rust” are workload-specific hypotheses, not universal properties guaranteed by language names. Equivalent optimized native code can be similar. Algorithms, allocations, data representation, libraries, compiler flags, CPU, concurrency, input, and measurement matter. An advantage on one benchmark does not imply an advantage everywhere. A study of 27 languages uses a limited set of programming problems and should not be interpreted as a universal cloud performance ranking. [R3]

## 3. Why these languages matter

The shortlist is C, C++, Rust, Go, Java, C#, Python, JavaScript, TypeScript, and Kotlin. Node.js is a runtime for JavaScript, not a programming language. Java and Kotlin commonly run on the JVM; TypeScript normally compiles to JavaScript and erases its static types. The Linux kernel documents C as its main language and supports Rust; this is an example of critical infrastructure, not a complete mapping of global deployment. [R4, R5]

### C

**Strengths:** Close control of memory and hardware, broad operating-system support, stable foreign-function interfaces, small runtime, long-established system libraries.

**Problems:** Manual lifetime management and unchecked pointer operations permit use-after-free, out-of-bounds accesses, and other memory safety failures. Undefined behavior and platform assumptions can make optimization and debugging difficult. Concurrency safety depends heavily on programmer discipline. Package management and build conventions are fragmented. Legacy ABI compatibility makes redesign hard. Not every defect is caused by C, and unsafe C libraries remain dangerous when called from a safe language. Google identifies memory safety vulnerabilities as an important class in memory-unsafe codebases. [R6]

**Opportunity:** Bounds-checked slices, non-null references, safe arithmetic policies, ownership or verified lifetimes, safe defaults, auditable low-level escape hatches, and standardized build tooling. Preserve native layout and predictable FFI where explicitly requested.

### C++

**Strengths:** Performance, zero-overhead abstractions, extensive libraries, native integration, powerful generic programming.

**Problems:** Large language surface, complex compilation and diagnostics, long builds in some projects, multiple competing styles and build systems, manual/implicit lifetime interactions, undefined behavior and data races, ABI and dependency complexity. Smart pointers reduce some risks but do not make all code memory safe.

**Opportunity:** Smaller core language, explicit ownership, clear module boundaries, incremental compilation and one standard build interface. Avoid promising that a smaller language automatically enables every C++ abstraction at equal cost.

### Rust

**Strengths:** Memory safety for sound safe code, ownership-based resource management, no mandatory tracing collector, solid tooling, high performance, concurrency guarantees under stated assumptions.

**Problems:** Ownership, borrowing, lifetimes, generics and async concepts can be hard to learn; complex graphs and self-referential data present design friction. Rust's 2025 user survey reports continuing resource usage concerns, especially compile times and storage; survey respondents are not representative of all potential developers. Unsafe code and foreign libraries can invalidate safety assumptions, and safe code does not prevent deadlocks, business logic errors, leaks, or every denial of service. [R7, R8]

**Opportunity:** Investigate ownership inference, lexical lifetimes, useful compiler suggestions, immutable value semantics, optional local arenas, and narrow easy-to-audit unsafe interfaces. Research whether these make typical code easier without weakening safety. Do not hide copying, allocations, or reference counting: show their costs in tooling.

### Go

**Strengths:** Simple deployment, fast builds, strong cloud ecosystem, standard formatting, goroutines, useful standard library.

**Problems:** Garbage collection trades programmer convenience for CPU/memory use and latency behavior that varies by workload and settings. Races, shared-state bugs, goroutine leaks and unbounded queues remain possible. Error handling can be repetitive: in the 2024 H1 Go developer survey, 13% of respondents selected verbosity of error handling among onboarding challenges, within that survey's question and population. [R9] Binary/runtime overhead and cross-language integration can matter in small workloads. GC is not inherently a performance failure: it may deliver excellent throughput or tail latency for particular systems.

**Opportunity:** Ergonomic typed result propagation, structured cancellation, bounded task groups, compiler-supported race avoidance, allocation profiling, and a small runtime. Compare against current Go with sensible GC settings.

### Java

**Strengths:** Mature libraries, extensive enterprise adoption, JVM observability, highly optimized JIT, portability and established operational tooling.

**Problems:** JVM startup, warmup, footprint, runtime and garbage-collection behavior can affect short-lived and memory-constrained deployments; results depend on collector, configuration, workload and native-image choices. Generic type erasure and historical ecosystem compatibility can complicate APIs. Nulls and unchecked runtime input remain sources of bugs. JIT compilation can sometimes outperform ahead-of-time code, so native compilation is not universally faster.

**Opportunity:** Optional ahead-of-time standalone deployment, straightforward non-null types, predictable startup, efficient value representations, observability and secure input boundaries.

### C#

**Strengths:** Mature .NET runtime, language tooling, async/await, high-performance server libraries, cloud tooling and native compilation options.

**Problems:** Managed runtime and GC may impose startup, allocation and memory costs in some environments. Async, disposal, reflection, generics, and nullable reference migration add complexity. Native AOT changes reflection and dynamic-code compatibility. Some solutions rely on platform-specific libraries. These are workload and deployment trade-offs, not universal defects.

**Opportunity:** First-class resource cleanup, clear non-null contracts, compiler-visible allocation and a small, well-integrated server toolkit.

### Python

**Strengths:** Clear syntax, highly productive scripting, notebooks, dominant data/AI ecosystem, large community and native-extension support.

**Problems:** Dynamic object representation and interpreter overhead often increase CPU and memory use relative to optimized native programs; performance varies with native libraries and workload. In standard GIL-enabled CPython, CPU-bound Python threads are constrained by the GIL; this is an implementation/build property, not a universal Python language rule. Free-threaded CPython builds exist but require compatibility work for extensions and can use more memory. Types are generally optional and runtime input validation remains necessary. [R10, R11]

**Opportunity:** Familiar readable syntax, inferred static types, safe native data representations, first-class numerical buffers, and Python interoperability for AI libraries, while measuring boundary costs. An AI library ecosystem cannot be created by syntax alone.

### JavaScript and Node.js

**Strengths:** Ubiquitous web ecosystem, excellent I/O support, flexible language, very large package ecosystem and JavaScript engines with mature JITs.

**Problems:** Dynamically typed runtime values, coercion and nullable behavior can produce surprising results. Blocking CPU-heavy work on a Node.js event loop delays other work; worker threads or processes are available, so Node is not restricted to one CPU for an entire system. [R12] Dependency sprawl and incompatible packages affect supply-chain risk and maintenance. JIT warmup and memory depend on application behavior. Browser and server APIs differ.

**Opportunity:** Statically checked code, explicit conversion rules, bounded non-blocking scheduling, a curated core library and reproducible dependency tooling. Separate browser from server capabilities.

### TypeScript

**Strengths:** Familiar web syntax, structural types, excellent editor support, inference and easy adoption for JavaScript projects.

**Problems:** Types are erased and do not automatically validate data arriving over HTTP, databases, or other untrusted boundaries. Type assertions and escape hatches can bypass checks, and compilation preserves JavaScript runtime behavior. Runtime performance largely depends on the generated JavaScript and its runtime. [R5] Type complexity and ecosystem churn may make large codebases hard to maintain.

**Opportunity:** Familiar syntax with stricter sound defaults; generate parsers and validators from explicit schemas; prevent unchecked external values from silently becoming trusted application types. Preserve a single well-specified canonical formatter and editor protocol.

### Kotlin

**Strengths:** Concise syntax, null-safety features, established JVM and Android ecosystem, coroutines and interoperability with Java.

**Problems:** Java interoperability can introduce platform types with weaker null guarantees; JVM startup, JIT and GC considerations apply where used; coroutine cancellation and structured concurrency require correct API design. Build configuration and dependency compatibility can affect productivity. Kotlin/Native has different constraints from Kotlin/JVM, so avoid treating them as the same runtime.

**Opportunity:** Concise syntax, non-null-by-default types, structured concurrency and strong Java/Android integration where demanded, while defining one portable semantic core.

## 4. Cross-cutting problem inventory

| Problem | Root causes | Candidate response | Remaining limitation |
|---|---|---|---|
| Memory corruption | Raw pointers, unchecked access, unsafe code | Safe references, checked indexing, sound lifetimes | Unsafe/FFI boundaries and compiler defects still matter |
| Excess memory | Object headers, fragmentation, GC headroom, copying, queues | Value types, compact layouts, arenas, memory budgets | Each choice trades complexity or CPU time |
| Tail latency | GC, allocator, locks, network, OS pauses | Allocation visibility, bounded queues, load shedding, profiling | Language alone cannot control the entire distributed system |
| Runtime errors | Nulls, malformed input, wrong assumptions | Non-null types, results, validated schemas | Business requirements may still be wrong |
| AI mistakes | Ambiguity, unfamiliar APIs, stale examples, weak tests | Canonical APIs, machine-readable diagnostics and tests | Models may still generate vulnerable or incorrect code |
| Slow development | Slow builds, opaque failures, large APIs | Incremental builds, LSP, actionable compiler errors | Compiler engineering and caching are hard |
| Supply-chain risk | Transitive packages, untrusted updates | Lockfiles, hashes, signatures, provenance, audits | No package system can guarantee every dependency is safe |
| Scaling failures | Contention, state, overloaded dependencies | Bounded concurrency and standardized metrics | Requires database and architecture design |

Google research on functionally correct AI-generated patches and secure code completion highlights why passing functional tests alone is not proof of security. Treat these as empirical research findings in specific settings, not a numeric failure rate for all AI coding. [R13, R14]

## 5. Proposed language: research design, not a finished implementation

**Working name:** Project Northstar (placeholder; trademark and package-name availability unchecked).

### 5.1 Core semantics

- Native ahead-of-time compilation to Linux x86-64 and ARM64 first, with Windows/macOS later; publish an ABI and target support matrix.
- Static typing with local inference; familiar, concise, consistent syntax; immutable bindings by default; algebraic data types and exhaustive matching.
- Non-null by default. Explicit optional values. No unchecked implicit numeric conversions. Specify integer overflow behavior and provide explicit checked/wrapping/saturating alternatives.
- Typed `Result` errors, concise propagation and compiler-enforced handling. Use cancellation and deadline types for network operations.
- Checked indexing by default; explicit, auditable unsafe blocks for hardware access and high-performance internals; support sanitizers and a documented safety contract.
- Value types and deterministic cleanup for resources. Start with simple ownership and borrowing, infer where sound, and use explicit shared ownership where necessary. Experiment with region/arena APIs and make bulk-lifetime constraints clear.
- Track allocations and implicit copies with compiler tooling. Avoid an unproven promise of automatically optimal memory use.
- Structured concurrency: tasks scoped to parents, cancellation propagation, bounded concurrency, deadline propagation and documented blocking behavior. Expose capabilities without claiming that this eliminates all deadlocks or distributed failure.

### 5.2 Minimal conceptual example

Illustrative pseudocode only: exact syntax and semantics remain to be designed.

```text
struct User { id: Int64, name: String }

async fn get_user(id: Int64, db: Database) -> Result<User, AppError> {
    let row = await db.query_one("SELECT id, name FROM users WHERE id = ?", id)?
    return User { id: row.int64("id")?, name: row.text("name")? }
}

route GET "/users/{id}" async fn(request: Request) -> Response {
    let id = request.path.parse_int64("id")?
    let user = await get_user(id, request.database)?
    return Response.json(user)
}
```

This sketch hides important design questions: error conversion in routes, SQL parameter syntax per database, authorization, type conversion, concurrency safety, and streaming. The eventual specification must define them rather than assuming correctness.

### 5.3 AI-facing toolchain

1. A versioned machine-readable language specification, AST schema and compiler diagnostic protocol with error codes, exact ranges, expected types, structured fixes and optional related locations.
2. One canonical formatter; predictable imports; locked dependency versions; clear documented public APIs and examples.
3. Compiler, static checks, test runner and fuzzing entry points usable offline and from CI. A standard JSON output mode should let agents iterate without scraping terminal text.
4. Runtime validation at trust boundaries and typed database and API contracts; build a security linter and safe templates for auth, cryptography and SQL.
5. Provide machine-readable module and API discovery, for example a locally served API manifest or optional MCP interface. Treat repository instructions and external documentation as untrusted inputs.
6. Evaluate AI-generated programs against hidden tests, security tests and task requirements, not syntax success alone. Compare multiple models and prompts, including performance and costs, and include a TypeScript/Rust baseline.

Hypothesis: a consistent language and high-quality feedback reduce agent mistakes. This is not yet established evidence for this specific language. Newly invented languages also start with little training data, which could worsen agent performance; compiler feedback and documentation need evaluation against this disadvantage.

### 5.4 Standard library and web roadmap

**First:** HTTP server/client, TLS using a mature audited implementation, JSON, URL and Unicode handling, structured logging, time, configuration, process management, test runner and task cancellation.

**Second:** Database drivers and pooling, migrations, HTTP routing, OpenAPI/schema generation, authentication integrations, metrics/tracing, bounded queues and health checks. Prefer independently maintained adapters and established protocols. Do not invent custom cryptography.

**Later:** Browser target using WebAssembly and an explicitly supported browser bridge; a small component and SSR system, accessibility and CSS integration. Browser DOM support and target constraints need real implementation and browser testing. A full Next.js replacement is a separate major project.

**AI workloads:** tensor/buffer representations, efficient native ABI, model-serving client, streaming APIs, vector search integrations, and optional GPU library interoperability. NumPy/PyTorch/model format compatibility and accelerator support are separate, expensive engineering projects. Avoid claiming ecosystem parity at launch.

## 6. Which language should implement this project?

**Recommendation: implement the first compiler and core tooling in Rust.** It has production-grade native tooling, good support for memory-safe systems code and a mature compiler ecosystem. The implementation language does not determine the new language's name, syntax, semantics or execution model. A Rust-written compiler can compile the proposed language to native machine code; generated programs need not include Rust runtime services simply because the compiler was written in Rust.

| Choice | Benefits | Costs / risks | Assessment |
|---|---|---|---|
| Rust | Safety, native systems tooling, good fit for compiler data structures | Borrowing complexity, build times, hiring and learning | Best initial balance |
| C++ | Deep LLVM ecosystem and mature optimizing compiler infrastructure | Large safety burden and complexity | Viable with an experienced compiler team |
| Go | Fast iteration and concurrency | GC and runtime trade-offs, less direct fit for some low-level work | Good for registry/remote build infrastructure, less attractive for minimal runtime |
| New language itself | Independence after maturity | Requires an existing bootstrap compiler and increases early risk | Stage 2+, once language and compiler stabilize |

**Backend decision:** Build an independent front end and intermediate representation. Use LLVM initially if reusing infrastructure is acceptable; lower to LLVM IR and machine code, without translating through C source or JavaScript. LLVM is itself implemented using existing systems languages, so this is not a from-scratch backend. If the user's requirement forbids *any* reliance on infrastructure written in other languages, a new backend, assembler, linker, platform support and bootstrap path are needed; plan for significantly greater effort. [R1]

**Runtime decision:** Implement core memory, scheduler and OS interfaces with a clearly documented boundary; bootstrap using Rust if that is acceptable, then rewrite selected components in the new language after self-hosting. Rust is not inherently a mandatory runtime dependency. Specify whether libc, OS loader, TLS libraries and linker are acceptable dependencies before claiming a fully independent toolchain.

**Scalable compiler architecture:** separate parsing, name resolution, type checking, borrow/lifetime checking, IR optimizations and code generation; use deterministic build graphs, incremental and parallel compilation where sound, cacheable content-addressed artifacts, bounded memory, testable modules and a language server reusing compiler analysis. Benchmark compiler scalability on real multi-module repositories, not merely a hello-world program.

## 7. Cloud scalability is a system property

A fast language does not automatically produce a scalable service. Design for stateless replicas, connection pools, backpressure, idempotent requests, retry budgets with jitter, bounded queues, authentication/authorization, schema migrations, failure isolation and observability. Test the database and downstream services under load. SQLite, for example, allows only one writer per database file; its own documentation recommends considering a client/server database for many concurrent networked writers. [R15]

Provide latency histograms, trace context, allocation and CPU profiling, memory limits, overload response and graceful shutdown as standard tooling. Decide explicitly whether the initial target is single-node POS workloads, global APIs, AI inference, or all three; each needs different concurrency and data consistency characteristics. A small dependable API platform should be the first product.

## 8. Experimental design and acceptance gates

### Performance

Compare against current stable Rust, Go, Java and Node.js/TypeScript at recorded versions and on identical hardware and container limits. Where appropriate add C++ and Python plus native libraries. Publish source, lockfiles, compiler flags, container images, hardware, kernel, allocator, data sets and scripts. Use semantically equivalent APIs, validation, TLS, serialization, logging and durability. Invite expert implementations in each language.

Use independent repeats, randomized run order, warmup, confidence intervals and full distributions. Report p50/p95/p99/p99.9 latency at fixed throughput and under saturation, requests/sec at fixed error and latency targets, startup time, peak and steady-state RSS, allocations/request, CPU seconds per request, binary/container size and cost at identical service-level objectives. Measure with and without TLS and with realistic database/network dependencies. Do not claim a global win from one microbenchmark.

Suggested workloads: JSON CRUD API with validation; PostgreSQL transactions; concurrent connection fan-out; streaming uploads; compression/parsing; queue worker; numerical batch and model inference orchestration. Include malformed requests, cancellation, errors and backpressure, not only ideal success paths.

**Suggested gate:** Before claiming a Rust advantage, beat expert Rust implementations on a predefined subset of real workloads with statistically credible confidence intervals and equal semantics, while publishing regressions. Targets such as 10% better p99 or 10% lower RSS are project hypotheses, not predictions; define budget and failure criteria before results are measured.

### Safety and AI usability

- Differential-test compiler behavior across optimization levels and compare against an interpreter; fuzz parser, type checker, optimizer and serialization.
- Formally specify the safe core; attempt mechanized proofs on selected components, and independently audit unsafe/runtime and FFI boundaries. Formal proof of a model is not proof that a whole implementation or application is bug-free.
- Run controlled developer studies: representative TypeScript, Go and Rust developers build the same services; measure completion time, defects, onboarding and cognitive load.
- Run blinded agent evaluations with multiple models, fixed task budgets, hidden correctness/security tests, dependency versions, multiple seeds and independently reviewed outputs. Track compile rate, task success, security defects, number of repair rounds, token/compute cost and performance. Include novice-language documentation in the prompt to make comparisons reproducible.
- Test release engineering and package security: lockfile integrity, reproducibility, sandboxed builds, vulnerability reporting, maintainer recovery and signed artifacts.

## 9. Development stages and decision points

1. **Discovery:** interview cloud developers and AI-agent users, select one precise workload and gather representative tasks. Define language specification and threat model.
2. **Compiler research prototype:** lexer/parser, type checker, small safe IR, native code generation, deterministic builds, diagnostics and tests. Run small benchmarks but make no performance claims.
3. **Usability prototype:** package manager, editor integration, safe HTTP/JSON, explicit errors and cancellation. Compare with equivalent services in Go/Rust/TypeScript.
4. **Runtime and ecosystem:** secure networking, observability, database drivers, security and dependency management; conduct independent review.
5. **Beta:** portability, real production trials with rollback, published benchmarks, fuzzing, long-term compatibility policy, governance and contributor documentation.
6. **Self-hosting and advanced targets:** bootstrap compiler, explore a custom backend if warranted, add browser and AI integrations based on validated demand.

No calendar or staffing estimate is defensible without a team and scope. A usable compiler prototype is substantially smaller than a safe, production-grade language, compiler, debugger, package ecosystem and cross-platform web framework.

## 10. Research limitations and unresolved questions

- No compiler was built, no benchmarks were run, and no performance superiority was proven.
- This is not a systematic or exhaustive review; not all requested public complaints, repositories, papers or communities were inspected.
- Crawler installation was attempted in an isolated temporary environment but package download failed because network name resolution was unavailable there. Public web search was used instead. Agent Reach and Crawl4AI were investigated, not installed or used. [R16, R17]
- The requested one-hour research duration was not completed. Do not represent this report as the outcome of one hour of continuous research or as peer-reviewed PhD research.
- Required future work includes source-level complaint sampling, provenance and bias assessment, a larger formal literature search, independent expert review, and actual comparative experiments.
- Open decisions: strict meaning of toolchain independence; acceptable use of LLVM, libc and C ABI; browser JavaScript bridge; initial platforms; memory model; maximum binary footprint; security model; team and budget.

## References

[R1] LLVM Project. *LLVM Compiler Infrastructure.* https://llvm.org/  
[R2] WebAssembly. *Understanding the JavaScript API.* https://webassembly.org/getting-started/js-api/  
[R3] Pereira et al. *Ranking Programming Languages by Energy Efficiency.* Science of Computer Programming; author-hosted research copy. https://haslab.github.io/SAFER/scp21.pdf  
[R4] Linux kernel documentation. *Programming Language.* https://docs.kernel.org/process/programming-language.html  
[R5] TypeScript documentation. *TypeScript for the New Programmer.* https://www.typescriptlang.org/docs/handbook/typescript-from-scratch  
[R6] Google. *Secure by Design: Google's Perspective on Memory Safety.* https://research.google/pubs/secure-by-design-googles-perspective-on-memory-safety/  
[R7] Rust Project. *2025 State of Rust Survey Results.* https://blog.rust-lang.org/2026/03/02/2025-State-Of-Rust-Survey-results/  
[R8] Rust Reference. *Behavior considered undefined.* https://doc.rust-lang.org/reference/behavior-considered-undefined.html  
[R9] Go Project. *Go Developer Survey 2024 H1 Results.* https://go.dev/blog/survey2024-h1-results  
[R10] Python documentation. *Python support for free threading.* https://docs.python.org/3/howto/free-threading-python.html  
[R11] Python documentation. *C API Extension Support for Free Threading.* https://docs.python.org/3/howto/free-threading-extensions.html  
[R12] Node.js documentation. *Don't Block the Event Loop (or the Worker Pool).* https://nodejs.org/learn/asynchronous-work/dont-block-the-event-loop  
[R13] Google Research. *When “Correct” Is Not Safe: Can We Trust Functionally Correct Patches Generated by Code Agents?* https://research.google/pubs/when-correct-is-not-safe-can-we-trust-functionally-correct-patches-generated-by-code-agents-2/  
[R14] Google Research. *SecRepoBench: Benchmarking Code Agents for Secure Code Completion in Real-World Repositories.* https://research.google/pubs/secrepobench-benchmarking-code-agents-for-secure-code-completion-in-real-world-repositories/  
[R15] SQLite. *Appropriate Uses For SQLite.* https://www.sqlite.org/whentouse.html  
[R16] Agent Reach project. *Installation documentation.* https://github.com/Panniantong/Agent-Reach/blob/main/docs/install.md  
[R17] Crawl4AI. *Open-source crawler project.* https://github.com/unclecode/crawl4ai  
[R18] Google Research. *Programmers’ Build Errors: A Case Study (at Google).* https://research.google/pubs/programmers-build-errors-a-case-study-at-google/  
[R19] Google Research. *Detecting argument selection defects.* https://research.google/pubs/detecting-argument-selection-defects/  
[R20] ACL Anthology. *A Study of LLMs’ Preferences for Libraries and Programming Languages.* https://aclanthology.org/2026.findings-acl.15/  
[R21] Go Project. *On syntactic support for error handling.* https://go.dev/blog/error-syntax  
[R22] Pereira et al. *Energy Efficiency across Programming Languages.* https://conf.researchr.org/details/sle-2017/sle-2017-papers/30/Energy-Efficiency-across-Programming-Languages-How-do-Energy-Time-and-Memory-Relat  

# Research expansion: developer complaints and candidate solutions

**Update, 9 November 2026.** This section records additional preliminary research. Agent Reach 1.5.0 and Crawl4AI were found already installed on the user's computer. In this execution environment, direct network name resolution failed, the Agent Reach diagnostic did not verify its configured web services, and Crawl4AI's browser failed to launch because of sandbox restrictions. The following public sources were obtained through web search, not through those tools. The existing research report remains incomplete relative to the requested 60–70 pages.

## A. How to interpret Reddit evidence

Community comments are valuable for identifying problems, but the posts selected here are a convenience sample, not a random sample or a reliable measure of frequency. Reddit users and the posts surfaced by search are affected by self-selection, platform demographics, ranking, search terms and dates. A statement about what one programmer experienced does not establish a property of every implementation, user or application. For each complaint below, official documentation or a survey should be consulted where possible; any response for the new language is an unproven design hypothesis until implemented and tested.

### A1. Rust: borrowing and asynchronous work

**What developers report.** One Rust learner describes working around borrow checker errors without understanding the idiomatic fix, sometimes making additional string conversions to get the compiler to accept a program. Another discussion reports that combining asynchronous code with borrowing and lifetimes can make the language feel considerably harder. [C1, C2]

**Mechanism.** The compiler checks that references remain valid and that mutable access obeys aliasing rules. Async functions can suspend and preserve state across suspension points. When a task's state includes references into other data, lifetime and ownership relationships can become harder to express. This is a necessary design constraint for a particular safety model, not evidence that all asynchronous Rust is difficult or that Rust is broken.

**Candidate improvement.** Test a simple common-case rule: values are owned by a scope; immutable reads may be borrowed; mutable borrowing is exclusive; asynchronous tasks can receive owned values and must not outlive their parent unless explicitly detached. Provide compiler-generated explanations that identify the value, conflicting owner, and exact suspension point. Offer explicit `clone`, shared immutable values and a scoped arena rather than automatically cloning to make an error disappear.

**Implementation considerations.** The parser attaches source spans; the type checker constructs a region/ownership constraint graph; a lifetime solver identifies conflicting paths; the diagnostic engine maps these to plain-language suggestions. Every suggestion must preserve semantics or say when it changes ownership, allocation or copying. Formalize what happens when a task is cancelled while holding resources.

**Trade-offs and evaluation.** Inference cannot make all invalid lifetime relationships safe. Shared ownership incurs bookkeeping; copying uses CPU and memory; an overly restrictive solver rejects valid programs. Test three implementations of the same graph-heavy and async API tasks with developers unfamiliar with the language. Track time, corrections, safety violations, implicit copies and memory per request. Include Rust as a baseline.

### A2. Go: repetitive error handling versus explicit control flow

**What developers report.** In a Go web-handler discussion, some developers object to repeated error checks and duplicated HTTP mapping. Other commenters defend explicit error values because control flow remains visible. These are different preferences, not a consensus. [C3, C4] Go's 2024 survey also identified error-handling verbosity as a reported onboarding issue. [R9]

**Mechanism.** A function returning a value and an error permits explicit checks at each call. In HTTP handlers, the programmer may also map an internal error to a safe status code and message, log a correlation ID, release resources and stop processing. Hand-written repetition can miss a return or leak internal details.

**Candidate improvement.** Define a typed `Result<T, E>` and an explicit propagation operator. Require API endpoints to map all exposed error variants to responses. Supply reviewed mappings for validation, unauthenticated, unauthorized, not found, rate limit, dependency unavailable and internal error. The public response should avoid stack traces or secrets; internal structured logs can include sanitized details and trace IDs.

```text
# Proposed pseudocode, not executable language syntax
fn load_order(id: OrderId) -> Result<Order, OrderError> {
    let row = orders.find(id)?
    return decode_order(row)?
}

# The framework requires an explicit error-to-HTTP mapping.
```

**Implementation and trade-offs.** A typed result is an ordinary tagged union, so failure propagation can compile to a branch and return. Error mapping must be clear in generated documentation and not silently convert every failure into an indistinguishable 500. Retries are not automatic: incorrect retries can duplicate payment operations. Benchmark code size and branch cost and use tests to verify the mapping and resource cleanup.

### A3. TypeScript: types at untrusted boundaries

**What developers report.** A discussion warns that a TypeScript annotation can give a false sense of safety when data from an API does not match the claimed shape. Another commenter points out that validation requirements depend on the trust boundary and failure costs. [C5]

**Mechanism.** TypeScript's static types are erased from emitted JavaScript. A cast or annotation does not automatically inspect an incoming JSON payload. An input claiming to contain an integer can actually contain a string, omit fields, contain unexpected deeply nested data or violate business constraints. [R5]

**Candidate improvement.** Model received bytes as `Untrusted<Bytes>` or another explicit boundary type. A parser must validate size, encoding, schema and constraints before yielding a trusted application value. Generate a JSON schema, server parser, client types and documentation from one declaration, but version them explicitly to avoid breaking consumers.

**Implementation considerations.** Bounds should cover input size, recursion depth, array lengths and processing time; errors should identify a field path without echoing sensitive inputs. Unknown fields need a documented policy per endpoint. Numeric parsing must distinguish integer overflow from invalid syntax, and money should use fixed-precision decimal representation rather than binary floating point by default.

**Trade-offs.** Runtime checks cost CPU and allocations, although generated parsers can be optimized and measured. A schema validates shape and declared invariants; it does not prove authorization or business correctness.

### A4. Language designers: difficult memory trade-offs

**What developers report.** A language-design discussion explicitly considers the difficulty of choosing among borrow checking, reference counting, collection and manual management; another emphasizes how hard a sound borrow checker is to implement. [C6, C7]

**Mechanisms and options.**

| Strategy | How it works | Benefits | Costs and open questions |
|---|---|---|---|
| Ownership and borrowing | Compile-time constraints prevent invalid alias/lifetime combinations | Can avoid per-object collection | Complex graphs and cross-task relationships are hard; soundness is critical |
| Reference counting | Shared objects track references and are destroyed after the final owner releases them | Local cleanup, familiar shared ownership | Counter updates consume resources; cycles need a separate policy |
| Tracing collector | Runtime traverses reachable objects and reclaims the rest | Expressive graphs and simple shared ownership | Collector implementation, pauses/CPU and heap headroom depend on design |
| Arenas / regions | Related allocations share a lifetime and are released in bulk | Fast allocation, predictable bulk cleanup | Escaping references and individual reclamation are constrained |
| Manual allocation | Explicit allocate and free | Fine control | High programmer burden and memory-safety risks without additional enforcement |

**Research decision.** Start with value types, deterministic ownership and explicit scoped arenas. Prototype shared ownership as an opt-in feature. Do not combine ownership, tracing and regions into one default before quantifying their semantics and cognitive cost. Include graphs, caching, event handlers, database results and request-scoped buffers in evaluations. Avoid claiming memory safety for `unsafe` or FFI code without additional contracts and review.

## B. How the proposed native toolchain works

1. **Source and parsing.** The compiler reads UTF-8 source, tokenizes it and creates a source-spanned syntax tree. Syntax errors identify the file, location, expected tokens and suggested corrections in human-readable and JSON formats.
2. **Name and module resolution.** Resolve package identities, imports, visibility and versions against a lockfile. Reject ambiguous symbols and mismatched dependencies rather than selecting a package silently.
3. **Type and effect checking.** Determine types and verify calls, optional values, error propagation and async operations. Record where external data enters and where validated values are created.
4. **Ownership and safety analysis.** Verify moves, borrows, resource destruction, access across tasks and region constraints. Soundness is a design goal requiring a precise model and testing, not a consequence of having a checker.
5. **Intermediate representation.** Lower high-level operations to typed control-flow graphs. Explicitly represent allocations, drops, branches, task suspension and error paths so optimizations preserve observable behavior.
6. **Optimization and code generation.** Run correctness-preserving optimization passes and generate target machine code with a backend such as LLVM. A later independent backend is an optional research project, not a prerequisite for the language to be native.
7. **Linking and execution.** Link runtime components, system libraries and application code for a supported OS and architecture. The OS loads the binary; system calls mediate ordinary application access to hardware.
8. **Verification and tooling.** A single command should format, check, build and test; agent-oriented commands should emit stable structured output. Fuzzing, sanitizers, debugger metadata, profiler support and reproducible artifact generation require separate implementation work.

### B1. Allocation walkthrough

Consider an API server receiving a request, reading a 1 KiB JSON body, validating it, and querying a database. A per-request region could hold temporary parse nodes, while selected values are copied or moved into objects that outlive that request. If the response is streamed asynchronously, its region cannot be freed until the stream finishes or is cancelled. A compiler must reject escaping pointers into an already released region. The runtime should impose body and concurrency limits so 100,000 simultaneous requests do not create an unbounded number of regions. Measure peak RSS and allocations; do not assume that an arena always wins, especially when large objects stay live longer than necessary.

### B2. Boundaries and safe serialization

A user request is authenticated and authorized independently of the JSON parser. The parser enforces input length and field constraints; the service evaluates whether the caller may access the resource; the database driver binds parameters rather than interpolating SQL; the output serializer escapes JSON; logs must redact secrets. The compiler can help maintain distinctions between raw and validated values, but it cannot infer all business policies.

### B3. Cancellation, deadlines and overload

A request-scoped task group gives child tasks a shared deadline. If one required task fails, the parent cancels siblings and awaits their cleanup. If capacity is exhausted, the server rejects work with a documented overload response instead of accumulating unlimited tasks. Database connection limits and outbound HTTP pools need separate budgets. Define exactly which operations are cancellation-safe; a cancelled payment operation may have completed remotely, so it must be reconciled using an idempotency key.

## C. Research agenda to reach the requested depth

The following is remaining work, not a claim that it has been completed:

1. For each of the ten languages, collect current official documentation, security advisories, implementation specifications, maintainer design notes, developer survey results and a balanced set of dated community discussions. Capture version and source date for every issue; distinguish fixed, disputed, implementation-specific and inherent language issues.
2. Expand the comparison to Swift, Zig, Clojure, Erlang/Elixir, OCaml, Haskell, Vale, Mojo and other relevant alternatives, selecting them for specific memory, concurrency or AI design questions rather than claiming a universal ranking.
3. Review primary publications on ownership, regions, gradual typing, garbage collection, static analysis, compiler verification, developer usability and code-generation models. Capture study size, controls, measured outcomes and threats to validity.
4. Define at least 20 concrete, independently testable scenarios such as request parsing, payment idempotency, task cancellation, a shared cache, graph data, embedded targets and AI inference orchestration.
5. Develop a detailed draft language specification and contrasting minimal examples in Rust, Go, TypeScript and the proposed language; validate the existing-language examples with compilers before presenting them as executable.
6. Prepare a target-length report based on actual substance and verify any page count against a specified PDF rendering. Markdown itself does not have a fixed page count.

### Additional community source list

[C1] Rust community: borrow checker learning and workarounds. https://www.reddit.com/r/rust/comments/fpem4q/  
[C2] Rust community: difficulty with async Rust. https://www.reddit.com/r/rust/comments/zf98bw/  
[C3] Programming community: Go web-handler error handling. https://www.reddit.com/r/programming/comments/19309mc/  
[C4] Go community: explicit error-handling discussion. https://www.reddit.com/r/golang/comments/15f7gym/  
[C5] TypeScript community: runtime validation and trust boundaries. https://www.reddit.com/r/typescript/comments/1tujgd6/  
[C6] Programming language design community: choosing memory management. https://www.reddit.com/r/ProgrammingLanguages/comments/1cn0l5s/  
[C7] Programming language design community: implementing a borrow checker. https://www.reddit.com/r/ProgrammingLanguages/comments/1ehowfh/  
