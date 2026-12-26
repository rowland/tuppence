# Migrating Tuppence to immutable compiler stages

**Proposed implementation order · baseline `3683156ddfa9f2bad3a5e1d7b3c27ea9262db1eb` · design only**

[Representations and their lifetimes](REPRESENTATIONS.md) specifies the destination. This document replaces earlier sequencing advice for the migration. [IR_PUNCHLIST](IR_PUNCHLIST.md) records feature coverage, not the work queue. The old [handoff examples](CALL_HANDOFF.md) are behavioral evidence, not a mandate to preserve its tables or pilot.

## Current checkpoint: U0

At `7467869`, M1 (`9db8dd3`), M2a exact identity (`dee75664`) and M2b/B1
transactional constructor publication (`bfb5a125`) have landed. **B2 is
blocked.** The [indeterminate producer probe](TYPE_CUTOVER.md#restart-evidence)
now has a direct forwarding diagnostic. Seeded selected terminal returns
and tested fallbacks have [bounded closure](ERROR_INFERENCE.md#recursive-terminal-returns).
Next verify provider error identities and outstanding dependency gates. [Error inference](ERROR_INFERENCE.md)
supplies the entry gates. [Union lowering](UNION_LOWERING.md) supplies traces
and a proof ledger, not a second roadmap. Review U0 before coding.

**Original first decision (historical):** separate asking whether a type exists from requesting that it be built. Start with generic tuple applications, where both behaviors and a transaction boundary already exist. Stop after that change and review whether one semantic rule now has fewer states. Do not begin by replacing the whole IR, designing a second checker, or polishing code due for removal.

**Finish line:** move the compiler's existing supported paths to the agreed representations, remove their superseded paths, preserve the accepted language behavior and verify the same executable subset. That is not a claim of language completeness. New execution features and the later self-hosting port need their own plans. Design the interfaces in terms of values, closed choices and transformations that the port can express.

## 1. Keep, refactor, replace, delete

Paths below are relative to `tup/`. Actions apply to responsibilities, not entire files. A check in an independent verifier is not a second production implementation.

| Subsystem / evidence | Disposition | Cutover condition |
| --- | --- | --- |
| `tok`, `parse`, `ast`, `compiler/load.go`, module and import collection in `ir/program_build.go` | **Keep** source syntax, complete module batches, cycle and visibility checks, deterministic file identities. | No migration-specific parser, grammar or source rewrite. Readers must not keep a prior tree alive just to retrieve a name. |
| `ir/semantic.go`, `query*.go`, `compiler/check.go` | **Refactor** `IndexedProgram` into stage-specific inputs. Keep useful lookup indexes, stable references within a snapshot and public hypothetical queries. | Once each downstream client takes its narrower input, **delete** its dependency on the all-stage snapshot. Keep independently checkable public boundaries. |
| `ir/value_identity.go`, `union_members.go`, `generic_call_binding.go`, `generic_tuple.go`, `applied_result.go` | **Keep** the distinction between exact identity, coverage and adaptation. **Refactor** application construction into definition-owned products with a temporary index. | Replace raw-ID deduplication only after canonical equality is demonstrated. Do not globally merge anonymous source rows or substitute storage equality. |
| `ir/parsed_call_sites.go`, `integer_local.go`, `typed_alias.go`, `invalid_dependency.go` | **Replace** coordinated side channels for locals, failed reads, calls and operation positions with one binder producing explicit definition references and failure causes. **Keep** exact integer folds and independent origins. | Signed-off cases cover RHS shadowing, denied writes, captures, aliases, and suppression of dependent errors. Then **delete** backward searches and last-appended-row inference for migrated uses. |
| `ir/function_lookup.go`, `call_resolution.go`, `rest_calls.go`, `operation_applicability.go` | **Refactor** existing selection and slot mapping into transformations from bound operands to typed expressions or template requirements. | Selection, contract witnesses, constructor choices and effects agree cold and warm. **Delete** downstream production rematching; do not delete verification or user queries. |
| `ir/functions.go`, `checked_body.go`, `checked_region.go`, `checked_loop*.go`, `generic_integer*.go`, `array_*`, `integer_switch_plan.go` | **Replace** executable body shapes as sources of semantic facts. Keep transfer semantics, intrinsic contracts and useful scheduling algorithms. | All current region and provider consumers use concrete identities and explicit control. **Delete** redundant plans, alias-only execution rows and shape-specific semantic recovery, not optimized operations with distinct behavior. |
| `compiler/executable*.go`, `primary_main.go`, `ir/ssa.go` | **Refactor** lowering to accept a closed concrete program. Keep entry checks, joins, parallel moves, effect order and SSA verification. | Replace optional terminators and stale payload fields with closed alternatives. **Delete** access to semantic search and generic declarations from lowering. |
| `compiler/executable_source.go`, `ir/checked_body_validation.go`, `ir/semantic_dump.go`, `cgen/ssa.go` | **Keep** distrust of supplied graphs and verify-before-emit. **Replace** checks tied to deleted record layouts with checks at the last boundary that sees both sides. Keep C as a behavior oracle, not the language model. | No removal until same-type substitutions, corrupted edges and forged plans are rejected. Update only dumps intentionally changed by a representation transition. |

**Delete nothing wholesale at the outset.** Stop investing in the temporary handoff, eligibility classifier and per-case execution scaffolding. Remove individual obsolete readers in the same reviewed change that migrates their final caller. An adapter may translate data once; it may not choose a winner, recover by retrying the old checker or introduce a second truth for one source expression.

## 2. Dependency order and exit decisions

The numbers are review checkpoints, not commits. Each step has a finite responsibility. Work in small commits by operation; do not start the next checkpoint automatically. A later checkpoint requires its own worked input/output examples and named deletion list before implementation.

| Checkpoint | Requires | Transformation and evidence required to exit |
| --- | --- | --- |
| **M1. Read versus build** | Approved plan | Execute §3 only. Frozen replay cannot create a type; a private build can. Remove the nullable allocator convention from this path. No language or identity change. **Stop for review.** |
| **M2. Concrete type inventory** | M1 | Separate symbolic terms from closed type products. One definition-owned identity per canonical key across signature, construction and result paths. Verify §4 T. Remove per-consumer application scans and raw-ID duplicate policy for closed products. Do not change structural equality to make interning easier. |
| **M3. Bound values and typed expressions** | M2 | Bind reads to definitions; check concrete uses and generic recipes with existing lexical rules. Make pending, rejected and blocked analysis distinct from successful operations. Cover §4 B, D. Delete duplicate resolution for migrated callers and erase template evidence only after its last semantic consumer. |
| **M4. Concrete functions** | M2, M3 | Expand validated demands in the defining module. Source lookup never sees generated overloads. Verify §4 F. Replace declaration-only callee keys in the existing generic execution subset. Retain the current backend admission limits. |
| **M5. Regions and value SSA** | M3, M4 | Feed existing straight-line, guard, switch, initialized-loop, array and string paths through concrete operands and explicit region exits. Preserve obligations before optimization. Verify §4 V. Remove legacy body alternatives as their consumers migrate. |
| **M6. Storage and emission boundary** | M5 | Express current ABI and layout choices outside semantic types; narrow C emission to verified storage inputs. Verify §4 S for the supported subset. Prove prior roots can be released and remove the last production readers of discarded evidence. **End core migration.** |
| **M7. Aggregate and owned representations** | M6 | Extend transfer planning to mixed widths, fields, arrays, recursive indirection and owned payloads. Prove both directions, borrowed and consuming paths, lifetimes and cleanup counts. Remove scalar-only admission only for verified layouts. |

**How to cut over without running two compilers.** M1 replaces one capability boundary at all its callers. M2 preserves source-use identities by mapping them to a distinct product, not rewriting source IDs. During M3–M4, migrate one producer and all its direct readers together. Typed generic bodies can produce recipes while concrete demand expansion is still absent: retain the existing generic path for an operation family until its replacement can consume the recipe. Do not publish a recipe as a concrete body. If a slice would require reconstructing old semantic facts from the new result, move its reader into the slice or combine the dependent cuts before landing. No permanent compatibility mirror. M5 changes region forms from the inside out: shared operand/exit rules, straight-line, branches and joins, then loop backedges. M6 adds only the bounded closed-union proof below, not a general runtime.

### Union acceptance gates in the existing order

- **M2b.** After the inference gates, reuse closed products across signatures,
  constructors and returned applications. Validate immediate field categories
  after alias resolution and substitution; reject mixed fields before publication.
  No runtime numbering yet.
- **M3.** Bind once. Check injection, widening and proof-required projection
  through the same rules for calls, initializers, returns and reads. Reject
  implicit singleton extraction and invalid narrowing.
- **M4.** Specialize on the static union argument, not the selected member.
  Verify cross-module reuse and rollback. Keep storage helpers private and later.
- **M5.** Build partitions and typed edges for `try`, type tests and the runtime
  caller. Verify joins, unreachable edges, stale proofs and single evaluation
  before optimization. No tags in value SSA.
- **M6a–b.** Close runtime demand after specialization; test deterministic
  indices and overflow. Plan per-use layouts and agree on ABI positions for
  empty and `Int` payloads, including arguments and returns.
- **M6c–d.** Plan every member transfer, lower to explicit storage operations
  and reject unsupported conversions before emission. Verify layout and
  lifetime evidence independently. No silent fallback to old lowering.
- **M6e–f.** Execute the [worked program](UNION_LOWERING.md#one-value-through-the-stages),
  `!Nil` and ordinary union controls. Compare status and both streams.
  Replace the [entry bridge](IR_DESIGN.md#process-entry) with ordinary
  partitioning and dead-edge elimination; remove tracking with its last reader.
- **M7.** Demonstrate the [owned message trace](UNION_LOWERING.md#three-functions-one-owned-message).
  Track open `any`, full switch and generic execution separately. Display
  derivation and serialization need independent language decisions.

M1 landed at `9db8dd3`. See [Concrete type inventory](TYPE_INVENTORY.md) for the proposed M2 identity, ownership and cutover decisions. The M1 description below refers to its original baseline.

## 3. M1: first independently testable change

### Why here

`ir/generic_tuple.go:264–341` combines an application lookup, arity diagnostics, private reservation and recursive field construction. `tupleBuilder.add == nil` means read-only replay. `ir/array_nested_calls.go:165` and `applied_result.go:44` manufacture a builder with empty extra storage for reading. `applied_result.go:77` invokes the same `apply` as a writer; the anonymous-shape path at the end of `resultTerm` also distinguishes read from build. `parsed_functions.go:796–807` stages signature types, while `tuple_application_calls.go:130–158` owns body staging and constructor publication. These are different allocation contexts, not different application semantics.

This is smaller than changing `BodyOperation`, whose producers and readers include conditionals, switches, arrays, generic bodies, loops, verifiers and C lowering inputs. It directly tests immutable reuse without implementing a whole-body classifier. It **does not** cure repeated overload resolution; that is M3's deletion target.

### Contract

```text
findApplication : VisibleTypes × Base × OrderedArgs → Found(TypeID) | Missing
instantiate     : TypeTransaction × Base × OrderedArgs × Origin
                    → Built(TypeTransaction, TypeID) | Rejected(Diagnostic)
replayResult    : FrozenTypes × SelectedSignature × Inputs → Known(TypeID) | Unavailable
```

Logical shapes, not three new public APIs. A frozen reader has no allocator, publication method, writable overflow table or mutable diagnostic sink. A transaction has a read view of its base plus its own staged rows. Both use one application equality predicate and one traversal for substituting result terms. Give that traversal a narrow operation for resolving a requested shape: a frozen implementation only finds; a transaction may ensure. No boolean mode flag, dummy builder, untyped `any` payload or second copy of `resultTerm`. `Unavailable` is local to read-only replay; do not collapse malformed input, invalid requirements or building errors into a query miss.

**Preserve in M1:** exact existing base and ordered argument IDs, including symbolic arguments; existing validation and diagnostic priority; use origins distinct from definition origins; array forwarding and anonymous shape matching; constructor and ID allocation order. Preserve the existing private builder's arity check, lookup before expansion-depth rejection, reservation before descending into fields, and `TYPE_EXPANSION` behavior. A frozen reader never sees a transaction's reserved rows. Publication belongs to the enclosing signature batch or successful body transaction, not to a nested hit. Keep hypothetical queries read-only even when a request could be satisfied by construction. Do not implement a global cache or change open-term semantics in this slice.

**Measurement boundary:** frozen replay starts with an already selected signature. Measure it separately from speculative candidate matching. In `ir/generic_call_binding.go:116–128`, checking a union formal can construct private types and copy the type table. Preserve that isolated work in M1; it is neither a frozen read nor permission to publish a speculative type. The no-copy criterion below applies to frozen replay.

### Worked trace and gates

For `Box[t] = type(value: t)` and an established result `Box[Box[t]]`, let the input snapshot contain the template and `Word`, but neither concrete application. The expected trace is:

| Operation | Result | Observable inventory |
| --- | --- | --- |
| Replay with `t=Word`, raw and indexed | Unavailable, no new diagnostics | Original snapshot unchanged |
| Private request | Build inner then outer, each once | Two new products visible only to the transaction |
| Repeat inside the transaction | Same outer ID | No new type or constructor |
| Sibling transaction for nominal `Other` | Different semantic product; sibling-local IDs may coincide | Neither sibling overwrites the other's staged fields |
| Reject or abandon | No publication | Original snapshot and unrelated diagnostics unchanged |
| Commit a successful trial, then replay | Same outer identity as the committed row | New snapshot has the two applications; frozen source still unchanged |

1. **Before changing production code:** lock the trace, including mutation of retained inputs and malformed arity, in a private archive. Add a guard demonstrating the old read path requires a builder; do not invent a failing behavior if the public result is already right. Write the read-only contract test against the intended capability first. Include signature construction, explicit tuple construction, selected results and both query modes. Use existing tests rather than duplicating their matrices.
2. **One shared implementation:** extract lookup, separate the writer's reservation from replay, then remove read-only builder construction and nil-allocator branches from application and dependent shape handling. Keep writer-only staging, diagnostics and public query results unchanged. Review any new abstraction against a simpler pair of pure lookup and writer operations.
3. **Acceptance:** compare diagnostics, type rows, constructor rows, spans and current dumps; require no golden changes. Verify abandoned/sibling trials and retained snapshots with spare slice capacity. Corrupt an application argument, owner or member and confirm validation rejects it. No additional full type-table traversal per lookup, no new per-read table copy, no source or backend feature change. Reject the change if the read side can still allocate products or publish, or two traversals now implement substitution.
4. **Stop:** report which branches were deleted, focused evidence, cost and final gate. Revert the isolated slice if it merely renames `tupleBuilder` or broadens behavior. Do not begin M2 without approval.

**Baseline run:** in a fresh archive of `3683156`, from `tup/`, the following passed all 11 matching top-level tests. They characterize current identity and isolation, not a proof of the proposed split.

```sh
go test -vet=off ./ir -run '^Test(AppliedResult.*|NestedApplication.*|ResultSubstitution.*|AnonymousInstallationOrder)$' -count=1
```

## 4. Non-negotiable behavioral checks

The cases below govern the checkpoint that owns them. For unsupported future forms, require an explicit unsupported boundary and a design example, **not implementation just to mark this migration complete**.

| Gate | Positive and adversarial controls |
| --- | --- |
| **T · type identity** | Two importers, reversed order, alias and independent equal anonymous arguments reuse a product. Distinct nominal wrappers, phantom arguments, different extents or ordered arguments do not. Compare canonical meaning, not assigned numbers. Separate open terms. Test finite recursive construction separately from finite layout; a slice can terminate where an inline fixed-length array cannot. |
| **B · binding and calls** | Inline vs bound vs alias; `256` at Wide/Octet/Wide; reversed labels with distinguishable effects; contract failure allows outward search. A caller-local provider cannot change a declaration-site requirement. Residual callable schemas distinguish changed or absent defaults; compatible curry shapes can share code without sharing captures. |
| **D · diagnostics** | `first(x,y)` with conflicting repeated binder, alias and dependent use, then independent `take(y)`: two ordered primaries, no cascade. Repeat with duplicate labels and no stored producer. Preserve deferred and silent-rejection distinctions. Reject a forged same-type read before discarding its source witness. Check-only success never promises runnable code. |
| **F · specialization** | One source declaration plus canonical arguments including relevant enclosing type bindings; captured values excluded. Different callers share the same instance. Retain chosen providers through expansion. Distinguish an indeterminate signature cycle, a legal recursive reservation and unbounded growth. A failed group publishes no executable body. |
| **V · evaluation and control** | `choose(b: trace(2), a: trace(1))` prints `2`, `1` and returns `1`. One bound producer read twice versus two written calls: verify unoptimized SSA and native effects. Loop initializers once, old carried state for all next operands, correct break/continue shape and no leaking locals. No rejected prefix. Corrupt operands, edges and effects independently. |
| **S · storage and lifetime** | Preserve logical `it` including the `f3` example regardless of split argument passing. Runtime tags, when emitted, use dense concrete indices and a reference bit independent of ownership. Preserve exit cleanup before optimization. Drop old compiler roots and still verify, render diagnostics and emit. No per-row arena deletion. Keep native byte lengths, status, stdout and sanitizer controls where already supported. |

## 5. Review and stopping policy

- Freeze the baseline before each checkpoint. Compare behavior to the specification and worked expectations, not only to the old compiler. Stop and record a material conflict; don't silently bless either answer. Record unrelated defects in the backlog. No side projects.
- For M1 measure frozen hits and misses and transaction reuse at fixed inputs with growing unrelated inventory. Compare allocation traffic and scans to the same toolchain and baseline. No additional scans or table-size-dependent allocation. Establish test-only measurements on unchanged production code first. For later stages define their workloads and numeric limits before implementation, including retained roots where relevant. Do not transplant a `main` benchmark as proof that a helper participated.
- `make test-call-work` had a recorded fixture failure during P0 (`growth` and `distinct`, unused `v0`). Recheck before relying on it. If still broken, repair only the fixture in a separately reviewed prerequisite for the affected scaling comparison. Never weaken a diagnostic or report an unobserved pass. M1's isolated measurements do not substitute for this broader gate.
- Use red/green checks for each changed contract, focused tests per commit and independent review of exact candidate trees. If parsed-call traversal changes, run the repository's parsed-call regression group. Run one primary `make test-final` on the reviewed implementation candidate; include the applicable performance and native controls separately. This plan itself changes no implementation and needs no golden regeneration.
- **Deferred work:** new closure execution, full currying, runtime module projection of specialized members, general union/array ABI beyond the selected M6–M7 cases, foreign calls, ARC implementation, optimization expansion and porting the compiler. Preserve design constraints; schedule these only by explicit decision. No automatic audits after M6.
