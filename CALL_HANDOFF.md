# P0 · One decision per ordinary invocation

> Historical proposal. [Representations and their lifetimes](REPRESENTATIONS.md) supersedes the temporary handoff and pilot plan. The examples characterize the old compiler, not required future record layouts.

Design for review, not implemented. Baseline `6e6c3aa34005deab0134f5f94e86ab0ddae0043d`. This is the worked pilot from [the architectural assessment](ARCHITECTURE_ASSESSMENT.md), not a new audit list. Source paths below are relative to `tup/`.

**Recommendation: pass the resolver's answer forward. Do not build a second body checker or add a permanent call cache.** A successful resolution answers “what does this invocation mean?” The existing checked body separately answers “can this body be scheduled?” Neither answer requires looking up the original name again. Public queries and independent verification are different clients and still perform their own checks.

## 1. Boundary and constraints

The first unit is a non-entry, non-generic, straight-line `fn` or `fx` with an explicit scalar result. Allow immutable single-name definitions, aliases, standalone calls, nested calls, a final value or terminal `return`, parameter reads and integer literals. Include the negative forms of those same sites. Callees have fixed arity, explicit scalar signatures, no defaults and either no binders or one unconstrained binder used directly in parameters and result. Permit positional and named arguments, and an explicit type selector. Require closed integer wrapper types, including distinct same-storage wrappers. No new literal defaults, implicit conversions, inference, or runtime support.

Start more narrowly than the eventual shared resolver: a direct, unqualified head with a single visible function declaration and no alternative lookup route. This is not “one winner after ranking.” Exclude competing overloads, local head shadows, implicit receivers, user casts or custom literal construction that could change the outcome, incomplete declarations, requirements, captures, `any`, aggregate results, short circuit, branches, loops, operators, partial applications and generic **callers**. Include ordinary compiler-provided storage construction for a known wrapper. Do not use the function's executable status to decide eligibility. The existing checker owns everything else, including `main` and library helpers outside this envelope.

**Routing without another semantic pass.** The body inventory alone is insufficient. At `program_build.go:87` collect a temporary per-top-level-item syntax summary alongside the existing `walkParsedSyntax` callback (`parsed_functions.go:143`). Only single function items qualify. Reject nested functions and unrecognized shapes; inspect the body block's immediate statement roles and each visited node's immediate edges for assignments, bare heads, selectors, labels, literals and terminal-only returns. Accumulate sets of head, selector and bound names, not operand types. The walker deduplicates nodes (`parsed_function_preflight.go:117`); this summary is an order-independent veto, never a source of occurrence IDs, lexical reads or evaluation order. Disqualify uncertain ownership or shared syntax. Join the item to its installed owner at ordinary body entry; discard the summary after routing. Missing preflight or ambiguous ownership stays outside. Combine these facts with the declaration/name indexes to establish a conservative certificate for the entire body before its first decision. Check syntax shapes and header metadata only. For example, a single matching spelling in the frozen visible name inventory with no import, lexical competitor, value/type collision or local binder of that spelling suffices; uncertainty excludes the body. Require a closed wrapper inventory for the relevant types, including selector names, with no competing casts or constructors. A generated storage constructor is a capability of its type, whether installed yet or not. Any growing provider set, missing metadata or need to run applicability to decide coverage means “not certified.” Record the reason in test instrumentation, not a source diagnostic. The certificate does **not** decide whether operands match, labels repeat, a binder is established, or an effect is allowed. These are cases the pilot must handle, not reasons to leave it.

Do not add a standalone AST walk, scan the program per site, or duplicate visibility rules. If the existing inventory cannot establish this cheaply, use the narrower alternative: pass the already obtained selection directly to planning in the existing final publication path, without routing bodies. That proves only removal of a rematch, not P2. Stop for design review before claiming wider coverage. Never try one checker and retry with another on failure.

## 2. Data model: a short-lived answer, not a second IR

These are logical fields and lifetimes, not a demand for a Go struct per row. Use the existing builder's pending body and selection storage. Keep the source graph immutable. No new public fields on `IndexedProgram` or `Query`.

| Fact | Representation and writer | Lifetime / reader |
| --- | --- | --- |
| Occurrence | Collector: owning `FunctionID`, written span, and owner-local **completion ordinal** after children. Also carry the current diagnostic insertion slot and stable tie order. A valid stored `CallExpr.ID` links to this occurrence, not vice versa. | Reserve even when validation rejects the call. A missing row never borrows the preceding child's ID. Ordinal is not an SSA instruction number. |
| Written operands | Collector: `CallExpr` with scope, selectors and `Arguments` in source order. Keep original spelling, local template witnesses, `FromCall` for an inline child only. | Retain existing published evidence. The resolver's normalized `CallCandidateResult.Call` is the planning input, not a replacement for source evidence. |
| Definition and read | Binder: parameter slot, fixed definition, reusable template or unavailable definition with cause. `templateEnvironment` carries a fixed producer's result and identity. `bodyAlias` preserves the immediate edge; `BodyUse` and private `bodyOperand` preserve written reads. | Resolve before installing the LHS. An alias shares its producer; a template retains its literal, not a constructor. `BodyUse` indices are one-based; a literal has neither index. |
| Selection | Resolver: borrow the existing `CallCandidateResult` for the normalized call and surviving candidate, including `GenericBindings`, `OperationEvidence`, `FieldEvidence` and any failure evidence. | One builder-owned result per stored pilot site through the last reporting/publication consumer. Do not copy the call and candidate vectors into a second table. Discard losing trials. |
| Adaptation | Shared argument planner: `ResolvedCallPlan.Function` and `Arguments` **in source order**. Each argument's `Parameter` is the zero-based destination. Keep `Source`, `Adaptation`, `Constructor`, `Storage`, `Cast` and `ResolvedType` under existing rules. | Plan once when closed; no rest/defaults here. A concrete literal need not populate `ResolvedType`; use the substituted formal. Transfer a detached plan to a published operation only on body success. |
| Result and effect | Resolver: substitute the declaration's result with the selected binding; take the selected declaration's effect. | Available for nested and named consumers immediately, even if no executable body can be built. No type guessed from the destination. |
| Failure | Site visitor: status, optional primary diagnostic payload or link to the earlier cause, phase and insertion position. | Use immediately to block dependents. Report once through the existing ordered diagnostic machinery. Do not retain private AST pointers or failure chains in emitted code. |
| Schedule | Body publisher: `BodyOperation.Call`, `Uses`, `Plan`, `Result`, `Effect`, source and definition spans. | Only a complete supported body owns executable operations. Preserve independent read evidence and detached sources. Free private decisions after reporting, publication and existing downstream selection consumers. |

**Identity rule.** One written occurrence has one outcome in this body build. Identical text at different occurrences is not a common subexpression. Key stored lookups by `ExprID` in that build, not by name, span alone, table index or a pointer into a growing slice. Unstored failures are returned directly and ordered by the existing diagnostic queue. Discard temporary associations with a rolled-back builder. No cross-build or cross-specialization reuse.

### Outcome contract

| Outcome | Permitted observations | Forbidden inference |
| --- | --- | --- |
| Ready | Unique declaration, all required bindings and evidence, complete argument plan, concrete result and effect. | Does not guarantee `checkedTarget`, SSA or C support. |
| Pending | A reason and any independently established facts. Example: only a literal for an unbound `t`. A known effect of a uniquely selected declaration can still be checked. | No placeholder type, guessed binder, eager no-match error, executable operation or retry triggered by another call warming a constructor. |
| Rejected | Independently established failure; keep the existing specific diagnostic when policy calls for one. A structurally valid failed call may have a row; duplicate labels need not. | No winning plan. Inapplicability alone does not introduce a new all-literal or unknown-head diagnostic. |
| Blocked | Required input unavailable. Carry its cause or pending reason; still visit independent operands and explicit type names. | No derivative no-match or invented result. No duplicate primary. |

A caller's forbidden effect or incompatible return is a **use error**, not loss of the selected callee's result. Preserve that fact for checking later independent uses; reject the enclosing executable body. Failure to schedule an otherwise valid operation is **unsupported**, not a fifth resolution verdict. Preserve existing unsupported spans and diagnostic behavior. Missing evidence where the closed certificate promises a complete plan is an internal design/test failure, not a new source error or a fallback. For truly unbound generics retain current deferred behavior; this pilot has no solver worklist.

## 3. Processing sequence and deletion map

1. **Collect in the existing walk.** Use the prior lexical environment for the RHS. Visit arguments in written order, child before parent, retaining each returned operand outcome. Check independent children even when an earlier child fails. Validate shape and selectors. Finish each site once, including a failure with no `CallExpr`. Use the existing write check; an accepted fresh name with failed RHS hides outer names, a denied replacement cannot erase the earlier definition.
2. **Resolve against a stable provider set.** Stage constructor availability in the existing private probe. Map arguments to formals before testing literal fit; bind from explicit selectors and typed operands only. Carry the candidate's original `genericArgumentMatch` through selection to the shared planner; do not reconstruct `ArgumentsDeferred` from `GenericCallBindings.Deferred` (the latter also covers missing type arguments). Preserve the selected declaration's parameter terms, rather than overwriting them with concrete types. One resolution transaction may probe a candidate and prepare constructors; count that work separately. A trial cannot publish a winner. Reuse the surviving match after constructor publication only if its inputs and IDs are stable; otherwise perform the sole final selection on the committed inventory. Never reuse a trial-only ID.
3. **Finish the answer.** `planArguments` can consume the normalized call, original function and winning match directly. Keep one shared slot-mapping algorithm; recomputing a deterministic permutation during planning is not another overload choice. With deferred literals require all binders established, a complete successful plan and constructor evidence for each literal. `Deferred` alone neither authorizes nor forbids a result. Substitute through the shared result routine with this plan. No new structured types are needed for the pilot. If a target is genuinely open, retain its reason and stop short of scheduling it.
4. **Consume immediately; publish later.** Return the root answer explicitly to dependency checking, nested operand construction and local installation. A failed alias forwards its cause without copying diagnostics. Queue ordinary resolution failures using existing phase/slot order; preserve immediate parse/name errors, child-before-parent effects and terminal return checks. Do not sort by byte offset. Outside-pilot sites remain in the same ordered stream. Check effects even if an earlier operation failed admission. Keep the terminal operand, not the last successful child.
5. **Close the body.** Admission consumes the same evidence and plan, including the unsubstituted formal for executable integer restrictions. No plan lookup through the public API. A rejected, pending or unsupported body cannot publish a runnable prefix. Do not erase diagnostics, valid source rows or successfully analyzed unrelated functions. Preserve source comparison, snapshot validation and SSA verification as separate trust boundaries.

| Baseline location | Change for certified sites | What stays |
| --- | --- | --- |
| `invalid_dependency.go:84–110`, `parsed_call_sites.go` | P1: replace “last call appended” and suffix-based success inference with the returned root verdict. | Independent child visits, name/write checks and diagnostic ordering. |
| `rest_calls.go:82–136`, `function_lookup.go:163+`, `generic_call_binding.go:5–23` | P1: carry the selected match out of existing resolution. Distinguish constructor inventory probes from the final decision. | Public candidate queries and ranking policy. No duplicate resolver. |
| `applied_result.go:11–39`, `array_nested_calls.go:74–155` | P2: avoid the install-time ranking for certified scalar signatures; nested and named reads take the returned result. Feed the existing plan into deferred-result checks. | Structured result installation outside the certificate; independent public replay. |
| `checked_body.go:228–233,454–468`, `array_nested_calls.go:11–35,139–150` | P2: hand each inline child's returned ID and type to operation construction in written slot order; remove the backward span search and `nestedCallArgument` resolution there. Give `checkReturnValue` the terminal site's retained result after plan discharge; do not re-enter `selectedCallResult` to plan again. | Check source containment and exact child links independently. Keep return compatibility and mismatch diagnostics. |
| `call_site_selectors.go:248–321`, `program_build.go:188–198` | P2: the ordered reporting pass consumes the earlier decision rather than calling `FindCallCandidatesWithResolution` again. Use its selection for effects and forward analysis. | Existing queues, including rejected calls without rows, and other consumers of `selected`. |
| `checked_body.go:341–383,485–554`, `call_resolution.go:55–81` | P2: integer admission and operation publication consume the same plan. Split validation of arbitrary public inputs from internal planning with trusted evidence. | Public `ResolveCallPlan` still checks visibility and matches caller-supplied inputs. Source verifier may independently recompute and reject. |

Do not merge P1 as a permanent second authority. A P1 test-only comparison may retain the old path as an oracle; P2 must show the removed production calls in the diff. If the pilot leaves two versions of the language rules, revert it.

## 4. Worked examples and expected rows

The following are **design predictions**, not dumps. `C` denotes an occurrence, `D` a lexical definition, `P` a parameter, `O` an operation. Numbers restart per example. Named reads preserve the immediate definition; inline results identify the producing call. All unspecified outcomes below are ready with no diagnostics.

### A. A typed result outlives executable eligibility

```tuppence
first[t] = fn(a: t, b: t) t { a }
use = fn(x: Int) Int { x }
run = fn(x: Int) Int {
    a = first(x, 7)
    b = a
    use(b)
}
```

| Step | Inputs in written order → formal | Answer | Binding / schedule |
| --- | --- | --- | --- |
| C1 `first` | P1 `x:Int` → 0 exact; untyped `7` → 1 literal via Int I64 constructor | `first`, `t=Int`, result `Int`, pure | D1 `a` names C1. The binder came from `x`, not `7`. |
| D2 `b` | read D1 | `Int`, same value | Immediate alias D2 → D1; no invocation. |
| C2 `use` | read D2 → 0 exact, no `FromCall` | `use`, result `Int`, pure | Terminal type matches `run`. |

Both calls are stored. C1 has a bound `Int` and provisional `Deferred=true` discharged by its literal plan. No runnable schedule is permitted: `run.StraightLine` is absent, not an unsupported marker. The integer executor at `checked_body.go:367–374` distinguishes a fixed Int formal from a binder instantiated as Int. The first operation is ineligible before any attempted operation, so publication skips the body (`:549–551`). Do not broaden it. Replacing the body by `use(first(x, 7))` changes the C2 input to an inline `FromCall=C1`, not the selected result. Replacing `use`'s parameter with an unrelated I64 wrapper without a cast fails at C2, not C1.

### B. Reuse and order are separate promises

```tuppence
trace = fx(x: Int) Int { debug(x)
    x }
choose = fn(a: Int, b: Int) Int { a }
run = fx() Int {
    a = trace(7)
    b = a
    choose(a,b)
}
```

| Occurrence or definition | Source → formal | Result / proposed existing operation |
| --- | --- | --- |
| C1 | `7` → 0, literal Int | O1 `trace`, effectful, `Int`; D1 `a` |
| D2 | D1 | O2 alias `b`, use definition 1; no runtime call |
| C2 | D1 → 0; D2 → 1 | O3 `choose`, pure, `Int`, uses definitions 1 and 2, body result 3. Both SSA operands refer to O1's result. |

With `choose(trace(7),trace(7))`: O1 and O2 are distinct effectful invocations, O3 reads each inline result once. With a pure identity instead of `trace`, check unoptimized SSA producer IDs, not stdout.

With `choose(b: trace(2), a: trace(1))`:

| Completion | Operation | Written inputs | Formal vector at execution |
| --- | --- | --- | --- |
| C1 | O1 `trace`, effectful Int | `2` → 0 | `[2]` |
| C2 | O2 `trace`, effectful Int | `1` → 0 | `[1]` |
| C3 | O3 `choose`, pure Int | `FromCall=C1` → 1, `FromCall=C2` → 0 | `[O2, O1]` |

Print the returned value from `main`: expect `2`, `1`, `1` on separate lines. Changing `run` to `fn` yields one `BODY_EFFECT` at each trace, in that order, not at `choose`. Both operands remain typed; no runnable body.

### C. Rejection is not contagious across siblings

```tuppence
Word = type(internal.I64)
Other = type(internal.I64)
first[t] = fn(a: t, b: t) t { a }
take = fn(x: Word) Word { x }
run = fn(x: Word, y: Other) Word {
    a = first(x,y)
    b = a
    take(b)
    take(y)
}
```

| Step | Input / result | Primary | Executable output |
| --- | --- | --- | --- |
| C1 | P1 → 0, P2 → 1; conflicting `t`, rejected | `BODY_CALL_UNRESOLVED` on `first(x,y)` | none |
| D1, D2 | `a` unavailable because C1; `b` reads `a` | none | none |
| C2 | `take(b)` blocked by C1, no selected function | none | none |
| C3 | P2 → 0 incompatible with `Word`, rejected independently | `BODY_CALL_UNRESOLVED` on `take(y)` | none |

Replace C1 with `first(a: x,a: x)`: it has an ordering slot and primary even though it has no valid call row. Do not diagnose `take(b)` or lose C3. Add a valid prefix to confirm that no executable prefix escapes. A valid snapshot can contain these diagnostics.

### D. A template is not a producer

Use `pick[t] = fn(a: t, b: t) t { a }`, `x: Octet` (U8), `y: Wide` (I64) and no competing conversions. Each line below is a separate observation unless grouped.

| Site | Substitution and plan | Result |
| --- | --- | --- |
| `pick(b: 255, a: x)` | source 0 → formal 1 via Octet U8; source 1 → formal 0 exact. Establish `t` from `x` before checking `255`. | `Octet`, pure, as for `pick(x,255)`. |
| `n = 256`, `m = n`, then `pick(y,m)`, `pick(x,m)`, `pick(y,m)` | D1 template, D2 alias; three uses of D2. Wide constructor, rejected Octet, same Wide constructor. | `Wide`, `BODY_CALL_UNRESOLVED` at middle site, `Wide`; no executable body. |
| `id[Octet](1)` with `id[t] = fn(x: t) t { x }` | Selector establishes `t`, then U8 construction; same cold and after any unrelated use. | `Octet`, pure. |
| `id(1)` with no other evidence | Unbound slot, pending; no concrete constructor plan. | No inferred `t` from a surrounding `take` or declared return. See below. |

### E. Exact failure and publication controls

Predictions checked with a scratch-only `buildSelectiveFunctions` probe of the baseline. Use one copy of `first`, `take`, `use`, `id` and `pick` from A, C and D, with a minimal provider (`Int`, `Word`, `Other`, `Wide` each distinct I64 wrappers; `Octet` U8) and `pick` declared `fx` for the sequence of statements. Use this minimal inventory, not an assumption about embedded core eligibility, for participation gates. Each row replaces `run`; counts refer only to its stored source calls. “Absent” means `StraightLine == nil`, not an executable prefix or an unsupported marker.

| Body | Stored calls and selections | Ordered report / publication |
| --- | --- | --- |
| C with duplicate `a:` labels | Only `take(y)` stored, no winner. Neither malformed C1 nor blocked C2 has a row. | `BODY_CALL_UNRESOLVED` at `first`, then the same code at `take(y)`; absent. |
| `run = fn() Word { id(1) }` | Only `id`, selected with `[0]`, `Deferred=true`, no result or plan. | No diagnostic; absent. |
| `run = fn() Word { take(id(1)) }` | Same `id` row. No stored outer call. | Exactly `PARSED_CALL_ARGS_UNSUPPORTED` at `take`; absent. Pending is not an already diagnosed dependency. |
| D's three calls in `run = fx(x: Octet,y: Wide) Wide` | All three stored. First and last select `pick` with `[Wide]`, `Deferred=true`, completed plan. Middle has no winner or plan. | Exactly `BODY_CALL_UNRESOLVED` at `pick(x,m)`; absent. |
| `run = fn(x: Word) Word { take(9223372036854775808) }` | One stored `take`, no winner or plan. | No diagnostic under current all-literal policy. Unsupported marker at that call with `UnsupportedCall` equal to its ID, zero operations, no result slot. |

Carry a separate **diagnosed dependency** flag: only a primary error or a dependency on one suppresses cascading failures. A silent rejection supplies no value or execution permission but does not poison downstream reporting. A pending operand may trigger the existing unsupported-argument diagnostic, never a guessed overload mismatch. These observations preserve current behavior, not a proposal for permanent language policy.

## 5. Acceptance and cost envelope

**P1 before implementation:** put the expected rows above into focused assertions, including owner and exact spans. Demonstrate the existing duplicated decisions with test-only counters before replacing them. The behavioral controls may already pass: the red test must identify redundant production work or missing root identity, not require a known-good compiler to miscompile. Compare baseline and candidate reports at identical paths. Check direct and indexed queries as independent oracles, not as inputs to the pilot.

**P2 adoption gate:** each certified ready occurrence has exactly one committed selection and one completed plan, no consumer-side ranking or generic rematch. A rejected or blocked site has no winning plan. Count actual entries to `matchGenericCallArguments`, `callLiteralProbe`, candidate lookup and `planArguments` by site and phase, including unsuccessful probes. Separate reporting, verifier replay and public queries. Require fewer total production generic matches in A than baseline, not relabeling as preparation. Require a nonzero certified count for each intended positive and negative case; a bypassed test proves nothing. Reverse the stored call table without changing the schedule. Swap equal-type sibling uses, then corrupt a plan and operation together; require rejection by the appropriate snapshot or source verifier and no emitted functions. Confirm `main`, open `any`, a same-name shadow, competing float overloads, union returns and guarded bodies remain outside the pilot with unchanged ordered reports and selections. Compare cold and warmed states. Run the named baseline controls in the assessment, focused SSA/native tests and one primary `make test-final` on the final reviewed implementation.

**Measured baseline, not a forecast.** Fresh archive, Go 1.24.7 linux/amd64. From `tup/`:

```sh
go test -vet=off ./compiler -run '^$' -bench '^BenchmarkCheckedBodyScale$/^core=(true|false)$/^(2|32)$/^Check$' -benchtime=5x -count=5 -benchmem -cpu=1
```

| Core / bindings | Median bytes/op | Median allocations/op |
| --- | ---: | ---: |
| off / 2 | 241396 | 3123 |
| off / 32 | 2740907 | 42744 |
| on / 2 | 33676894 | 232783 |
| on / 32 | 36632105 | 278391 |

Proposed limit: neither median exceeds 105% of its paired clean baseline on the same toolchain and host. These existing `main` benchmarks are **outside** the pilot; they constrain collateral cost, not benefit. Before P1 edits add a matching test-only helper-body benchmark using repeated B-shaped bindings with a scalar terminal result, at 2 and 32 groups, same command settings. Measure the unchanged compiler first, verify participation separately, and apply the same 105% limit to bytes and allocations for both sizes. No new full-table scan per site, retained decision cache, or duplicated plan vectors. Allocation traffic is not peak memory. A budget miss requires reassessment, not an automatic waiver.

**Baseline measurement gap:** `make test-call-work` exited 2. `tools/test-call-work.sh` passed (60 extra uses, 720 constructor lookups, 360 visibility checks), as did `tools/lookup-work.py`. `tools/check-work.py` failed `TestProductionCheckWork/growth` and `/distinct` with `BODY_UNUSED_BINDING` for `v0` before completing those measurements. Do not attribute that failure to the proposed design, disable the diagnostic, or report a green gate. Restore a valid comparable fixture in a separately reviewed test-only prerequisite before relying on this gate for adoption. Keep the existing bounds and compare growing unrelated inventory. No fixture changes in P0.

**Other baseline observations.** Built the existing driver from the pinned archive. With `main` printing `run(4)` in A, `-t` passed and native build rejected the helper with `CGEN_UNSUPPORTED`. In B, printing `run()` produced `7, 7` for the alias and `2, 1, 1` for reversed labels, one number per line, exit zero. In C, `-t` reported only the two expected `BODY_CALL_UNRESOLVED` errors. These are observations of the current compiler, not proof of the proposed handoff.

## 6. Decision requested

Accept or narrow the envelope, decide whether the temporary handoff is preferable to a persistent analyzed-call record, and agree the cost and failure gates. **Stop here for user review.** P1 is not authorized by this document. P2 must remove redundant decisions, not merely add another representation. No control-flow migration, new backend support or general inference follows automatically.
