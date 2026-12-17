# Straight-line function bodies — evidence and handback

**Handback:** `feature/body-foundation`, implementation through `923c72f` (reviewed tree `2a6aac614f54cec01bd11e974a43af220efae508`). The original program builds and runs through the existing integer-output backend. To compare the original acceptance checklist, run `git show d5285ff:BODY_FOUNDATION.md`.

```tuppence
main = fx() _ {
    x = 42
    debug(x)
    y = -17
    debug(y)
    debug(x)
}
```

## Milestone 1 — characterize and select the representation

- [x] Reproduce the assignments-first failure. At the `7f69f15` baseline, `-t` reported `PARSED_CALL_ARGS_UNSUPPORTED` on all three calls. The bindings-first control using `y, x, y` already printed `-17\n42\n-17\n`. The baseline also let unused bindings and pure callers of `debug` reach entry lowering.
- [x] Trace discovery, selection, checking and entry lowering. The [checked-body contract](IR_DESIGN.md#checked-straight-line-bodies) separates function order from call-table storage, module bindings and array/guard/cleanup planning. Call discovery alone does not establish coverage.

## Milestone 2 — lower by operation, not by body shape

- [x] Visit each initializer before exposing its binding. Preserve separate definition and use origins and exact signed integer templates. `TestCheckedBodyPublication` checks five operations, terminal position 5, definition links 1, 3, 1 and I64 plans for [the original source](tup/compiler/testdata/prolog/local_interleaved.tup).
- [x] Attach selected call plans, source-order operands, result types and effects. Compare non-entry `run` in [checked_body.tup](tup/ir/testdata/input/success/checked_body.tup) with [its dump](tup/ir/testdata/snapshot/success/checked_body.txt): two equal initializers are distinct definitions; arguments also include a parameter and an inline integer.
- [x] Validate ownership, order, use links and plans (`TestCheckedBodyCorruption`, `TestCheckedBodyIsolation`). `TestCheckedBodyAttemptStatus` distinguishes adjacent complete, unsupported and unattempted bodies. An unsupported attempt retains a rejection span, possibly a diagnostic call ID, no operations and no result. Unattempted bodies have no `Function.StraightLine`. Neither state is executable.

## Milestone 3 — enforce effects and use before optimization

- [x] Check selected effects in complete bodies, including non-entry overloads and a renamed provider. Diagnose discarded pure call statements, not terminal results. An assigned effect result can still be unused. See [body_effects.tup](tup/ir/testdata/input/error/body_effects.tup) and `TestBodyEffectsAndUse`.
- [x] Keep repeated effect sites separate (`TestCheckedBodyRepeatedEffects`). Track pure-call sharing and availability tests in [IR_PUNCHLIST.md](IR_PUNCHLIST.md); no optimizer is claimed. A clean `-t` for a nested argument does not prove a complete checked body. General computed-result consumers, mutable versions, branches and discard policy are outside this proof.

## Milestone 4 — switch the backend boundary and prove composition

- [x] Schedule from the checked body. `TestBodyEntryInterleaved` reverses the global call table and still obtains `PrintI64Line` steps for 42, -17, 42. Source and AST checks protect correspondence; they do not decide order. C receives steps, not AST nodes or library names.
- [x] Build the original fixture with host `cc` and run the binary separately. From `tup/`: `go run . -o ./interleaved compiler/testdata/prolog/local_interleaved`, then `./interleaved`. Exact stdout `42\n-17\n42\n`, exit 0.
- [x] Independent M4 review verified grouped callees and rejection of erased argument labels, forged name tokens and stale generic binders. The matrix below covers the tested boundaries, not every possible AST mutation.

Stages describe the specific cases tested. **Executed** includes C emission and native linking. A rejection is evidence only at the named boundary.

| Category | Stage and evidence | Observed boundary |
| --- | --- | --- |
| Binding and lookup | Checked IR: `TestCheckedBodyOperations`, `TestCheckedBodyHeadVisibility`, `TestCheckedBodyShadowedHead`. Semantic: `TestBodyEffectsAndUse`, `TestCheckedBodyDuplicateArguments`. | Earlier definitions and parameters have distinct links; shadowed heads cannot justify a checked call. Unused first/middle/last: `BODY_UNUSED_BINDING`; isolated duplicate: `BODY_DUPLICATE_BINDING` at the second definition. Unknown or premature operands: `PARSED_CALL_ARGS_UNSUPPORTED`. Preserve independent bad-argument diagnostics. |
| Order and composition | Executed: `TestBodyDriverSchedules` uses fixed expected traces, not compiler traversal. `TestCodeGenerationOnlyRunsPrimaryMainAndPrintsInteger` covers direct output. | Bindings first: `-17\n42\n-17\n`; interleaved: `42\n-17\n42\n`; call first: `9\n12\n12\n`; four bindings with delayed, reverse and repeated uses: `7\n3\n2\n1\n4\n0\n3\n`. |
| Integer templates | Executed: `TestBodyNativeIntegerPairs` compares direct and bound values with decimal expectations. Entry rejection: `TestCodeGenerationRejectsIntegerOutsideI64`, `TestBodyDriverUnsupported`. | Zero, negative zero, unary plus, `08`, hex, octal, binary and both I64 endpoints. Just outside either end: `CGEN_UNSUPPORTED`, not wrapping or a general semantic range rule. |
| Effects and use | Semantic: `TestBodyEffectsAndUse` checks `BODY_EFFECT` and `BODY_UNUSED_PURE_CALL`. C emission: `TestEntryUsesIntrinsicOwner`. Executed: `TestBodyNativePrintFailure`. | A renamed intrinsic wrapper emits C; a same-signature stub does not. Injected failure at print 1, 2 or 3 exits 1 with only the successful prefix of `41\n7\n41\n`; no failure exits 0. This probe modifies generated C, not Tuppence source. |
| Integrity and isolation | Snapshot and entry rejection: `TestCheckedBodyCorruption`, `TestBodyEntrySourceFingerprint`, `TestBodyEntryIntegrity`. Driver: `TestBodyDriverUnsupported`, `TestBodyEntryMutable`. | Changed source, stale AST, swapped uses, reordered, dropped or duplicated operations fail. String first/last and nested middle examples pass `-t` but fail `-c` with `CGEN_UNSUPPORTED` and no staged C or executable. Mutable entry form rejected at `-c`. |
| Driver | Syntax, semantics, emitted C and execution: `TestBodyDriverSchedules`. Failed default rebuild: `TestBodyDriverRejectedRebuild`. | `-s` and `-t` leave no C or executable; `-c` stops after staging C. After an out-of-range rebuild the old binary is byte-identical and still prints `11\n13\n`. |

## Handback gate

- [x] From `tup/`, `go test ./ir -run 'TestParsedOverload|TestParsedPlain|TestParsedCall' -count=1` and focused body, prolog, entry, native and array regressions passed. Native tests ran with `cc`; the original binary was also run separately.
- [x] `go test ./... -count=1` and `go vet ./...` passed separately in `tup/`, `lib/` and `tools/tupls/`. Root `make test-ir-goldens test-goldens test-error-goldens test`, formatting and `git diff --cached --check` passed. Review covered the exact staged implementation trees and targeted golden changes.
- [x] Merge `c5f06fb` includes local `main` at `b43fcb2` (including the array work beyond `origin/main` at `bc07d8a`) and `feature/c-backend-main` at `d5285ff`. The two source checkouts were left in place.
- [x] Stop at integer output. No change to `tup/cgen` relative to the backend tip. Arithmetic, mutation, general control flow, other literal categories, caching and optimization are not part of this handback.
