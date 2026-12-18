# Compiler driver punch list

- [x] Execute [direct scalar calls](EXECUTABLE_VALUES.md) through verified SSA
  with the embedded core. `TestExecutableValues*` covers native results and
  rejection; `TestBodyNativePrintFailure` checks status propagation through helpers.

- [x] Lower the checked `main` sequence, not global call order. `TestBodyEntryInterleaved`
  reverses call storage; `TestBodyDriverSchedules` checks stop flags and executes
  the interleaving (`42\n-17\n42\n`). `TestBodyDriverRejectedRebuild` preserves the binary.
- [x] Verify the [handback gate](BODY_FOUNDATION.md#handback-gate), including
  injected output failure (`TestBodyNativePrintFailure`). No wider C subset is implied.

Array semantics, implementation order and storage constraints: [ARRAYS.md](ARRAYS.md).
Keep the full core type check clean. Formatter execution still needs array lowering.

Baseline 480ef2b: main.go parses independent filenames. parse.Module appends
items; the caller must add sources. The grammar permits import expressions
inside bodies and inline types. IR CollectModuleImports alone only sees named
assignments. IR already owns target selection, path precedence, primary identity,
prolog IDs, selective imports, type processing and source-aware reports.
BuildIndexedProgramWithParsedModulesReport needs IDs before it builds its own
index. IndexedProgram.Valid checks consistency, not semantic success. Neither
alias dependency handling nor the parsed import table is a startup graph.

Provisional CLI policy (not language rules): host target, primary directory as
program root, repeatable -I, embedded minimal prolog by default, overridden
by explicit -prolog modules. All modes require a loadable DAG. `-s` and `-t` can check a
library without `main`; default compilation and `-c` run C generation and require
the current supported primary-module entry point. Default builds also link with
host `cc`; `-o` selects a file or existing directory. Type checking still does not
implicitly call `main` or establish a language-wide entry signature.

Work top to bottom. For each item add a failing focused Go test, implement,
gofmt and run it, then make test and test/vet `tup/`, `lib/` and `tools/tupls/` before commit.

- [x] A. Share IR candidate generation before IDs exist. Reuse walkParsedSyntax
  for named, selective, nested and inline imports; ignore comments and strings.
- [x] B. In tup/compiler load only reachable module prefixes, sorted matching
  files into one AST, retaining source names. DFS by resolved path; retain edges
  and postorder. Test platform filtering, relative/root/-I fallback, / imports,
  diamonds, self/indirect cycles, missing modules and broken sibling files.
- [x] C. Bridge paths to final IR IDs once the closure is complete. Test a
  non-first-file diagnostic, primary vs imported main, and prolog ordering.
  Do not infer initialization order from sorted ModuleIDs.
- [x] D. Replace main.go with a testable driver. Exercise exclusive stop flags,
  default all stages, usage errors, syntax vs semantic failures, and real binary.
  Document CLI and limitations in README.
- [x] E1. Track semantic omissions against IR_PUNCHLIST.md. A direct function
  body can now reference a private module integer across files by declaration ID.
- [x] E2. Accept the specified `@type:` namespace in core annotations. See
  TestCoreTypeAnnotations and the type_declarations parser golden.
- [x] E3. Remove literal redefinitions, export the library wrapper over
  internal.BOOL, parse core-bool, and test boolean payloads, storage matching
  and lexical Bool defaulting in call resolution (TestBooleanLiteralBoundary).
- [ ] E3a. Extend immutable literal templates and body references to booleans.
  Test a binding used in both Bool and Int8 contexts and reject an I8-only
  constructor. Check actual source after E4, not only indexed test constructors.
- [x] E3b. Parse negative numeric metadata, including the signed Int64 minimum.
  See TestNegativeAnnotationNumbers and the type_declarations golden.
- [x] E3c. Replace the empty core wrappers with direct storage calls. See
  [intrinsic inventory and C limitations](INTRINSICS.md) for remaining stubs.
- [x] E4. Resolve scalar wrappers through the internal namespace and check
  the real exported Int alias. `TestCoreIntrinsics` validates the 17-file subset.
- [x] E4a. Parse truth annotations and error tuples; record truth metadata and
  resolve `@bool` predicates in `PlanTruthTest` (see `TestTruthPlans`).
- [ ] E4b. Lower conditional and logical tests using the plan. Preserve effects,
  short circuiting and branch narrowing. Emit runtime metadata for dynamic tests.
- [x] E4c. Check `nil: Nil()` using a local zero-field default constructor.
  `TestEmptyExport` checks the real source with a sibling reference.
- [x] E4d. Parse generic aliases (`UnsignedInt[a] = Numeric[a]`).
- [x] E4d.1. Speculative selector parsing accepts `digits[n.mod(base)]`.
  Full `-syntax-check-only ../lib/core` passes. `TestBracketCallSyntax`
  distinguishes ambiguous calls, forced indexing and explicit selectors.
- [x] E4d.1a. Resolve `f[t](x)` for named arrays or array parameters of
  named function references with simple signatures. Check integer keys,
  arguments, effects, and direct nominal results. Revisit single generic
  selectors with concrete use-site bindings (`TestUseSiteSpecializesSelector`);
  test both interpretations with `TestBracketAmbiguityAtSpecialization`.
- [ ] E4d.1b. Extend indexed-call IR to overloaded `index` on custom collections,
  inferred locals and compound receivers. Generalize substitution to nested
  structural terms. Lower bounds/failure behavior and closure invocation in the backend.
- [x] E4d.2. Resolve local single-binder contract aliases and `|` compositions
  before checking bounds. `TestCoreEffectiveContracts` checks the shared and
  signed signatures. `TestCoreSquareBound` checks the real exported `sqr`.
- [x] E4d.3. Follow G1–G9 below. Support generic tuple fields in `Range[a]` (core-range:1).
  Test `lo` and `hi` substitution, forward references and module identity.
  Re-run `go run . -type-check-only ../lib/core` from `tup/`.
- [ ] E4d.4. Check `@type:implements` against the same effective requirements.
  Reconcile checked results and exponent signatures (INTRINSICS.md) first.
  Do not weaken the bound to the operations used by a particular body.
- [ ] E4d.5. Convert remaining numeric helpers to named bounds as their body
  forms become supported. Check `max_digits` and `reverse` argument lowering
  and the overlapping `string` declarations. Extend composition beyond local
  single-binder operation contracts and the current single-field bound.
- [ ] E4e. Test `core = import("core")` with `get = fn() core.Nil { core.nil }`.
  Resolve exported structured result types (currently `TYPE_NOT_FOUND`).
- [x] E5a. Embed the full `lib/core-*.tup` module in the driver by default.
  Explicit `-prolog` modules replace it; `-no-prolog <module-path>` excludes
  individual consumers from implicit edges and aliases. No checkout required.
- [x] E5b. Install exported prolog types before consumer type resolution.
  Cover local shadowing, tuple fields, aliases, signatures, private types and
  excluded dependencies. Ambiguous exports still fail closed.
- [x] E5c. Publish prolog values and functions before direct body reference
  and call collection. Cover `nil`, nested `debug`, exclusions and shadowing.
- [x] E5d. Publish complete same-provider function overload sets. Reject
  mixed-kind collisions and ambiguous names across prolog providers.
- [ ] F. Before emitting startup code settle intra-module initializer ordering,
  effects, forward reads and cycles (SPECIFICATION.md Modules), plus eligible
  main signatures and overloads. Lower module initializers separately from
  export projection. Test a shared dependency executes once, then both clients,
  then primary initialization and only primary main. Requires an execution backend.

## Generic tuple resolution

Test from `tup/` with `go test ./compiler ./ir ./parse -count=1`. Use parsed
source, including real core-range, and check `Valid()` and negative diagnostics.

- [x] G1. Parse mixed plain/constrained binders. Scope parameter identities to
  their owning declaration; reject duplicates, foreign owners and unknown bounds.
- [x] G2. Collect named and ordinal generic tuple fields without assigning layout.
- [x] G3. Resolve open and concrete type applications in signatures, checking arity.
- [x] G4. Substitute fields against actual arguments, including open function terms.
- [x] G5. Reuse applications by definition identity and ordered canonical arguments.
- [x] G6. Build field-matching concrete constructors; validate explicit calls.
- [x] G7. Infer from context and arguments before defaulting literals. Reject conflicts.
- [x] G8. Infer comparison requirements through `include?` and verify call bindings.
- [x] G9. Exercise nested and recursive applications; reject unbounded expansion.
### Generic tuple follow-ups

G1–G9 cover parsed tuple templates, local pure operation bounds, nested
applications/arrays, direct returned projections and concrete constructors.
They are not a whole-body checker. Run `go test ./compiler -run 'Tuple|CoreRange'`
and inspect binding evidence before expanding support.

- [ ] Support open constructor expressions in generic bodies, nested inference
  through constructor fields, field defaults, and imported contract providers.
- [ ] Extend projection checks beyond direct returns and comparison operands;
  handle general control flow, locals, and additional explicit-bound bodies.
- [ ] Extend recursive substitution to generic unions. The current guard against
  runaway expansion is a depth limit, not a layout or termination proof.
- [x] E4d.5: expose concrete integer `string` overloads backed by private `format_int[a: IntegerFormat]`.
  Keep the quotient signed and take the magnitude of the bounded remainder only.
  `TestCoreNumericString` guards the parsed declaration, not execution.
- [x] Resolve mixed integer/Int operations with either operand order. Verify
  overloads with TestCoreIntrinsics and generated C with TestIntegerFormatDigits.
  `IntegerFormat` adds mixed div/mod without imposing them on floating types.
- [x] Check integer parameter defaults (`base: 10`) and both integer string arities.
- [x] Resolve identity and exact widening constructors; reject lossy pairs.
- [x] Bind operation contracts to the constrained input independently of the
  result. Test direct formal returns, mixed operators, comparison results,
  operand order and missing providers (`TestMixedBound*`).
- [x] Check `max_digits`: shadow-aware `sizeof`, integer arithmetic, and
  nested integer switches with explicit fallbacks (`TestCoreMaxDigits`).
  Reject invalid branches without publishing queued bodies from a failed batch.
- [x] Check the `format_int` prefix through `neg`: immutable locals, Bool
  comparisons and disjunction, and early String returns (`TestFormatIntGuards`).
- [x] Preserve `!a` in checked `Numeric` requirements and reject plain or
  wrong-payload providers. `TestCoreIntegerFormatProviders` checks all eight
  callers and their operation evidence against the unmodified core sources.
- [x] Check `max_chars`, including conditional addition and the open call to
  `max_digits`. Validate the target and substituted requirements on the owner.
- [x] Check traditional loop bindings, Bool conditions, positional destructuring
  and header/body steps (`TestBoundedCarriedLoop`). The core provider fixture
  checks both the digit loop and the backward copy.
- [x] Check `n.mod(base).abs()` on the open binder. TestBoundedMethodChain
  distinguishes contract operations from definition-site generic helpers;
  TestCoreIntegerFormatProviders retains the real digit expression.
- [x] Provide `int(a) Int` on Numeric and all eleven core numeric types.
  Convert the bounded digit only. TestConvertedIndex checks the call-site
  diagnostic and concrete lexical `index(String, Int) !Byte` lookup.
  The provider fixture checks all eight callers through the byte binding.
- [ ] Confirm provisional saturation and NaN-to-zero conversion policy.
- [x] Check single-element append/prepend in bounded generic loops, unary
  constructor lookup and `String(bytes)` in the formatter. Reverse ASCII
  digits with a backward copy and add the sign to the finished magnitude.
- [ ] Check break/continue paths separately against the initializer shape
  in loops with accumulators. Track per-use provider selection
  when the same signature is used both lexically and via UFCS.
  Exercise all bases 2–16 including signed minima on a Tuppence backend.
- [x] Relax abs to Numeric via subtraction from zero; format digits with remainder abs.
- [x] Retain the dividend type in mixed remainder, including checked success.
  Test every integer key width on strings and bit reads, and unsigned callable-array keys.
- [x] Delegate Float16/32 string to Float64 and test its direct body and special values in C.
- [ ] Integrate caller-backed float text with the runtime ownership model and
  decide on shortest formatting, precision controls and locale guarantees.
