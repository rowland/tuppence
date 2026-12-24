# IR implementation punch list

For the proposed order of architectural changes and their exit criteria, see
[IR_MIGRATION.md](IR_MIGRATION.md). This checklist tracks coverage, not priority.

- [x] [B2 prerequisite](TYPE_CUTOVER.md#b2-entry-checks-after-b1): bind a
  known `any` constraint in generic signatures and tuple constructors without
  guessing a member. `TestAnySpecialization` checks result reuse and nested
  calls; this does not implement runtime union storage or product sharing.
- [x] [M2b B1](TYPE_CUTOVER.md): publish a tuple application, field and
  literal constructors only with its accepted call. `TestTupleTransaction`
  compares rejected sites with clean controls; `BenchmarkTupleTransaction`
  separates setup and table growth from cold failures and repeated hits.
- [x] [M2a](TYPE_INVENTORY.md): use one exact type comparison for closed
  arguments, including array unions directly and inside applications. Preserve
  source IDs and distinguish unchanged array passing from binder equality.
- [x] [Trace call-result identity](CALL_VALUES.md) through checking and SSA;
  compare native repeated reads with separate calls and record the gaps.
- [x] Separate ordinary concrete nominal call-result typing from execution
  eligibility for inline and bound operands in the linked matrix.
- [x] Propagate straight-line concrete call results through immutable aliases
  without replay. See [alias tests and limits](CALL_VALUES.md).
- [x] Consume established generic substitutions for ordinary nominal call results
  through the same inline, bound and alias path.
- [x] Verify shared typed reads and diagnostic recovery across scalar guards
  and initialized loops. See [control-flow checks](CALL_VALUES.md).

- [x] [Index semantic lookup](SEMANTIC_INDEXES.md#handback-results) during body
  checking and validation. Guard raw versus borrowed results, speculative
  isolation and incremental checker work (`make test-call-work`).
- [x] [Bound provider setup scans](SEMANTIC_INDEXES.md#construction-follow-up)
  for signatures, simple value bodies and tuple result discovery. Guard total
  identity comparisons independently of the slope for additional call sites.
- [x] [Bound ordinary module construction](SEMANTIC_INDEXES.md#module-inventory)
  at fixed nominal and function inventory. Check prefix rollback in IR tests;
  guard ownership, selectors, passes and position builds in `make test-call-work`.
- [x] [Bound signature copying and type identity lookup](SEMANTIC_INDEXES.md#final-scaling-pass)
  on ordinary inventories. Sample dependent batches, prolog injection,
  receiver-module lookup and local aliases without extending the bounds.
  Stop scaling work here; resume checked bodies with computed intermediates next.

- [x] Publish ordered `Function.StraightLine` operations, use links and selected plans
  (`TestCheckedBodyPublication`, `tup/ir/testdata/snapshot/success/checked_body.txt`).
  Partial discovery is not a body; an unsupported entry has no executable prefix.
- [x] [Hand back checked bodies](BODY_FOUNDATION.md#handback-gate) after status
  and corruption tests. General effect analysis and pure-call sharing remain separate work.

This is the implementation checklist for the intermediate representation described in
[IR_DESIGN.md](IR_DESIGN.md) and [IR_OWNERSHIP.md](IR_OWNERSHIP.md). It is ordered by
dependencies rather than by document section. A box should be checked only when the
implementation, focused tests, and readable dumps or diagnostics are present.

### Semantic fixture follow-up

- [x] Compare unit and source coverage and add 162 annotated regression cases
  (see `tup/ir/testdata/README.md`). Reject duplicate private and nested
  formals before IR installation and preserve nested array diagnostics.
- [x] Reserve all module type IDs before generating constructors. Both
  `gap_module_inline_private` orders report `TYPE_NOT_FOUND` on `Private`;
  `constructor_inventory` verifies the corresponding public import.
- [x] Materialize storage constructors on demand for tuple literals and
  field defaults. `gap_tuple_nested_result` needs no helper, and
  `tuple_storage_defaults` shows both defaults applied by `Point.new()`.
  `gap_tuple_default_constructor` checks rollback on an out-of-range field.
- [x] Resolve declared tuple shorthand and explicit `new` against the same
  overloads. `tuple_storage_defaults` shows both plans; `tuple_short_*`
  covers aliases, labels, missing fields, range and direct result errors.
- [x] Locate generic expansion and missing contract targets on the type
  reference, duplicate fields on the repeated label, and name declared tuple
  types in operation errors. Distinguish out-of-range integer defaults from
  missing numeric constructors (`tuple_no_numeric_constructor`).
- [ ] Audit remaining source paths in call resolution and lookup.

## Array integration coverage

- [x] Review array inference, templates, computed-local identity and failures in
  [source fixtures and checked dumps](tup/ir/testdata/README.md). Run `make test-ir-goldens`.
- [x] Check unused computed array bindings without defaulting later concrete
  arguments or returns. Review `array_unused_*` under `tup/ir/testdata`.
- [x] Resolve earlier ambiguous concrete calls from later array uses without
  reordering calls or repeating initialization (TestArrayMultiUseResolution).
- [x] Intersect ambiguous call candidates on shared computed bindings; retain
  argument correlations and reject disjoint choices (`array_joint_*`).
- [x] Check straight-line mutable array initializer sequences and snapshot
  references (`array_mut_*`). Compound updates and storage reuse are separate.
- [x] Check cross-binding array assignments. Preserve the captured source
  separately from the destination's mutable root (`array_transfer_*`).
- [x] Introduce a mutable array from another local. A transfer whose root is
  its own site captures the existing initializer (`array_capture_*`).
- [x] Connect concrete nested array calls to their argument consumers with
  checked expression IDs (`array_nested_call_*`).
- [x] Keep one concrete call ID on an immutable array local. Resolve later
  calls and returns through its binding (`array_call_local_*`).
- [x] Check mutable array call versions after checking their arguments. A
  replacement reads the preceding value and keeps its root (`array_call_mut_*`).
- [x] Bind generic array elements from typed actuals and check operation
  requirements on the nominal element (`array_generic_*`).
- [x] Contextualize generic array literals and carry concrete results through
  nested calls and named versions (`array_apply_*`).
- [x] Preserve the final array call as a direct return and check or infer
  the enclosing result without a synthetic local (`array_direct_*`).
- [x] Infer array results across forward dependencies in nested call arguments
  and local versions without publishing speculative calls (`array_forward_*`).
- [x] Retain ordered single-parameter guard exits with direct array values,
  local versions, parameters or call results (`array_guard_*`).
- [ ] Distinguish a bare final array literal after a guard from postfix indexing
  of the conditional; use explicit `return [1, 2]` in the meantime.
- [x] Infer the union of guarded array exits and publish the entire set to
  earlier and later consumers (`array_join_*`).
- [x] Check whole initializers and typed exits against declared array unions.
- [x] Normalize concrete shorthand and explicit `new` before checking
  arguments. Cover user overloads, generated fields, nested calls, type
  aliases, storage wrappers and unrelated factories (`TestConcreteConstructorPath`).
- [x] Use concrete constructor parameters as array context for both `T(...)`
  and `T.new(...)`. Verify selected constructor and local identity, defaulted
  slots and rollback on a conflicting result (`TestArrayConstructorOperands`).
- [ ] Investigate inline tuple field types `items: [2]Small` (parser) and
  `rows: [][]Small` (type installation). Named intermediate arrays work.
- [x] Check immutable guard-local arrays and nested shadowing, rejecting
  references across sibling guards or into the fallback. Verify rollback
  of failed guarded producers with `TestArrayGuardBlocks`.
- [x] Preserve `!`, `&&`, `||` and nested single-arm conditions in ordered
  array guards. Include inner exits in forward result inference. Keep the
  existing parenthesized inline union grammar during array work.
- [ ] Lower local initializers once at their definition and consume references in
  the backend. Track remaining semantic and storage work in [ARRAYS.md](ARRAYS.md).

## Working rules

- Keep semantic IR and executable SSA as separate representations.
- Keep published snapshots immutable; builders are private and mutable until frozen.
- Keep source spans and origins on synthesized entities so diagnostics survive lowering.
- Keep logical member order separate from physical storage order.
- Do not use `any`, nil type pointers, or missing terminators to represent incomplete IR.
- Add invalid-fixture tests for every verifier invariant, not only valid examples.
- Keep parser goldens separate from IR goldens; update `TODO.md` only for covered work.

## First executable milestone — print an integer

Aim for the smallest real source-to-execution path that prints a decimal integer,
then expand it in small tested slices. This is a milestone, not a decision that
all other existing IR work should be discarded or that the whole language subset
is fixed in advance.

A parser probe at `63b1a6d` accepted `main = fn() _ { print(42) }` via
`go run . <file>`, exiting successfully with **no output**. That only demonstrated
syntax acceptance and did not establish a `print` API. The current contract uses
`main = fx() _ { debug(42) }`; selected prolog `debug(Int) -> Nil` is lowered to
an integer-printing C helper, with `Int` backed by `internal.I64`. A test compiles
and runs the emitted C and checks exact output. The `tup` driver compiles and
links by default but leaves execution to the caller.

- [x] Establish the initial source/output contract: primary-module effectful
      `main`, compiler-supplied effectful `debug(Int) -> Nil`, signed I64-backed
      `Int`, and exact decimal output with a trailing newline.
- [x] Trace the supported source through parsing, semantic collection, call
      recording, prolog candidate resolution, C emission, and native execution.
- [x] Reject unsupported bodies, extra primary declarations, wrong `Int` storage,
      wrong `debug` signature/result, non-integer arguments, and out-of-range
      integers; diagnostics fail before writing a new C output.
- [x] Compile/link via host `cc` by default. Keep `-c` stopping after C
      generation; test execution separately without running code during builds.
- [x] Add an end-to-end integration test that compiles and runs generated C,
      asserts exact output and successful exit, and verifies unsupported inputs
      fail diagnostically without producing C. Keep parser, IR and runtime tests
      distinct.

The current design direction has no labeled or multi-level `break` feature.
Avoid inventing one; separately establish the existing rules for ordinary loop
exits and function `return` before implementing them. Multi-error accumulation,
complex control flow, general generics, ownership optimization and broad runtime
coverage are not prerequisites unless this minimal path demonstrably needs them.

## C backend: primary-module entry point (approved direction)

The first backend milestone is whole-program C generation and execution for the
primary module's Tuppence `main`. The default prolog exports
`debug(value)` and initially accepts/prints integers. Generated source files may
be separate, but they are unified through headers/includes; use include guards or
an equivalent once-only policy so repeated transitive includes do not cause
redefinition. `-c` means code generation only. `-s` means syntax checking only,
`-t` means type checking only, and no stage switch means complete all available
stages by default. These switches are mutually exclusive. Keep integration tests
limited to the currently implemented code-generation subset; compile/run emitted
C and assert exact output when the test toolchain is available.

- [x] Verify the checked IR path for locating the exact `main` owned by
      `PrimaryModule` and its recorded `debug` call. `compiler.LowerPrimaryMain`
      cross-checks the parsed body against declaration/function origins, the
      primary-module declaration and signature, call origin and containment,
      exact integer argument text/radix/magnitude/span and applicability,
      the selected intrinsic owner and prolog provenance before emission.
- [x] Pass a lowered `ir.PrimaryMain` to C emission. `ir.PrintI64Line` takes a
      signed 64-bit immediate; the emitter has no source-level name lookup.
- [x] Bind output through `internal.print_i64_line(value.0)` on the selected
      exported prolog function, not by function or library type spelling.
- [x] Break concrete overload ties for a single in-range integer argument
      through lexical `Int` construction. Prefer exact matches to existing
      casts; retain ambiguity without a usable plan. Raw lookup stays unranked
      with respect to literal defaulting.
- [x] Default integer literals across complete multi-argument calls with
      concrete overloads and typed or in-range integer arguments. Preserve
      contextual construction for a unique match and source order for named slots.
- [ ] Resolve ties involving mixed literal categories separately.
- [x] Resolve the original integer literal through ordinary candidate selection
      and `ResolveCallPlan` before checking the selected prolog intrinsic owner.
      Entry lowering accepts only direct I64 literal construction, not casts.
- [x] Embed the full core module (`lib/core-*.tup`), including `Int: Int64`
      and effectful `debug(Int) -> Nil` from `core-debug.tup`. Install its
      exports (one binding per overload set) in each included module's synthetic prolog
      scope; `-no-prolog <module-path>` excludes modules while bootstrapping.
      `TestCheckExposesPrologIntegerDebug` verifies `Int` lookup, typed `debug`
      candidate lookup, snapshot validity, and that the excluded core module
      receives no aliases. Install provider type batches first, after reserving
      declaration IDs, so consumer aliases, fields and function signatures can
      resolve exported prolog types through the lexical parent.
- [x] Resolve direct prolog value references and nested calls after explicit
      selections. Preserve the defining declaration and empty-constructor type.
- [ ] Lower ordinary assignment locals in calls. Until then, diagnose a direct
      unmodeled local callee or argument that would capture a prolog name.
- [x] Implement compiler-supplied integer `debug(value)` for this backend slice:
      only a selected exported prolog wrapper of `internal.print_i64_line` is lowered
      to a C `printf` helper; the eventual IO library remains separate.
- [x] Generate C for a primary module containing only one zero-argument,
      effectful `main` (original output-only API, inferred `_`) containing positional
      signed-I64 `debug` calls accepting literals or references to earlier distinct
      immutable integer bindings. Allow interleaving. Diagnose unused bindings
      during semantic checking of complete bodies. Translate checked operations
      in order, including the terminal call. Stop on output failure and
      reject unsupported statements before staging C. The C wrapper calls the lowered
      Tuppence main. Unsupported declarations and bodies fail with
      source-located `CGEN_UNSUPPORTED`; malformed intrinsic signatures fail
      semantic checking with `INVALID_INTRINSIC`.
- [x] Add `-s` and `-t` aliases (preserving the long flag names), verify their
      stopping boundaries, and keep `-c` codegen-only. Default runs all currently
      implemented stages through native linking.
- [x] Stage C under `.tup/build/<primary>/<primary>.c` in the primary module's
      directory. Exclude `.tup` paths from discovery. Replace disposable output
      without following links; preserve adjacent sources and hard-linked copies.
      Build caching is deferred indefinitely.
- [x] Place the executable in the working directory unless the caller
      specifies a destination. Keep it separate from compiler staging.
- [ ] Emit multiple C source/header files with one-time include behavior; cover
      declarations/prototypes before implementations, including mutual recursion
      across headers, only as soon as those forms are supported by the backend.
- [x] Add narrow integration coverage: `TestCodeGenerationOnlyRunsPrimaryMainAndPrintsInteger`
      compiles/runs C for both signs, zero, leading-zero decimal, binary, octal,
      hexadecimal and both I64 limits. Linux tests check stdout flush failure.
      The driver protects handwritten C and symlinks on output; `TestNativeBuild` checks the default
      path. Rejections cover non-integer arguments, non-I64 `Int`, un-emitted
      primary declarations, non-Nil `debug` results, and signed I64 overflow and
      underflow. Driver tests cover `-s`, `-t`, `-c`, long aliases, stopping
      boundaries and mutual exclusion. Main-AST and same-span argument-literal
      mismatches are rejected; relative AST paths match indexed absolute paths.
      Full Go and repository gates are run before delivery.

## IR fixture coverage and follow-ups

The data-driven fixture suites under `tup/ir/testdata/` cover indexed semantic
snapshots and diagnostics, including multi-file and cross-module cases; they do
not establish execution. The approved fixture batch covers selective-import
collisions with local values and functions in both orders, competing imports,
private selections, exported overload sets, a provider-file diagnostic, and
nested-parameter shadowing. Harness tests cover diagnostic order and status
checks during golden updates.

The following probes were deliberately not recorded as successful fixtures:

- [x] Index private single-name immutable module integer literals. Preserve the
      template and private declaration when a selective import collides in either
      order. `TestPrivateModuleInteger` and `TestPrivateValueAcrossFiles` cover
      visibility and a direct function-body reference in a sibling source file.
- [ ] Extend private templates to floats, strings and integer tuples individually;
      keep cross-module lookup export-only. Arbitrary initializers, mutation,
      destructuring and runtime initialization remain separate work.
- [ ] Investigate cross-module alias chains through a parsed structural target:
      a probe of `First: lib.Seed; Second: First` reported
      `MODULE_TYPE_ALIAS_TARGET_UNSUPPORTED` and
      `MODULE_TYPE_ALIAS_DEPENDENCY_UNSUPPORTED`. Determine the intended supported
      boundary before adding a success fixture.
- [x] Preserve parsed-module tuple-field `PendingDefaults` during aggregation.
      Parser-to-index tests cover the source-located missing-`Int` diagnostic and
      atomic failure, plus installed defaults across declarations and files with
      a visible configured integer constructor.
- [x] Diagnose unsupported tuple-literal field defaults during type inference with
      `TYPE_DEFAULT_PENDING`, preserving batch atomicity. Parser-to-index tests
      cover ordinary, nested and labeled tuples, source origins and a scalar control.
- [ ] Implement tuple-literal field default lowering; decide evaluation timing and
      effects before assigning semantics.
- [ ] Once supported, add a fixture that resolves a call through a selectively
      imported overload alias; the existing fixture records the exported candidate
      set, not call resolution or execution.

## Reconciliation at `a3c6e92`

The phase checkboxes below describe **complete outcomes**, not whether work has
started. The following inventory records partial progress at the audited commit;
paths name implementation and focused tests, not end-to-end execution evidence.
A `[x]` on an explicitly narrow slice does not imply that its broader phase is done.

- **Phase 0 — contract:** The design records proposed semantic/SSA separation,
  and `IR_OWNERSHIP.md` records unresolved ownership questions. Proposal or
  documentation is not approval of every policy. Conditional numeric defaulting
  is specified for its stated boundary, not for every inference context.
- **Phase 1 — semantic foundation (partial):** Zero-invalid IDs and span values
  exist (`tup/ir/ids.go`, `ids_test.go`, `source.go`). Source-file metadata,
  origins, and diagnostic records exist (`source_files.go`, `source_test.go`,
  `diagnostics.go`, `diagnostics_test.go`); immutable source contents, a validated
  origin table, and full related-location integration remain open. `IndexedProgram`
  validates substantial cross-table invariants (`semantic.go`), but exposes mutable
  tables and is not an immutable freeze boundary. Scopes, declarations, visibility,
  binding-version records, selected expression forms, and deterministic indexed
  dumps have focused coverage (`scopes.go`, `ast_declarations.go`,
  `binding_table_test.go`, `semantic_dump_test.go`); source-backed rebinding,
  snapshot isolation, later-stage wrappers, and complete coverage remain open.
- **Phase 2 — types and checking (partial):** Nominal, tuple, array, union,
  generic/projection and related types, tuple schemas, and exact literal facts are
  represented (`types.go`, `tuple_schemas.go`, `declarations.go`; tests in
  `semantic_tuple_test.go`, `semantic_union_test.go`, `integer_literal_facts_test.go`).
  Selected type construction, applicability and call plans exist; this is not a
  general canonical interner, constraint solver, recursive inference, or general
  purity and cleanup analysis (`result_type_constructors.go`,
  `operation_applicability.go`, `call_resolution.go`).
- **Phase 3 — resolution (partial):** Lexical lookup, selected overload tiers,
  diagnostics, argument/default mapping, generic field and operation requirements,
  and narrow parsed-operator support exist (`function_lookup.go`,
  `call_resolution.go`, `generic_contracts.go`, `parsed_operator.go`, with
  corresponding tests). General resolution, specialization, unsupported forms and
  complete source-backed traversal remain open. In particular, unsupported plain
  call heads and some generic-body arguments can currently be silently skipped
  (`parsed_call_sites.go`); no claim of fail-closed traversal is made.
- **Control flow:** The checked specification/audit tasks below record language
  rules and source investigation. Parser/AST coverage is not semantic analysis or
  execution. The indexed call walker does not traverse control-flow bodies
  (`parsed_call_sites.go`); IR modeling, result analysis, SSA and runtime remain open.
- **Phases 4–7:** `ValueID`, `BlockID`, and runtime/layout/cleanup IDs are reserved
  (`ids.go`), not implemented SSA, a C backend, ownership lowering, or an optimizer.
  Exact integer literal facts are not general constant folding. Design discussion
  in `IR_DESIGN.md` and `IR_OWNERSHIP.md` is not runtime implementation.
- **Acceptance:** Indexed validation, source origins, semantic dumps and focused
  tests exist, but universal provenance, diagnostics, stage verification and
  future-stage goldens cannot yet be marked complete.

### Questions collected for later decisions

These are saved here rather than blocking the tracking update; existing decisions
in the specification remain in force. Revisit in dependency order, and consult the
linked design/audit before choosing an answer.

1. For the integer-printing milestone above, what entry-point and `print` interface
   should the executable use, and what output and integer bounds should be tested?
   Broader source-subset and inference decisions can follow demonstrated needs.
2. What are block declaration visibility and intra-module initializer ordering and
   dependency-cycle rules? Module import/dependency cycles are disallowed; this
   does not settle initializer or ownership/reference cycles.
   Is a final expression required after an unconditional exit? What diagnostic,
   if any, applies to statically unreachable code? (`CONTROL_FLOW_AUDIT.md`.)
3. How should paths with no normal completion be represented independently of
   union membership? How do nested loops select transfer targets, and what
   iterable protocol and effect ordering apply, including zipped iteration?
   Labeled or multi-level breaks are not a designed feature.
4. For unsupported parsed call heads, arguments and control-flow operands, what
   diagnostic policy prevents silent omission while preserving incomplete-program
   tooling? The current silent cases are implementation gaps, not language rules.
5. Which callable compatibility, overload ranking, expected-result selection,
   implicit conversion and finite-union dispatch rules remain to be decided?
6. Reconcile the provisional runtime union/tag layout in `IR_DESIGN.md` with the
   concrete encoding described in `IMPLEMENTATION.md`; what baseline and ABI
   should the first executable subset use?
7. What divergence, panic, cleanup-effect, unwind, cycle, weak/foreign-reference
   and threading policies are required before optimization and ownership lowering?

## Phase 0 — settle the contract before coding

- [ ] Approve the two-stage architecture: semantic snapshots followed by typed monomorphic SSA.
- [ ] Record the initial supported source subset and explicit non-goals for the first executable milestone.
- [ ] Decide the initial rules for literal defaulting and the solver boundary for first-use inference.
- [ ] Decide block declaration visibility and intra-module initialization ordering,
      initializer-cycle and uninitialized-read policy and diagnostics. Module
      import/dependency cycles are disallowed; implement and test their diagnostics
      separately without assuming ownership/reference cycles are disallowed.
- [ ] Model module files as one compilation unit, private/public bindings and the
      public runtime projection; test exported runtime values and concrete function
      references even after inlining, namespace-only exports, privacy, and untyped
      numeric literal templates versus their runtime `Int` fields (other literal
      kinds keep corresponding runtime types). Decide and test import overload-set
      binding versus per-callable module fields, and whether concrete specializations
      of exported generics appear as projection fields versus compile-time-only
      artifacts. Resolve open layout, materialization, shadow-binding and
      type-qualified-function field questions.
- [ ] Model universal function-reference context fields and conditional hidden
      context parameters; resolve lifetime, ownership, empty representation and ABI.
- [ ] Implement definition-module compile-time generic specialization and selector-based
      runtime identity; resolve swizzled-name encoding, collisions, emission and
      deduplication without conflating symbol names with specialization keys.
- [ ] Decide callable compatibility for parameter names, defaults, rest members, and function references.
- [x] A3z: Preserve final concrete rest in private and explicit-result exported
  signatures. Distinguish `...T` selectors from `T` and `[]T`. Record ordered
  pack plans and select applicable same-tier fixed arity first. See
  `rest_overlap_*`, `TestRestOverlapEvidence` and `TestRestCallPlans`.
- [x] Reserve one trailing callable for concrete signatures; check named and
  inline callback types, function references and parameter-returning blocks.
  See `rest_tail_*` and `TestRestTailPlans`.
- [x] Check pure scalar rest callback expressions and enclosing parameter
  references. See `rest_expr_*` and `TestRestExpressionEvidence`.
- [x] Share scalar specialization between named generic references and trailing
  blocks on concrete ordinary and rest calls. Replace the rest-only projection
  and expression paths. Compare `closure_equivalent`, `closure_missing_operator`,
  `closure_missing_named`, `closure_capture`, and `TestClosureSpecializations`.
- [x] Bind `it` independently of explicit binders for single inputs and
  projections of multiple inputs. Compare one tuple with two arguments,
  renaming, ignored fields, out-of-range projections, ambiguity and fixed
  priority in `closure_*`. Reject tuple selectors on an array.
- [ ] Materialize whole multiple/empty input values when needed, check array
  indexing and rest patterns, and extend beyond pure scalar expressions to
  calls, including `examples/functions.tup`'s `people.each()` and effects.
- [x] Check direct scalar guards and lexical `it` in named and anonymous
  specializations. Retain enclosing scalar assignment versions and immutable
  body locals (`closure_flow_*`, `TestClosureFlow`).
- [ ] Extend to branch-local statements, nested callable literals, general
  control flow and both loop/closure nesting orders. Only a function sets a
  return target.
- [x] Check concrete callable parameter invocation, explicit references and
  nested calls (`callable_param_*`, `TestParameterCallPlans`).
- [ ] Extend to open generic signatures, inferred exports, mutable body locals
  and captures of call results through the shared function path. Cover constructor
  callbacks and partial application. Extend named generic specialization to
  field requirements, open calls and more general overload competition.
- [ ] Check generic and inferred-result exports,
  and extend packed binding handling beyond direct argument references.
  Keep semantic plans distinct from runtime pack allocation and cleanup.
- [ ] Decide overload ranking for union parameters, generic candidates, structural adaptation, and mixed specificity.
- [ ] Decide expected-result selection, implicit conversion boundaries, and finite-union dispatch limits.
- [ ] Decide initial effect/divergence/panic policy for optimization and cleanup eligibility.
- [ ] Decide the first runtime representation: tag width, canonical payload layout, and supported union forms.
- [ ] Decide the initial ownership policy for the already recorded open questions,
      including cleanup effects, cycles, weak/foreign references, and unwind behavior.

## Phase 1 — semantic foundation

- [x] Add zero-invalid identity types for modules, scopes, declarations, bindings,
      expressions, types, type variables, functions, files and origins; represent spans
      as values (`tup/ir/ids.go`, `ids_test.go`, `source.go`).
- [ ] Complete ownership, source snapshot and provenance integration for those identities.
- [ ] Add immutable source snapshots and origin/provenance tables based on existing AST offsets.
- [ ] Add diagnostic types with severity, source origin, stable code, and related locations.
- [ ] Add private table builders and validated freeze operations; prevent writable backing slices from escaping.
- [ ] Add scopes, scope entries, declarations, visibility, and declaration collection independent of body checking.
- [ ] Add binding versions for same-scope rebinding, previous-version links, and shared mutable type slots.
- [ ] Add semantic expression alternatives without collapsing unresolved forms into executable instructions.
- [ ] Add indexed, analyzed, and checked snapshot wrappers with validated transitions.
- [ ] Add deterministic semantic formatting/golden dumps.
- [ ] Test same-scope rebinding, right-hand-side lookup, inner shadowing, loop-carried values, and snapshot isolation.
- [ ] Test diagnostics and definition/origin links on incomplete programs for language-server use.

## Phase 2 — types, literals, and a checked subset

- [ ] Add explicit primitive, nominal, anonymous tuple, array, callable, finite-union, open-union,
      and generic-term representations.
- [ ] Add canonical type/tuple-schema interning without erasing nominal identity or recursive declarations.
- [ ] Add tuple schemas for named types, anonymous tuples, formal parameters, captures, defaults, and rest members.
- [ ] Add literal templates that preserve exact numeric syntax and source provenance.
- [ ] Add constraints for equality, literal admissibility, union inclusion, structural adaptation,
      callable compatibility, and required operations.
- [ ] Add dependency-graph/worklist handling for recursive signatures and inference variables.
- [ ] Add direct pure/effectful call plans and explicit return constraints for the initial subset.
- [ ] Add purity and cleanup-effect checks for the initial subset.
- [x] Check complete straight-line bodies after selection and before entry
      lowering. `TestBodyEffectsAndUse` and `error/body_effects.tup` cover
      `BODY_EFFECT` (`fn` calling `fx`), `BODY_UNUSED_PURE_CALL` (statement,
      not terminal result) and `BODY_UNUSED_BINDING` (including an assigned
      effect result). Check immutable duplicates at the second definition.
- [x] Track invalid single-name initializers through ordinary scalar arithmetic,
      nested call arguments and scalar guard returns. Keep independent sibling
      and reassignment diagnostics. See `TestInvalidDependencyProducer`,
      `TestInvalidBindingDriver` and `error/invalid_dependency.tup`.
- [ ] Extend invalid-read checking to generic bodies and incomplete lexical
      environments as their binding information becomes available.
- [x] Check effects of uniquely resolved direct body calls even without an
      executable operation. Ordinary bodies and discarded guard probes use
      the selected declaration; creating a curry is not an invocation. See
      `TestSelectedBodyEffects` and `TestEffectsWithoutExecutableOwner`.
- [x] Check single-name local reassignment permission before installing a
      replacement, independently of literal, operator or call syntax. Preserve
      the previous binding after rejection. See `TestLocalReassignment`,
      `TestRejectedWriteDiagnostics` and `error/local_reassignment.tup`.
      This does not implement general mutable execution or tuple reassignment.
- [x] Resolve direct call operands from immutable integer, float and string
      literals, individually or from a flat positional tuple. See
      `TestBodyLocalTemplate*` for `Graph.Check`, owner/definition/use spans,
      selected formals and constructor plans. This is call-site evidence,
      not a complete execution schedule for mixed or destructured bodies.
- [x] Check immutable literal reads across nested functions. `TestLexicalTemplates`
      checks shadowing and sibling isolation. `TestManyMixedBindingsInScope`
      uses all 288 names across three scopes, alternating single assignments
      with tuple destructuring. `TestManyLiveBindingsNative` separately runs
      257 integer bindings through the existing output backend.
- [x] Guard allocation growth in `TestCheckedBodyScale` and run `make test-call-work`
      to count constructor and visibility lookups for additional core calls.
      From `tup/`, `go test ./compiler -run '^$' -bench CheckedBodyScale -benchmem -benchtime=1x`
      measures Load, Check and Valid separately through 1,024 bindings. The work
      guard does not bound all table scans or promise linear running time.
- [x] Check straight-line scalar results, nested direct calls and computed
      local consumers (`TestCheckedComputed*`, `TestCheckedNested*`). Verify
      typed single-block SSA before emission; see [scope](EXECUTABLE_VALUES.md).
- [ ] Extend effect and use checks across branches and mutable versions.
      Partial discovery is not proof of non-use. Settle explicit discard and
      export policy separately.
- [ ] Unify identical pure calls when the earlier result is available on
      every incoming path (same resolved function, context and argument
      values). Do not speculate onto unexecuted paths or merge `fx` calls.
      Test two consumed identical pure results with distinct use origins,
      different overloads, adaptations and input versions, and a branch
      where only one path computes the value. `TestCheckedBodyRepeatedEffects`
      pins three ordered calls with the same operand; `TestNativeLocalIntegerEffects`
      checks two `debug(x)` effects. Neither is evidence of pure-call sharing.
- [ ] Test literal instantiation, mutable-binding fixed types, exact numeric handling, closure capture identities,
      purity violations, and recursive-inference diagnostics.

## Phase 3 — name resolution and elaboration

- [x] Record selected call sites from parsed function bodies (plain and overload-bracket),
      including direct nested-local declarations, type-owner-qualified callees and
      post-order nested calls; provide the supported `OVERLOAD_CALL_*` and `PARSED_CALL_*`
      diagnostics (`tup/ir/parsed_call_sites.go`, `parsed_call_diagnostics_test.go`).
- [x] Lower supported parsed call arguments to `CallArgument`, including nested calls
      where the selected lowering can determine a result type, with the documented
      type-qualified `new` fallback (`parsed_call_arguments.go`).
- [ ] Cover remaining call heads, argument forms and traversal paths without silently
      dropping unsupported syntax; spreads and some generic-body forms remain unsupported.
- [ ] Collect call sites from control-flow bodies (`if`, `for`, …); not only linear expression trees.
- [ ] Add candidate discovery with lexical locations, receiver home modules, explicit qualification, and source origins.
- [ ] Implement exact, generic, then `any` candidate priority within each location group.
- [ ] Preserve rejection reasons and distinguish preferred-location ambiguity from outer-scope fallback.
- [ ] Implement tuple construction plans for labels, positional arguments, spreads, defaults, rest packing,
      structural adaptation, and explicit conversions.
- [ ] Represent explicit contract members and operations inferred from generic bodies as
      compile-time requirements with definition-site origins.
  - [x] Parse exact integer selectors on contract members without admitting value
        selectors on ordinary declarations, calls or parameterized type heads.
  - [ ] Check optional return-first prefixes against member signatures, reject local
        collisions and preserve distinct inherited requirements through composition.
  - [ ] Compare explicit and inferred literal requirements by value. Preserve the
        original source and validate evidence for ordinary and type-owned calls.
  - [ ] Check construction parity across signed and unsigned storage widths,
        aliases, overloads, shadowing and out-of-range values before specialization.
  - [x] Preserve exact integer requirements through immutable names, alias chains
        and ordinal destructuring alongside typed inputs (`TestConstructorBodyOrdinalBindings`).
  - [x] Check `format_int` with `new = fn(0) a` and `zero = a(0)` instead of subtraction.
  - [x] Execute direct and composed generic literal construction for `Int`/I64
        (`TestGenericConstructionOperands`, `TestGenericConstructionBound`).
  - [ ] Execute construction from typed generic operands using the selected
        type-owned provider. Checking all widths does not establish native support.
- [ ] Lower typed overloadable operators to their corresponding function calls before inferring
      operation requirements; retain original spans and handle specified untyped constant operations separately.
- [ ] Collect tuple-field projection requirements from fields accessed through generic
      parameters; keep these separate from operation requirements.
- [ ] Expose at most one effective contract per top-level generic binder: the explicit
      bound if present, otherwise the grouped inferred requirements.
- [ ] Check generic bodies against explicit bounds at definition time, diagnosing
      uncovered operations and fields without widening the declared contract.
- [ ] Bind concrete arguments and check generic requirements before specialization;
      preserve successful resolutions and report unsatisfied requirements at unresolved calls.
- [ ] Key specializations by generic declaration and canonical concrete type arguments.
- [ ] Add recursive-specialization guards and useful diagnostics for unbounded specialization growth.
- [ ] Add UFCS, operator, constructor, indirect-call, and callable-field resolution rules.
- [ ] Add finite-union dispatch without treating `any` or `error` as finite unions.
- [ ] Add partial-application plans that preserve remaining defaults and slot mappings.
- [ ] Add closure plans with explicit captured value identities and home environments.
- [ ] Add accepted, ambiguous, rejected, and source-order/effect-order fixtures for each resolution rule.

## Control flow — incremental investigation and implementation

This section decomposes the broad control-flow items above and below. The language
specification, `tup.ebnf`, parser/AST and parser tests must be compared before
settling semantics or claiming a source form is implemented. Check boxes only
when the named work and its focused tests are complete. A question is not a
language decision; resolve it explicitly before relying on it for lowering.

### Language contract and parser audit

- [x] Inventory block and conditional syntax, branch values, missing `else`, scope,
      return paths, and source-backed examples; see `CONTROL_FLOW_AUDIT.md`.
- [x] Record that function `return` values affect function return analysis, not
      enclosing conditional or block evaluated types; see `SPECIFICATION.md` § Blocks.
- [x] Document default truth, truth annotations, `true?`, false error and `Nil`
      values, and branch-local union narrowing in the language specification.
- [x] Specify the `nil` result and `Nil` result-type member for an `if` without
      `else`, and document the three-group union-test lowering model.
- [x] Specify branch-local `it` meaning for `if`/`else if`/`else`, lexical
      shadowing, and its other function, switch, and block-argument contexts.
- [x] Specify that `it` in each condition retains its enclosing lexical binding,
      rather than referring to the branch binding introduced by that condition.
- [x] Audit conditional evaluation order and reachability against specification,
      parser, tests, and IR; record the candidate behavior and remaining decision.
- [x] Specify conditional evaluation order, skipped conditions and branches,
      evaluation count, observable effects, and nonlocal exits.
- [ ] Decide diagnostics for statically unreachable code.
- [x] Audit conditional result-type evidence, distinguishing branch results,
      function returns, implicit casts, union representation, and parser coverage.
- [x] Specify set-union joining of normally completing branches, including
      duplicate/nested members, singleton results, and open error placeholders.
- [x] Audit contextual literal evidence and implementation boundaries for
      conditional branch results; distinguish existing call rules from open
      conditional constraint propagation and defaulting decisions.
- [x] Document the narrow concrete function-result proposal and its boundaries;
      see `CONTROL_FLOW_AUDIT.md` before resolving broader contextual typing.
- [x] Specify numeric literal defaulting at the runtime-valued conditional
      boundary; reject the earlier proposal to push the consumer type into branches.
- [ ] Specify representation of paths with no normal completion without
      conflating it with union membership.
- [x] Specify exact untyped integer `+`, `-`, `*`, grouping and unary signs,
      and reusable immutable bindings; preserve typed operator lookup.
- [x] Specify that untyped integer division has an integer result and a floating
      operand requests floating-point division.
- [x] Specify intended core-library division behavior separately from typed
      overload semantics, constant-zero diagnostics, and checked-folding exclusion.
- [x] Specify integer quotient rounding toward zero and the quotient–remainder
      identity for nonzero divisors.
- [x] Specify a compile-time error for untyped constant remainder by zero.
- [ ] Define core-library runtime remainder-by-zero and overflow behavior, floating
      constant arithmetic, remaining operators, and alias reuse separately.
- [ ] Test integer division and remainder for all operand-sign combinations,
      exact and inexact quotients, and large untyped constants.
- [ ] Implement and test constant division- and remainder-by-zero diagnostics;
      implement core library division behavior and test replacement typed overloads
      without imposing core-library semantics on them.
- [x] Fold earlier immutable integer locals inside straight-line assignment,
      call and scalar tail arithmetic. Check repeated dependencies, unused
      bindings and template zero divisors; execute `debug(x * 7)` and chained
      results. Template-dependent intermediates above 65,536 bits currently
      produce `INTEGER_FOLD_LIMIT` rather than expanding repeated squaring.
- [ ] Revisit the compiler resource budget for large exact constants. This
      slice does not add module lookup, alias chains, capture execution,
      mutable/deferred inputs, typed operator resolution or checked arithmetic.
- [ ] Implement and test exact untyped integer constant folding and reusable
      bindings through tokenizer/parser, semantic IR and multiple typed consumers;
      test huge values and typed-operator shadowing without host-width overflow.
- [ ] Test expected concrete results, unconstrained branches, union and overloaded
      contexts, lexical shadowing at each branch, fixed values, and reusable
      direct literals without treating the whole conditional as a literal template.
- [ ] Implement parser-backed conditional result typing and diagnostics with
      tests for same and different types, missing `else`, nonlocal exits, union
      members, and contextual types; do not invent casts to avoid a union.
- [x] Execute consecutive scalar `Int` return guards with immutable call
      bindings between them. Only a failed guard reaches the next bindings;
      earlier definitions stay available through the final scalar result.
      See `TestGuardSequenceNative`, `TestGuardSequenceEffects` and
      `TestGuardSequenceSSA`. These probes return integers, not formatted strings.
- [x] Reuse an immutable `Bool` comparison result for multiple `Int` choices
      in straight-line helpers. Pass the selected literal or reference through
      a typed SSA block parameter before consuming it in arithmetic. See
      `TestChoiceSSA`, `TestChoiceNative`, and `TestChoiceLeftOperand`. This
      checks the sign adjustment in isolation.
- [x] Execute the embedded `max_digits(x, base) + if neg { 1 } else { 0 }`
      for two explicitly supplied, typed `Int` operands. Retain definition-site
      operators and lower the generic helper once for that substitution, with
      I64 `sizeof`, nested integer switches, and fallback cases. See
      `TestMaxDigitsSSA`, `TestMaxDigitsNative`, `TestCheckedIntegerSwitchCall`.
      This computes capacity, not a formatted string.
- [x] Count iterations of repeated `Int` division with `n != 0` and a
      projected counter (`TestIntInequalityDigits`). Zero takes no iterations;
      `format_int` handles zero before its loop. No bytes are produced here.
- [x] Execute `n.mod(base).abs().int()` for `Int` and sum the extracted
      digits in an initialized loop (`TestChainedCarriedReceiver`). This
      proves the arithmetic, not generic formatting or string indexing.
- [x] Execute a literal string indexed by an `Int` parameter, returning a
      signed integer literal on failure and widening the byte on success
      (`TestStringIndexFallbackNative`, `TestStringIndexByteOffsetsNative`).
- [x] Check inline and immutable bound array shifts with a concrete parameter
      element as unary call operands (`TestArrayShiftOperand`, `TestArrayShiftLinks`,
      `TestArrayShiftOverload`). These are distinct checked producers, not storage plans.
- [ ] Lower and execute the checked shift before constructing a string from
      its result. Test `String(array(Byte, 1) << b)` and the bound equivalent.
- [x] Index a literal string from an initialized `Int` loop using a computed
      step-local key. Widen the byte in the step or return from the helper on
      failure (`TestLoopIndexEarlyReturnNative`, `TestLoopIndexLateFailureNative`).
- [x] Carry the successful byte into a loop step and append it to a local byte
      array. Test failure before appending and preserve simultaneous updates
      (`TestMixedLoopSwapNative`, `TestMixedLoopGuardedCountNative`, `TestEmitSSAArray`).
- [x] Return an owned `String` from a projected array with literal capacity.
      Read it after the helper returns, including through a call receiver
      (`TestStringLoopForwardNative`, `TestStringLoopReverseNative`,
      `TestStringLoopReceiverNative`).
- [x] Allow a reservation size from an `Int` parameter or immutable prefix
      local. Verify readback after growth and failure with a capacity computed
      before the loop (`TestStringLoopComputedCapacityNative`).
- [x] Compute the capacity from `max_digits(x, base)` and a conditional
      sign adjustment inside the generic formatter (`TestGenericStringLoopChoiceNative`,
      `TestPublicFormatIntNative`).
- [x] Read a `String` parameter in a guarded loop, including a nested call
      returning owned storage (`TestStringLoopParameterNative`).
- [x] Reverse accumulated bytes in a second initialized loop in the same
      concrete function. Verify projected count, shared capacity, independent
      buffers and both fallbacks (`TestDependentStringLoopsSSA`,
      `TestDependentStringLoopsNative`, `TestDependentStringLoopsSecondFailure`).
- [x] Build the signed result and exercise the public `string` overload
      through the real generic `format_int` for `Int` and explicit bases
      (`TestPublicFormatIntNative`).
- [x] Materialize omitted integer literal defaults on checked concrete calls,
      including `string(x)` and named holes (`TestIntegerDefaultSlots`,
      `TestMultipleIntDefaultsNative`, `TestPublicFormatIntNative`).
- [x] Execute `digits(Int(-123),10)` with an already bound `Int` and a
      literal for a fixed `Int` formal (`TestGenericCountLiteralBase`,
      `TestGenericLoopLiteralBase`). A literal in the binder slot still
      leaves the substitution unresolved.
- [x] Execute a generic switch with an explicit literal in a fixed `Int`
      slot and a typed binder (`TestMaxDigitsLiteralBase`). Require complete
      operation evidence (`TestGenericIntegerSwitchLiteralEvidence`).
- [x] Execute omitted fixed `Int` literal defaults in integer switch and
      loop specializations (`TestMaxDigitsOmittedDefault`, `TestMaxDigitsSSA`,
      `TestGenericIntegerSwitchDefaults`, `TestGenericCountDefaultBase`).
- [x] Execute `max_digits` through inline `Int` constructors and immutable
      straight-line call-result receivers with omitted and labeled bases
      (`TestMaxDigitsConstructorReceiver`, `TestMaxDigitsLocalReceiver`).
- [x] Compare direct, infix and UFCS String concatenation for immutable
      packed and literal locals (`TestConcatBytesTypedReceiver`,
      `TestConcatBytesLiteralLocals`, `TestConcatBytesLocalEvidence`).
- [ ] Extend switch specialization to other layouts separately from `Int`.
- [x] Execute immutable `Int` call bindings before a scalar return guard.
      Reuse the computed values in either comparison, in the explicit return,
      and on fallthrough. See `TestComputedGuardSSA`, `TestComputedGuardReuse`
      and `TestBodyNativePrintFailure`. General statement sequences and nested
      initializer calls before guards remain outside this slice.
- [x] Execute `Int` parameter pairs in scalar guards and terminal `if`/`else`
      comparisons (`<`, `>`, `==`), including swapped and repeated operands
      in short-circuit pairs. See `TestEmbeddedParameterComparisons`.
- [x] Execute terminal `if`/`else` with two checked Bool comparisons joined
      by `||` or `&&`. `TestShortCircuitSSA` checks the RHS bypass and
      `TestEmbeddedShortCircuit` checks both range boundaries natively.
- [ ] Test conditional evaluation order and skipped effects end to end once
      execution exists, including known-truth conditions with effectful evaluation,
      `@bool` tests, nested exits, and short-circuit operators in conditions.
- [ ] Define and validate truth-annotation conflicts and `true?` lookup/signature;
      specify tested-value lifetime.
- [ ] Model distinct scoped `it` binding identities across function parameters,
      conditional branches, switch cases, and block arguments; test nested
      shadowing, outer `it` in conditions, and preserving an outer value through
      another binding.
- [ ] Implement and test truth testing and branch-local `it` narrowing for regular,
      `@true`, `@false`, `@bool`, nilable, fallible, and mixed union values;
      preserve value-dependent members on both possible branches.
- [ ] Model and test union-test dispatch and any branch monomorphization while
      preserving tested-value evaluation, effects, and source-level branch semantics.
- [ ] Resolve and reconcile the remaining block and conditional questions documented
      in the audit, then add specification and semantic coverage for accepted rules.
- [x] Inventory conditional, infinite, and `for`-`in` loops: initializers,
      conditions, iterators, step placement, loop-carried values, and result types;
      see `CONTROL_FLOW_AUDIT.md` for parser evidence and unresolved semantics.
- [x] Reconcile traditional conditional-loop initializer requirement with the
      spec and parser; condition-only traditional loops are not a defined form.
- [x] Confirm `for`-`in` may omit its initializer, as the existing grammar,
      spec and examples indicate; the requirement applies to traditional loops.
- [x] Specify conditional-loop normal results and joins with valid breaks.
- [x] Specify initializer-shape matching for `break` and `continue` in
      conditional, infinite and iterable loops, including implicit `nil`.
- [ ] Check both transfers in each initialized form: accept matching pairs,
      reject scalar-for-pair and incompatible bare or explicit `nil` values.
      Test infinite loops with and without state; only breaks supply results.
- [x] Specify iterable no-initializer normal result (`Nil`) and break-result union.
- [x] Analyze and document initialized iterable normal and break-result typing,
      including an empty iterable and step-shape compatibility.
- [ ] Implement and test conditional-loop result joins for initial termination,
      carried results, multiple compatible breaks, and step-shape checks.
  - [x] Execute statement-free initialized `Int` loops with scalar results and
        an ordinal result projection, including zero iterations and swaps.
  - [x] Execute immutable computed `Int` bindings in trailing steps.
  - [ ] Extend step locals to untyped templates and support mixed state.
  - [ ] Route compatible breaks to the exit and continues to the header.
- [ ] Implement and test iterable no-initializer normal completion, bare break,
      and multiple typed break results, including empty iteration.
- [ ] Implement and test initialized iterable normal and break result joins,
      including empty iteration, tuple state and multiple compatible breaks.
- [x] Specify bare `continue` as `continue nil` only when the loop carries a
      value; without one allow bare `continue` and reject every explicit operand.
- [x] Specify that `continue` supplies the next state and bypasses either step
      placement without bypassing the next iterable value.
- [ ] Specify and test `break` and `continue` targets in nested loops.
- [ ] Implement and test bare and explicit-`nil` continue equivalence in loops
      with carried values, rejection for incompatible `nil`, and bare-only
      continuation in loops without carried values.
- [ ] Implement and test `continue` step bypass and next-iterable-value handling,
      including header and body steps, effects, and exhausted iterables.
- [x] Share expression operations between ordinary and specialized terminal
      `Int` switches. Test a call subject, nested selections, multiple integer
      keys entering one arm, and a common typed join (`TestSwitchRegionEdges`,
      `TestSwitchRegionsNative`, `TestMaxDigitsSSA`). See IR_DESIGN.md,
      “Switch expressions and checked regions”.
- [ ] Inventory `switch` patterns, case bindings, case ordering, result types,
      and exhaustiveness, including open error-placeholder unions.
- [ ] Specify and test `return` and `try` targets, propagated values, nesting,
      and interaction with loop steps.
- [ ] Audit short-circuit `&&` / `||` evaluation and control-flow interactions.
- [ ] Record parser/grammar/spec discrepancies separately from unresolved language
      decisions; align grammar, parser, AST, tests, and examples in focused slices.

### Semantic IR and elaboration

- [ ] Traverse and record calls in conditional conditions and branches, preserving
      lexical scopes and source order; cover nesting and unsupported operands.
- [ ] Traverse and record calls in loop headers and bodies with correct loop and
      block scopes, bindings, nesting, and source-backed diagnostics.
- [ ] Traverse and record calls in switch subjects, patterns where applicable,
      cases, and try/exit operands without silently losing unsupported syntax.
- [ ] Represent structured blocks, conditionals, loops, switch cases, and nonlocal
      exits with validated identities, source origins, and correct scope ownership.
- [ ] Analyze branch results and loop-carried values, including zero iterations,
      exits, type constraints, shadowing, and effect/evaluation order.
- [ ] Analyze case matching and exhaustiveness, error propagation, and short
      circuiting without treating open error placeholders as finite unions.
- [ ] Add parser-backed positive and negative integration tests, invalid-snapshot
      tests, deterministic dumps, and diagnostics for each supported slice.

### SSA and execution

- [ ] Lower conditional joins and loop headers, backedges, and exits to typed
      blocks and edge arguments; verify types, dominance, and terminators.
- [ ] Lower switch dispatch, short circuiting, and early exits with explicit
      evaluation/effect order and cleanup obligations.
- [ ] Execute representative zero-iteration, nested-loop, branch, match, and
      propagation cases; verify results and observable effect/cleanup ordering.

## Phase 4 — typed monomorphic SSA

- [ ] Add function-local value/block IDs and immutable SSA function/program snapshots.
- [ ] Add typed basic blocks with parameters, instructions, terminators, and origins.
- [ ] Add initial instructions: constants, direct/indirect calls, tuple make/get/update, array make/get/update,
      union inject/tag/project, closure make, and primitive operations.
- [ ] Add jump, branch, switch, return, and unreachable terminators with edge arguments.
- [ ] Add compiler-only effect tokens for effectful calls and effect-token block parameters at joins.
- [ ] Lower the initial checked subset into SSA, including explicit block results and loop-carried values.
- [ ] Lower `break`, `continue`, `return`, and `try` exits with their cleanup obligations represented.
- [ ] Add deterministic SSA formatting/golden dumps.
- [ ] Implement `VerifySSA`: ownership of IDs, definitions, dominance, targets, types, edge arity/types,
      complete terminators, union projection proofs, effect chains, purity, and origins.
- [ ] Add deliberately invalid SSA fixtures for each verifier failure class.

## Phase 5 — baseline C execution

- [x] Separate process exit codes from runtime status. `TestNativeExitCode`
      exercises omitted results, inferred results, pure `Int` entries and
      output followed by a result. `TestRejectExitCode` covers invalid entry
      signatures, effects and result types.
- [x] Execute terminal bare `return` in no-result `fx` main, alone or after
      output (`TestNativeExitCode`, `TestLowerExecutableBareReturn`). No
      synthetic integer type or data result is needed for the empty schedule.
- [ ] Future `os.exit`: test early process termination from a helper and
      distinguish it from returning to its caller. No API or cleanup policy
      is assumed by the current entry-point implementation.

- [x] Execute `debug(add(20, 22))` through the selected core wrapper and
      verified `SSAAddI64`. `TestEmbeddedAddition*` covers signed wraparound,
      lexical shadowing, repeated projections and ordered effects. This is a
      named call, not infix lowering or checked arithmetic.
- [x] Execute straight-line unchecked I64 infix `+ - * / %` through ordinary
      lexical calls. `TestRuntimeInfix*` covers precedence, local results,
      replacement operators and ordered effects. Untyped constant subtrees
      still require the separate folding work above.
- [x] Execute named unchecked I64 `sub`, `mul`, `div` and `mod` calls.
      `TestEmbeddedArithmetic*` checks reversed named arguments with effects,
      signed wraparound, zero divisors, minimum divided by −1, operand
      projections and composition. Checked and mixed-width calls remain out of scope.
- [ ] Add runtime type metadata and deterministic reachable-type IDs.
- [ ] Add baseline layouts with logical-to-physical field mappings and alignment checks.
- [ ] Add ABI planning separate from semantic tuple types and overload resolution.
- [ ] Lower block arguments with parallel-copy semantics and temporaries where needed.
- [ ] Emit sequenced C for effectful calls; do not depend on C argument evaluation order.
- [ ] Emit a minimal label/goto backend and compiler-owned runtime.
- [ ] Compile and run representative generated programs; compare values and effect traces.
- [ ] Add sanitizer-backed tests where supported.

## Phase 6 — ownership, storage, and cleanup

- [ ] Add ownership/storage summaries: parameter modes, result ownership, placement, escapes, and cleanup effects.
- [ ] Add storage plans, layout descriptors, ownership shapes, allocation identities, and cleanup identities.
- [ ] Implement conservative borrowed-input/owned-result lowering before consumed-input inference.
- [ ] Implement explicit copy/share, borrow, move, drop, and reuse operations.
- [ ] Lower cleanup on all scope exits, branches, loops, returns, breaks, continues, and error paths.
- [ ] Verify counts never underflow and every ownership obligation is discharged exactly once.
- [ ] Add ownership traces for stack aggregates, heap aggregates, duplicate arguments, nested aliases,
      closures, partial applications, returned values, and early exits.
- [ ] Add tuple-update tests covering field exchange, shared parents, unique parents, and shared children.
- [ ] Add array append/swap/quicksort tests covering growth, old-buffer element sources, aliases, and clone counts.
- [ ] Add union inline/boxed representation and layout-conversion tests.
- [ ] Keep resource cleanup ordering conservative until the final cleanup-effect policy is accepted.

## Phase 7 — optimization and representation expansion

- [ ] Add constant folding using Tuppence arithmetic rules.
- [ ] Add CFG simplification and dead pure-value removal under the selected divergence policy.
- [ ] Add local CSE keyed by resolved callee identity and type arguments.
- [ ] Add ownership-aware retain/drop cancellation and proven last-use moves.
- [ ] Add escape analysis and safe storage reuse after ownership verification is reliable.
- [ ] Add richer layout alternatives only after measuring the baseline: split tags, separate tags, and optional SoA.
- [ ] Add inlining/global value numbering only after provenance and ownership rewrites are verified.
- [ ] Keep unsupported cycles, weak references, foreign references, and threading explicit in diagnostics or design.

## Cross-cutting acceptance criteria

- [ ] Every stage publishes a stated invariant and has a verifier or validated constructor.
- [ ] Every transformation preserves source provenance, or records a derived origin.
- [ ] Every pass has focused tests plus readable semantic/SSA golden output where applicable.
- [ ] Every invalid graph or unresolved semantic state produces structured diagnostics rather than a panic.
- [ ] `make test` passes for every implementation milestone.
- [ ] Documentation and specification are reconciled when an open language rule becomes accepted.
- [ ] `TODO.md` is updated only after the corresponding behavior is implemented and covered.