# Tuppence compiler: who owns a checked call?

> Historical assessment. The pilot roadmap below is superseded by [Representations and their lifetimes](REPRESENTATIONS.md). No implementation phase is active.

**Decision brief · proposal, not an implementation mandate** · Source baseline `929705dd7a37d1b3868b20c5eab280ac0b0493ed`. Line references below are to that revision. No language change is proposed.

**Recommendation:** keep the declaration and type system, the semantic/SSA split and the verified C boundary. Replace the way function bodies distribute semantic decisions. Start by making one ordinary invocation produce one authoritative analysis result. Prove that this removes a second decision point before funding a broader body rewrite.

The problem is not that the compiler has several representations. A literal, a checked use of that literal and an instruction that materializes it are different things. The problem is that a later stage can have to work out *again* which thing the source meant. The test for this proposal is how much reasoning we can **delete** while preserving behavior.

## 1. What is established, and what isn't

This is a source review of the path from a parsed module to executable SSA, concentrating on expression meaning, the area of repeated fixes. It is not a survey of every language feature or a claim that every past defect has one cause. The specification governs language behavior; design notes are proposals; tests demonstrate particular cases. Paths below are relative to `tup/` unless they name a project document.

| Boundary | Evidence at baseline | Disposition |
| --- | --- | --- |
| Source, modules and declarations | `compiler/check.go:13–35`, `ir/program_build.go:44–204` assemble module inputs, imports, declarations, signatures and selections before the main body walk. Some value and tuple lowering already precedes that walk. | Keep the parser and module graph. Preserve batch identities, forward references, visibility, source origins and declaration-site environments. Do not turn the module into a sequential script. |
| Types and lookup | `ir/value_identity.go`, `ir/union_members.go`, `ir/function_lookup.go`, `ir/generic_call_binding.go` and [semantic indexes](SEMANTIC_INDEXES.md) already separate several useful relations. | Keep nominal identity, structural comparison, directional coverage, candidate discovery and private indexes. No global interning project. A storage match is not a type match. |
| Body entry | `ir/parsed_call_sites.go:112–179` schedules relays, generic integer bodies, switches and loops before the ordinary walk; `ir/functions.go:125–162` exposes several body products. `ir/checked_region.go:9–26` already reuses operations inside control flow. | Keep control-specific rules and the scheduling dependencies. Replace competing ownership of ordinary expressions within those paths, not every specialized node. |
| Names and values | `ir/bindings.go:5–20` has a version model. `ir/parsed_call_sites.go:398–446` also coordinates local writes, templates, aliases, computed results and pending operations. `ir/checked_body.go:16–71` links uses by operation or parameter position. | A version model in the schema is not yet a single authoritative lexical environment for this walk. Preserve definition/use distinctions. Do not force a parameter or an untyped template to have a fabricated expression or type slot. |
| Checking and recovery | `ir/invalid_dependency.go:84–110`, `ir/call_site_selectors.go:248–321`, `ir/checked_body.go:485–531` handle immediate failure, ordered reporting, effects, returns and plan publication at different times. | Keep phases and diagnostic order. Replace rediscovery of the primary outcome and reliance on the last appended call as its identity. |
| Specialization and execution | `ir/checked_body.go:341–365`, `compiler/executable_calls.go:87–137` implement a narrower integer specialization and provider-specific lowering. `ir/ssa.go:150–195` has a restricted signature vocabulary; both `compiler/executable.go:68` and `cgen/ssa.go:12` invoke verification. | Keep the working SSA subset, verifier, emitter and native controls. General monomorphization, arbitrary aggregates, closure ABI, ownership and cleanup are not established by these examples. |
| Trust | `compiler/compile.go:24–48` owns a fresh graph; public `LowerExecutable` also checks a supplied graph. `compiler/executable_source.go:13–58` reparses and compares it with the supplied snapshot. | Preserve independent validation. Rechecking an untrusted artifact is not the duplicate decision we want to remove. Never replace the supplied artifact with the replay. |

[IR_DESIGN §3](IR_DESIGN.md#3-pipeline-and-stage-guarantees) already describes separate indexed, analyzed, checked, monomorphic and SSA guarantees. In practice `Graph.Check` returns an `IndexedProgram` and a report; `Compile` can stop after diagnostics and `Valid()`. Structural integrity, absence of reported errors, complete semantic coverage and executable support are four different claims. **Do not strengthen the meaning of `-t` by assertion.** Record coverage first. A new user-visible stop policy needs a separate decision.

### A concrete trace: where the meaning is reconstructed

Take `a = produce(7); b = a; choose(a, b)` (semicolons here separate statements). Compare `choose(produce(7), produce(7))`.

1. A written site acquires operands and an ID in `recordParsedCallSiteExpression`. Appending a call also invokes `installCallResult` (`ir/query_body.go:16–29`, `ir/applied_result.go:9–46`), which can select a generic call to install structured result types.
2. A nested use can ask `resolvedCallResult` for candidates again (`ir/array_nested_calls.go:74–125`). A consumed failure can trigger another query in `bodyReads.call`. The final pass collects selections by `ExprID`, then `publishCheckedBodies` can call `ResolveCallPlan`, which checks visibility and matches generic arguments again (`ir/call_resolution.go:46–81`). These are conditional paths, not a measured number of passes for this example.
3. `BodyOperation` already has uses, plan, result and effect. For supported bodies the SSA test `compiler/value_reuse_test.go:11–53` demonstrates the correct distinction: one producer with two reads versus two producers. Repeating analysis is **not** evidence of repeated execution.

The risks are testable: constructor availability can depend on an earlier use if probing and planning see different inventories; a diagnostic can be lost if a rejected site has no call row; a type can disappear if only the executable subset retains the plan. `ir/rest_calls.go:82–136` and `ir/parsed_call_sites.go:980–995` show why today's safeguards exist. These are reasons to simplify the handoff, not reports that the repaired cases still fail.

## 2. Alternatives and decision

| Option | What it buys | Why choose or reject it |
| --- | --- | --- |
| Keep every path and factor out more helpers | Small diffs; appropriate when one owner already exists. | Does not specify which phase may decide, retry or publish. A shared predicate alone cannot make two different input snapshots equal. |
| Record a final outcome in the existing semantic snapshot, then migrate consumers | Reuses existing queries, obligations, structured regions, checked operations and SSA. Can remove one production decision at a time. | **Recommended.** Costs memory and a readiness protocol. Reject it if the record becomes a second independent planner or requires an indefinite compatibility layer. |
| Replace body analysis wholesale with a new typed tree or lower directly to SSA | A new tree can make control and scope uniform. Direct SSA simplifies scheduling for already concrete scalar code. | A wholesale rewrite risks losing rejection, recovery and source checks simultaneously. Direct executable SSA is a poor home for open constraints, invalid programs or reusable templates. Reconsider a new body representation only if the bounded pilot cannot express its cases without parallel authorities. |

A smaller implementation is acceptable: if passing the existing selected result and plan through the walk suffices, do that. There is no requirement for a new package, graph database, universal expression class or public table.

## 3. Proposed contract

**Declaration environment → bound source occurrences → analyzed facts → checked regions → reachable concrete instances → verified SSA → C.** These are guarantees, not seven mandatory passes. The first change concerns only the middle handoff. Preserve [IR_OWNERSHIP §1](IR_OWNERSHIP.md#1-separate-values-storage-and-ownership): identities and reads imply neither allocation nor reference-count traffic.

| Fact | Only writer | Consumers and restrictions |
| --- | --- | --- |
| Written occurrence, source order, scope, origin, labels, explicit selector/curry boundary | Source/body collector | Assign a stable site key before validation. Reuse `ExprID` where valid; a rejected occurrence needs an ordering key, not an invalid `CallExpr`. Synthetic steps carry their cause. Neither call-table position nor identical spelling is identity. |
| Name at this use, definition version, write permission, capture | Lexical binder | Resolve the RHS in the preceding environment, install siblings together. A failed first definition masks outer names; a rejected reassignment leaves the previous version intact. Aliases retain their immediate link and original source. Do not look up the old name again at a later use. |
| Exact constant or fixed value | Expression checker | An eligible immutable literal or specified integer fold stays reusable. Instantiate at each use in its lexical scope. Construction, function results, runtime branches and mutable values are not templates. Names for existing values do not schedule their producers again. |
| Target, substitutions, requirements, slot map, adaptations, result and effect | One resolver transaction for the site and semantic environment | Consume by identity for nested arguments, aliases, effects, returns, diagnostics and scheduling. The signature after established substitution owns the result. A destination checks compatibility, never silently chooses a producer. |
| Normal value, early exit, branch facts, carried slots, ordered effects | Region checker | Reuse the expression decisions. A branch owns reachability and joins, not a fresh overload policy. Each reached test runs once. Loop preheader, test and step have distinct evaluation points. |
| Concrete instance and lowering support | Specializer, then backend admission | Key instances by declaration and canonical type arguments in the defining module. Discharge requirements there. Reject unsupported reachable lowering without changing the semantic answer. Emit no partial function or program. |

**Decision states.** Keep source validity separate from lowering. A ready call has a unique target, complete semantic adaptations and evidence, plus a value type or explicit no-result. A pending call names the missing fact (e.g. result declaration, generic requirement or literal target); retain a known signature result separately if available. A rejected site owns its primary reason; a blocked use links to that reason. An unmodeled form records incomplete coverage, not a success or invented type error. A checked call may still be unsupported by SSA. `any`, an open error set and a runtime error value are not failure sentinels.

**When is a decision final?** One authoritative outcome does not mean one speculative attempt. Use one frozen visible declaration set plus private candidate additions. Preserve lexical location groups, UFCS home lookup, selector filtering, written evaluation order and independent formal slot mapping. Bind established inputs before adapting literals. Probe all viable peers against equivalent availability; distinguish reusable constructor inventory from selecting a conversion. Publish needed shared identities deterministically, remap private IDs, and commit only the winning adaptations. No losing candidate may alter another candidate's meaning. Preserve ambiguity and specific failures. A deferred literal alone does not invent a type argument.

Within a builder, identify a site by owner and occurrence, plus instantiation when applicable. Retry only on changed dependencies, never because an unrelated call happened to run. Use provisional signatures for declared recursion; detect a stalled dependency group instead of retrying forever. Do not invent a rule for unresolved inferred recursion. Freeze final outcomes with the snapshot; never memoize winners in a borrowed index. Public hypothetical queries over modified input still compute from that input. A verifier may recompute and compare; it cannot repair.

**Diagnostics and rollback.** Visit independent operands even after one fails. Attach reasons to occurrences, emit once in the existing phase and collection order, and suppress only failures that require the missing fact. Keep valid analysis for unrelated sites. Complete the entire region or publish no executable prefix. An unsupported construct is not permission to switch to a less informed checker halfway through a body.

**Language constraints:** [SPECIFICATION.md](SPECIFICATION.md) lines 140–195, 500–557, 625–633, 681–735, 1157–1169, 1312–1316 and 1371–1392. Keep exact identity distinct from union coverage and from a visible cast. Preserve `?T` and `!T` as union sugar. Keep current policy where the design leaves solver boundaries and result-only overload choice open (`IR_DESIGN.md:726–734,1034–1036`). No general backward inference, new defaults or ABI decisions in this plan.

## 4. A finite migration, with a stop after the pilot

**None of these implementation steps is authorized by this assessment.** Dependencies are sequential. Only P0–P2 constitute the proposed pilot. P3–P4 are contingent, not an automatic continuation.

| Priority | Deliverable and deletion target | Exit / stop condition |
| --- | --- | --- |
| P0 · design only | For one straight-line function, draw the occurrence, operand, selection, diagnostic and operation rows for the examples below. Map fields to existing `CallExpr`, `CallCandidateResult`, `ResolvedCallPlan`, `BodyUse` and `BodyOperation` first. Identify what dies, what remains for replay, and which inputs can change. | Independent reviewer can predict every row, failure and schedule without reading checker code. Agree scope, cost budget and unresolved-case policy before editing Go. Stop on conflicting semantics. |
| P1 · one producer of decisions | Ordinary completed named calls in a straight-line body: fixed arity, declared scalar results, exact concrete inputs, direct integer templates, one explicitly or directly bound generic, local aliases. Include negative sites. Produce the outcome from existing lookup and mapping, not a second implementation. Replace the pilot's last-appended-call failure inference with the returned site outcome. | Compare the table below against the frozen baseline and independent expected facts. Shadow comparison is test-only. No extra production walk, no knowledge of backend eligibility in selection, and no changed diagnostics outside the slice. |
| P2 · remove duplicate decisions | Feed the same outcome to nested/alias reads, terminal returns, effects, reporting and checked operation publication. Remove the pilot's second production ranking and generic rematch; preserve public query and verifier paths. | Trace a closed site through construction: one final decision, no downstream selection or rebinding. Demonstrate deletion in the diff. Pass corruption, ordering, cost and native controls below. **Stop and decide whether to adopt, revise or abandon.** |
| P3 · only after adoption | Extend the same operand/definition interface to a guard and initialized loop, retaining their distinct transfer rules. Replace the migrated region's duplicate read/return logic. | One preheader evaluation, one per reached step, old state visible to all step inputs, no leaked names, wrong shapes rejected. Stop before unrelated control forms. |
| P4 · only after P3 | Move admission for the existing integer specialization to an explicit concrete instance consumed by SSA. Remove semantic target reconstruction in that lowering path, not independent source checks. | Two uses share an instance, two written invocations remain distinct; incompatible evidence rejected. No new C representations. End this roadmap. |

**Migration safety.** Classify an entire pilot body before committing work. If outside the envelope, use the existing path from the start; never fall back after a rejection. A mismatch is a failed comparison, not permission to select whichever answer passes. Revert the isolated pilot change if it cannot remove its predecessor. Record new unrelated findings in the backlog; reopen design only for a violated invariant. Do not add a permanent feature flag or duplicate resolver.

**P0 must show how routing works without a second checker.** Start with the shapes and declaration metadata available during existing collection. Use a conservative rule: if a visible candidate or operand could require an unsupported feature, leave the whole body on the existing path. Do not rank candidates, infer types or test for success to choose a path. If the rule cannot be stated without repeating resolution, narrow the pilot or instead pass existing selections directly between consumers. Try that simpler handoff before adding persistent records.

### What the pilot must make simpler

```tuppence
first[t] = fn(a: t, b: t) t { a }
use = fn(x: Int) Int { x }
run = fn(x: Int) Int {
    a = first(x, 7)
    b = a
    use(b)
}
```

The proposed explanation of `use(b)` is a short chain. The binder resolves `b` to the alias of `a`. The definition of `a` points to the occurrence of `first`, whose first operand established `t = Int`. The second operand has a construction for that slot; the literal itself remains untyped. The result is `Int` by substitution. `use` receives a read of that result, not a fresh call or an instruction to check `first` again. The semantic explanation still holds if this particular generic body cannot be emitted. Conversely, a known result type does not excuse a failed argument or missing requirement.

An implementation that adds a table but still asks the nested-argument checker, local environment and final reporting pass to reconstruct this answer has failed the pilot.

### Acceptance matrix to agree before coding

| Case | Required observation |
| --- | --- |
| `a = produce(7)`; `b = a`; `choose(a,b)` vs two written producers, both `fn` and `fx` | Same declared argument types; one versus two producer operations and unoptimized SSA calls. Both alias reads identify the first definition. Native trace for effects, not stdout as proof of pure-call count. |
| `choose(b: trace(2), a: trace(1))` where `trace` prints and returns its input and `choose` returns its first formal `a` | Within an effectful caller, observe `2` then `1`, once each, and a result of `1`. Check the operation order separately from the formal slot mapping. |
| `pick[t] = fn(a: t, b: t) t { a }`; `x` is an unsigned byte wrapper | `pick(x,255)` and `pick(b: 255, a: x)` agree. `256` fails only there; an independent wider use succeeds. Explicit selector establishes a target. No selector and only literals do not create a binding by guesswork. |
| `Word` and `Other` both wrap I64; `a = first(x,y)` with repeated binder; `b = a`; `take(b)`; `take(y)` | Two ordered primaries at `first` and independent `take(y)`. No invented error on `b`. Duplicate labels yield a primary even without a stored call. No partial executable body. |
| Same-type sibling definition substituted into a use; operation and plan altered together | Independent evidence rejects the inconsistent snapshot or source pair at its declared trust boundary. No SSA functions emitted. Reordering storage alone must not change execution. |
| Unsupported control body, open input, competing float constructors, lexical shadow, union return | Outside-pilot controls: no takeover; preserve cold/warm ambiguity, provider, deferred state, directional compatibility and ordered diagnostics. Check both raw and indexed queries. |

For P1–P2, compare canonical targets and argument slots, source spans, substitutions, effects, adaptations and complete error sequences, not just process status. Count final decisions separately from private probes and verifier replay. Use `make test-call-work` and fixed-size before/after allocation measurements with growing unrelated inventory; require existing work bounds and no new per-site full-table scan. Agree a numeric memory budget at P0 rather than inventing one without a baseline. Run focused checks per change and one primary `make test-final` at the reviewed implementation gate.

## 5. Reconciliation and evidence

- [BODY_FOUNDATION](BODY_FOUNDATION.md) and [EXECUTABLE_VALUES](EXECUTABLE_VALUES.md) are bounded handbacks. [CALL_VALUES](CALL_VALUES.md#migration-order-and-exit-tests) lines 157–186 describe the migration plan; its follow-up sections at lines 71–140 document completion. Neither is a standing authorization for more audits.
- [IR_PUNCHLIST](IR_PUNCHLIST.md) lines 3–31 and 205–206 document both actual progress and a broader locals task. Replace “audit remaining source paths” (58) as a work instruction with the pilot's explicit exit. Lines 809–822 describe a fuller SSA than the implemented subset; do not mark them wholesale complete. [COMPILER_PUNCHLIST](COMPILER_PUNCHLIST.md) is driver history, not a second semantic schedule.
- Deferred, not next: widening fixed-value support, full defaulting, partial calls, closure lifetime, general array ABI, heap/ARC, optimization, general union dispatch and new backend features. Track language decisions separately from missing implementation. Do not start a new audit when this document is accepted.

**Baseline verification:** in a fresh archive, `go test -vet=off ./ir ./compiler -run '^Test(BoundCallReuse|LoopAliasSSA|CheckedBodyPublication|ControlAliasRecovery|TypedCallDiagnosticDependencies|MixedCallFloatAmbiguity|LiteralReuse|GenericCallRejectsConflictingConcreteTypes|BoundLiteralSelectorForwarding|UnionCoverage|ShortCircuitRollbackRange)$' -count=1 -json` from `tup/` passed all eleven named tests. This is a characterization sample, not a test of the proposed design, a fresh native run or a whole-compiler quality measure.

**Decision requested:** is an ordinary invocation the right first boundary to prove, with removal of redundant decisions as the criterion for success? If yes, the next deliverable is the P0 worked design, not a compiler patch.
