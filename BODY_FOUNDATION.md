# Straight-line function bodies — project plan and punch list

**Handoff to the compiler agent.** Replace whole-body pattern recognition with one checked, ordered account of straight-line operations. Prove it through the existing integer-output backend. Return control for further C work after the handback gate. This is a plan, not a claim that the work has shipped.

## Start here

- Baseline: `feature/c-backend-main` at `7f69f15` plus this documentation. Fetch and inspect both branch tips, `git worktree list` and local changes before editing. The separate main checkout has active array work. At audit time `origin/main` (`bc07d8a`) lacked the local-integer work and had independent changes to `tup/ir/parsed_call_sites.go`. Use a checkout containing the backend baseline; coordinate integration and preserve both sets of tests. Do not overwrite another agent's checkout or assume a merge is authorized.
- Read `SPECIFICATION.md` (blocks, scope, calls, literals), `tup.ebnf`, `IR_DESIGN.md`, `IR_OWNERSHIP.md`, and the relevant entries in `IR_PUNCHLIST.md` and `COMPILER_PUNCHLIST.md`. Distinguish language rules, implementation limits and open decisions.
- Work through the milestones below in small reviewed commits. Report category outcomes, not individual edits. Escalate a real semantic decision with one focused question and a recommendation. For a blocking dependency, identify the failing case, bounded repair and return test. Keep other discoveries on the backlog.

## Why this is needed

At `7f69f15`, `ir.LeadingIntegerLocals` accepts a prefix of distinct integer assignments followed only by calls. A later assignment invalidates the entire prefix. `collectBodyCalls` in `tup/ir/parsed_call_sites.go` and `compiler.LowerPrimaryMain` in `tup/compiler/primary_main.go` both reconstruct that shape. The latter matches syntax against a filtered call list. Call discovery alone does not prove that every statement was checked. The C emitter already consumes ordered steps; do not solve this by teaching it more syntax.

```tuppence
main = fx() _ {
    x = 42
    debug(x)
    y = -17
    debug(y)
    debug(x)
}
```

Reproduced: `-t` reports `PARSED_CALL_ARGS_UNSUPPORTED` on **all three** calls. Target: native stdout `42\n-17\n42\n`, exit zero. With both bindings first and uses `y, x, y`, the baseline already prints `-17\n42\n-17\n`. Keep that control. `-t` also accepts an unused first binding and a pure `fn` caller of `debug`; entry lowering rejects them later. These are separate checking gaps, not evidence of C emitter failures.

## Milestone 1 — characterize and select the representation

- [x] Add source-driven regressions before changing production code. Start with the interleaved failure and passing controls. Reuse `tup/compiler/testdata/prolog/`, `prolog_bodies_test.go`, `tup/main_test.go` and `tup/native_test.go`. Record the exact failing stage, not just a nonzero exit. Keep commits green by landing tests with their fixes.
- [x] Trace a statement and a final expression through `Graph.Check`, `collectBodyCalls`, `recordParsedCallSiteExpression`, resolution, `ResolveCallPlan`, entry lowering and `cgen.EmitPrimaryMain`. Inventory existing `BindingTable`, `ExpressionTable`, `CallTable`, `ScalarStatement`, array-local, guard and cleanup consumers. Identify who owns each fact and which consumers depend on traversal order. Do not build a second resolver or replace array planning.
- [x] Record the narrow representation decision in `IR_DESIGN.md`. Require one authoritative body per supported function, program-order operations, explicit terminal result, binding/use identities, owner/scope, source origins and resolved calls. Reuse existing IDs where their invariants fit. Distinguish unchecked, unsupported and successfully checked bodies; no incomplete body can be executable. Preserve partial semantic analysis of unrelated core functions.

**Evidence:** [Proposed contract and reproduction](IR_DESIGN.md#checked-straight-line-bodies-proposed-contract). `TestInterleavedIntegerLocals` now reaches resolved call plans. `LeadingIntegerLocals` remains in entry lowering only; the interleaved case is not executable yet.

**Exit:** the failure is reproducible, the data contract is documented, and each existing consumer has a migration or compatibility path.

## Milestone 2 — lower by operation, not by body shape

- [ ] Walk statements and the terminal expression in evaluation order. Maintain a per-function lexical environment. Keep declaration collection and permitted forward function references separate from local value visibility. Resolve each RHS against the appropriate environment before introducing its result. Preserve current shadowing and parameter behavior; never capture a hidden prolog name on an unsupported path.
- [ ] Support any number of distinct immutable signed integer literal bindings and direct calls in any valid interleaving. Track definition and use spans separately. Preserve exact literal facts and instantiate templates at use sites through ordinary resolution. Bindings do not imply runtime copies or C storage.
- [ ] Resolve each call once for the checked body, preserving argument evaluation order, selected declaration, adaptations, result and effect. Distinguish calls as statements from the result expression. Account for every supported source operation, including repeated identical effects. Reject unsupported executable forms at their source; do not silently omit calls or force all library bodies into this subset.
- [ ] Validate identity, ownership, scope, use targets, source correspondence and order at the correct snapshot boundaries. Extend deterministic dumps and fixtures for new persisted facts. Test broken links, missing/reordered operations, wrong owners and stale initializer facts. Preserve existing source/AST mismatch protections during migration.

**Exit:** inspect checked bodies for the matrix below, including a non-entry function. Appending a later valid statement cannot invalidate an earlier binding. No statement-count limit or assignments-first rule remains for supported operations.

## Milestone 3 — enforce effects and use before optimization

- [ ] In the supported straight-line subset make `-t` reject a pure `fn` calling an `fx` after callee selection. Test non-entry callers, overload selection and renamed wrappers, not only the `main` signature. Preserve the separate entry contract. Check that an effectful caller can use pure results and repeat effects.
- [ ] Diagnose unused pure computations and unused local assignments at their source before optimization. A returned result is used. Distinguish an effectful call statement from an unused binding of its result. Keep explicit discard, mutable versions and export policy outside this subset unless already specified and required. Avoid cascading unused diagnostics from invalid consumers.
- [ ] Preserve both use origins and expose sufficient identity for safe sharing of identical pure computations (same resolved operation, context and input values). Keep `fx` invocations distinct. Record the existing pure-call unification requirement and its test cases in `IR_PUNCHLIST.md`; do not mark optimization complete merely because two uses resolve to the same declaration. General common-subexpression optimization is not a prerequisite for handback.

**Exit:** negative programs fail at semantic checking, independent of entry lowering. Valid repeated effects remain ordered. Broader purity rules and optimizations remain explicitly tracked.

## Milestone 4 — switch the backend boundary and prove composition

- [ ] Make entry lowering consume the checked body, not infer execution by rescanning assignments and matching global calls by containment. Retain entry eligibility, source integrity, selected intrinsic owner, I64 range, status and flush checks. Remove superseded recognizers and duplicate scans after migrating callers. Keep AST and library spellings out of `tup/cgen`.
- [ ] Build the matrix below as table-driven source cases with independently specified expected results. Use curated `.tup` examples and targeted IR snapshots as anchors, not as the whole test suite. For each category mark the highest stage proven: parse, semantic check, checked body, emitted C, linked and executed. Test at least one deliberate mutation per critical invariant and confirm the relevant test fails for the intended reason.

| Category | Required variations | Evidence |
| --- | --- | --- |
| Binding and lookup | Zero, one, two, many; unused first/middle/last; duplicate, unknown, premature use; local vs outer name; same value in different definitions | Exact use-to-definition links or intended diagnostic and location; no fallback capture |
| Order and composition | Calls before, between and after bindings; literal and named operands mixed; reverse use order; repeated and nonadjacent uses; terminal call only; unsupported statement at each position | Ordered body and exact native stdout for supported forms; no partial program for failures |
| Integer templates | Zero, unary signs, leading zero decimal, supported bases, I64 min/max and just outside; direct vs bound | Same checked facts and output for equivalent forms; reject overflow without wrapping |
| Effects and use | `fn` vs `fx`, used vs discarded pure result, repeated `fx`, renamed provider and same-signature stub | Correct semantic errors, selected identity, exact effect count; injected output failure stops subsequent calls |
| Integrity and isolation | Changed initializer with same span, swapped use targets, duplicated/dropped steps, adjacent functions, unsupported nested or mutable form | Invalid checked data rejected; unrelated bodies and existing core/array cases unaffected |
| Driver | `-s`, `-t`, `-c`, default build, failed rebuild | Correct stop stage, no new partial output, prior executable preserved; run binaries separately |

Where a form is outside the supported category, test rejection at the promised boundary rather than inventing a language rule. Include a deterministic family of valid schedules, varying declaration positions, use order and repetitions while respecting dependencies. Compare to an explicit expected value trace independent of compiler traversal. Keep failing cases small and reproducible.

## Handback gate

- [ ] Run focused tests from `tup/`: `go test ./ir -run 'TestParsedOverload|TestParsedPlain|TestParsedCall' -count=1`, plus the new body tests and existing prolog, entry, native and array regressions. Run native tests with a real `cc`; a skip is not execution evidence.
- [ ] Run `go test ./... -count=1 && go vet ./...` separately in `tup/`, `lib/` and `tools/tupls/`. From the repository root run `make test-ir-goldens test-goldens test-error-goldens test`. Inspect intended golden changes; no blanket regeneration. Check formatting, staged whitespace and independent review on the exact tested tree.
- [ ] Recheck the integration base against concurrent array work. Report branch, reviewed tree and commit, fixture paths, exact native traces, negative diagnostics, remaining limits and any skipped gates. Verify remote SHA after authorized push. Update both punch lists with evidence, not just check marks.
- [ ] Hand back when the body is authoritative, the matrix passes, and the original interleaving example runs without shape-specific code. Stop there. No new C features, arithmetic, mutation, general control flow, extra literal categories, caching or optimizer project in this assignment.
