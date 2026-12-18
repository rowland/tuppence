# Executable values — first native function milestone

Base: `604a86e`, on `main`. Build a real path from checked Tuppence through typed straight-line SSA to sequenced C. Every accepted program must be checked before emission. Do not turn names such as `identity`, `Int` or `debug` into backend opcodes based on spelling.

```tuppence
identity = fn(x: Int) Int { x }
main = fx() _ {
    a = identity(42)
    b = identity(a)
    debug(b)
}
```

Acceptance: compile and link this source with the real core; the executable writes `42` followed by a newline, exit 0. Inspect the emitted call path: it must execute user functions, not just print a constant computed during checking.

## Contracts

- The user clarified that **every initialized loop** constrains both `break` and `continue` to the initializer shape. Correct conflicting language documentation and examples. Do not use the old different-shape `break` examples as architectural requirements. Loops themselves are not an executable-values feature.
- Preserve declaration and type identities, lexical overload selection, definition-site generic semantics and effect checking. A computed value is not a literal template. Evaluate its producer exactly once. Keep source argument evaluation order distinct from formal order. Never use global call storage as the schedule.
- Keep target-neutral typed values and ordered effects. One basic block per concrete function for now; block parameters become function inputs. Verify before emission. Distinguish function-local identities, originating spans, semantic types, storage and absence of a data result. Explicit return terminators; no invented reachable result from a partial body.
- Emit only checked operations. Target a narrow signed 64-bit representation and status propagation, with an explicit data return channel for ordinary calls. No C argument-order dependence. Reject unsupported reachable forms before writing artifacts. Preserve the old entry diagnostics, source correspondence, `-s/-t/-c` boundaries and failed rebuild behavior.
- Keep arithmetic, comparisons, conditionals, mutation, general control flow, closures, dynamic allocation, general tuple and array execution, string output and optimizations outside this first project. Plan later work around these boundaries; no new performance project.

## Independently reviewed slices

1. [x] Reconcile loop rules and examples. List any remaining specification decisions without blocking unrelated work.
2. [x] Define SSA values, blocks, typed parameters, integer constants, direct calls, output and returns. Check ownership, nonzero identities, duplicate or missing definitions, prior definitions, callee/argument/result agreement, effects, entry, spans and terminators. Include deterministic dumps and corruption tests. Do not claim general CFG dominance.
3. [x] Extend checked function bodies to produce and consume typed results from direct calls and return parameters, locals or computed values. Include multiple arguments, named arguments, repeated reads, overload selection, negative effects and invalid links. Verify nested direct calls in written evaluation order; never replay a producer.
4. [x] Lower the primary entry and ordinary concrete functions by identity, including imported targets. Preserve checked plans, exact intrinsic ownership and source provenance. Cover stale/unsupported and partial inputs. Provide a read-only verifier boundary.
5. [x] Emit deterministic C declarations and function bodies, sequenced calls, data returns and status checks. Compile and execute generated C including repeated effects and injected output failures. Integrate through the driver; exercise cross-module, multiple arguments, nested calls, integer extrema, repeated use and negative paths. Keep the prior native subset passing.
6. [x] Run the handback gates. Record results, deviations and open decisions here. Update relevant punchlists to distinguish this executable subset from general SSA and language completion.

Use focused red/green tests and small green commits. Independently review each staged tree, check the exact reviewed pin before commit and re-review corrections. Work locally. If blocked on user input, log the issue and advance independent slices. No weakening guards or silently changing syntax to make a fixture pass.

## Handback gate

- Focused positive and negative tests for each layer; compare selected targets, typed uses and operation order. Require rejection of a bad callee, unsupported nested operand and malformed snapshot; no omitted effects or partially executable prefixes. Run native tests with `cc`, exact output and exit codes, including a standalone build with the embedded core. Use strict warnings and sanitizers where available.
- Run `go test ./... -count=1` and `go vet ./...` in each of `tup`, `lib`, `tools/tupls`; `go test -race ./ir ./compiler ./cgen` from `tup`; root `make test-ir-goldens test-goldens test-error-goldens test test-call-work`. Check formatting, staged whitespace, final status, and hand back verified commit IDs and limitations.

## Decision and blocker log

No outstanding decision blocks this subset. `3660976` corrects the initialized-loop rules and examples; it does not implement loop execution. General effect tokens, branch joins and cleanup remain future work. The core `format_int` helper is not executable through this path.

## Handback evidence

- `3d4d797` defines the single-block verifier. The C emitter (`57ebf70`) was tested against verified SSA before frontend integration. `380d7ac` and `75c641f` add typed local uses and nested producers. Regression tests cover later effects after a failed call plan, wrong nominal types through nested locals and deletion of an effectful child.
- `78fa257` separates the trusted CLI path from public lowering. `Compile` checks once. `LowerExecutable` re-parses and checks caller-owned sources to verify correspondence before using AST positions. This extra work is confined to that public API; a source-free snapshot alone cannot prove the original spelling.
- `f43c58a` integrates the driver. With the embedded core the example above exited 0 and wrote exactly `42\n`. The emitted C calls the helper twice, passing the first result to the second call, then prints the second result. A separate strict C11 build with AddressSanitizer and UndefinedBehaviorSanitizer produced the same bytes and status.
- All handback commands above passed on the integrated code. `TestExecutableValues` exercised imported helpers, named arguments, ordered effects, reuse and integer limits. `TestBodyNativePrintFailure` passed both direct and nested cases; `TestExecutableValuesReject` covered bad calls, overflow and unknown uses. These checks do not establish general executable support for all type-checked programs.
