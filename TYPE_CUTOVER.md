# M2b — sharing applied types without sharing callers

Design only · baseline `dee75664e325c47f2e495473cdb06af3c61497f0` · [type inventory](TYPE_INVENTORY.md) · [migration gates](IR_MIGRATION.md)

**First change: make a rejected construction leave nothing behind.** Do that with the existing representation, before introducing shared definitions. Otherwise an invalid call can become the first owner of information used by valid calls. The second change replaces the representation and its readers together. No new syntax, inference, callable equality, overload ranking, layout or execution support.

## Two baseline observations

Private parser-to-snapshot probes ran alongside 18 existing focused tests on the baseline (21 top-level passes including three observational probes). These are semantic results, not execution tests or assertions that the baseline is correct.

```tuppence
Octet = type(internal.U8)
Box[a] = type(value: a)
Outer[a] = type(inner: Box[a])
run = fx(x: Octet) _ {
    Box[Octet](256)
}
```

Replace the body with each row. Counts are **applications / generated field constructors / storage constructors / recorded calls**. No signature already requests either application.

| Body | Baseline | Required after isolation |
|---|---|---|
| `x` | 0 / 0 / 0 / 0 | same |
| `Box[Octet](255)` | 1 / 1 / 1 / 1 | same |
| `Box[Octet](256)` | 1 / 1 / 1 / 0 | 0 / 0 / 0 / 0 |
| `Outer[Octet](x)` or `Outer[Octet](256)` | 2 / 2 / 0 / 0 | 0 / 0 / 0 / 0 |
| Bad `Box` then good `Box`, or reversed | 1 / 1 / 1 / 1 | same counts; only the good site can supply `FirstUse` |

Each bad site reports `TUPLE_CONSTRUCTOR_ARGUMENTS` at the type head. Counts alone miss stale provenance. Compare with a clean control at the same offsets, including constructor selectors and the next allocated IDs. A valid sibling may publish its own semantic result, never an executable prefix of a rejected body.

```tuppence
Word = type(internal.I64)
Box[a] = type(value: a)
makebox[t] = fn(x: t) Box[t] { (value: x) }
run = fx(x: []Word, y: []Word, z: Box[[]Word]) _ {
    Box(x)
    makebox(y)
}
```

Both body orders produced three distinct closed application rows and three generated constructors: one each for the signature, inferred construction and substituted result. `Box[t]` remained symbolic without a constructor. Separately, `Box(x)` and `Box(y)` selected different generated functions in either order. These are not three different element types. M2a already compares the independently formed arrays as equal.

**Required trace:** three local references, one definition and one generated field constructor. The view for `z` still exposes its own array ID. The formal for `Box(x)` and its projected `value` use `x`'s array ID. `makebox(y)` selects `makebox`, not `new`; its substituted result projects `y`'s array ID. Replacing the second call with `Box(y)` must select the same generated function as `Box(x)` but preserve separate operands, spans and local results. A declaration in a different module with the same spelling is a different template.

## Cut B1: one commit point, no new type representation

`recordTupleConstructor` in `tup/ir/tuple_application_calls.go` presently calls `publishBodyTuples` and `ensureStorageConstructor` before `tupleArgumentsMatch`, then ignores the Boolean return from `recordCallExpr`. Move the whole **outer constructor's** fallible work behind one transaction. Do not move the publication call down a few lines: matching needs to see the provisional rows.

1. Keep the normal traversal of written children. Already recorded independent children, errors and earlier declarations are part of the starting snapshot. Capture the boundary before any parent-specific mutation, including preparation during argument decoding if it can write. Check lexical visibility, slots, explicit arguments, result context and defaults in their existing priority. Do not replay a producer or repeat overload selection to reconstruct this boundary.
2. Use the existing constructor trial to stage applications and generated declarations. Resolve and check arguments, including literal storage overloads, **in that view**. Ensure selector assignment and owner lookups see pending rows in raw and indexed mode. The same validation used to record a call must succeed before acceptance. Preserve the distinction between “recognized syntax” and “recorded a valid call.”
3. On rejection return the existing primary diagnostic with its original span and phase, once. Discard all parent additions. Preserve the ordering of independent errors and earlier successful requests, including an already materialized application hit. No parent call, dangling producer edge, warmed literal constructor, changed first use, or consumed ID. Do not delete an existing definition on rollback.
4. On success publish the trial and the validated call together. Either prepare the call privately or split a pure preflight from an infallible append; never append to shared call storage before a fallible step. `appendCall` invokes `installCallResult`, which already skips `Constructed` calls. A nested commit merges only into its parent trial. Only the outer accepted transaction can expose the result.

**Isolation obligations.** `constructorProbe` clips type storage and uses a constructor delta for indexed trials; that is not a general snapshot clone. Check every write to pre-existing rows, scope-entry backing arrays, selectors, diagnostics, call slices, counters and index maps. Keep suffixes private and replace touched rows rather than writing through a copied slice header. `publishProbe` assigns the trial and updates indexes; do not mutate an earlier frozen query through a shared index. Distinguish a uniquely owned builder from a retained snapshot. At a freeze boundary detach writable index state or start a new builder overlay. Never rebuild the entire index per call. Disallow publication on a different base revision. In single-threaded code enforce this by lexical ownership of the trial, not a new global version counter.

**B1 exit:** turn the first table into permanent RED→GREEN tests. Include failure after storage preparation on a pre-existing signature hit, nested miss, repeated good use, sibling trials with spare capacity, outer abandonment after inner success, a failing call-record preflight and an unrelated error. Check tables, next IDs, exact diagnostic locations, raw/indexed replay, the frozen predecessor and retained operand slices. Inspect any affected goldens: only removed speculative rows and consequent ID/provenance changes are legitimate. No changes to candidate ranking or type equivalence. Stop here for review.

Include a preflight failure with no diagnostic: `recordCallExprWithIndexPayload` can return false for an invalid call with nil AST inputs. Check rollback from the return value, not from a change in diagnostic count. Do not invent a second diagnostic to signal failure.

## Cut B2: representation and consumers move together

Two constraints on generated signatures:

- Identical field parameter lists do not imply duplicate constructors. Distinct phantom arguments give distinct result products; reject duplicate generated associations for the same product without merging different products.
- Preserve defaults only where supported. `generic_tuple.go` currently rejects generic tuple field defaults with `TUPLE_FIELD_TYPE`; B2 does not change that rule.

### Addressing and ownership

Use one ordered compilation arena with module ownership, not a global process cache or a mutable table reachable from a previously published module. The following are logical variants, not extra nullable fields on `Type`:

```text
ApplicationRef = Symbolic(base, sourceArgs, sourceFields, firstUse)
               | Applied(base, sourceArgs, sourceFields, firstUse, product)
ConcreteRef    = Declared(decl) | Structural(shape) | Specialized(product)
Product        = (templateDecl, concreteArgs, fieldTypes, generatedNew)
```

- `TypeID` still addresses a source-side semantic row, not an occurrence count. Keep its ordered argument and field **edges**, not another independently expanded concrete definition. `sourceFields` denotes the existing local member references needed for projections; reuse existing element storage, not a parallel field list. Template labels, defaults, truth and definition origin come from the definition. Occurrences retain their own origins. Symbolic terms never point at a product. Malformed or unknown is not a symbolic success.
- `ProductID` addresses one sealed product; its module follows the template declaration. A module inventory can be an ordered list of handles. `ShapeID` identifies an anonymous descriptor of concrete children. Reuse existing declarations for ordinary named types. No extra lexical declarations, imports, public module fields, runtime indices or ownership transfer of an importer's private type. Do not use storage kinds, printed names or the first caller's local ID as keys.
- Use separate exact source lookup `(base, ordered source IDs)` and concrete lookup `(resolved template declaration, enclosing substitutions outermost first, ordered concrete arguments)`. Repeated identical source vectors reuse a view; equal meanings with distinct vectors share only the product. Freeze the local source lookup for M1 replay. A missing local view stays unavailable even if a product exists. No lookup has permission to instantiate.
- Construct descriptors bottom-up from validated closed terms. Match M2a `exactValueType` on that domain, not `passesUnchanged`, coverage or castability. Use nominal leaves, ordered labels and extents, normalized union sets and all phantom slots. Retain the current ID-sensitive callable component rule. Open errors, opaque IDs and unbound terms cannot acquire concrete products just because identical IDs compare equal. Classify existing supported non-product terms explicitly; stop if they require a new language rule or losing a currently valid constructor. Never decide closure by inspecting only expanded fields.

### Building without duplicate reasoning

Use the **same template field recipe** to derive concrete fields on a product miss and source projections on a view miss. A parameter selects its slot, a fixed leaf keeps its resolved identity, an array uses the corresponding element and extent, a nested application requests the corresponding child. A hit with a new view projects source edges only; it does not validate a second definition, synthesize another constructor or borrow the first view's fields. On a joint miss visit each field once, producing both edges. Preserve array forwarding and the nested array's source-origin reuse rule. Do not maintain a second substitution walker alongside M1 `resultTerm`.

Reserve view and product identities before descending through recursive fields. Only the owning transaction can resolve a reservation to a header. A backedge may name it, never read unfinished fields. Validate and seal mutually dependent rows as a group; retain a failed definition's original diagnostic cause locally. Check a hit before expansion depth, reject growing keys at the existing limit. Reserve constructor identity with the group when needed, but do not make it a viable candidate until its signature is complete. Do not infer finite layout from a closed group. Reject duplicate keys and conflicting reservations; no speculative binding, partial group or abandoned key in the successor.

**Constructor signature.** Keep one ordinary generated declaration and function in the template's type namespace per eligible product. Give its stored signature a deterministic definition-side `TypeID` view of the product and children where the current function table requires IDs. Intern these internal references by concrete handle, with no caller `FirstUse`, lexical names, or duplicate constructor associations. They are not source applications, must not satisfy source replay, and need not be allocated when a declaration already supplies the reference. Never choose the first importer as the signature. Use a single read-only projection at a constructed call: validate the resolved base, source view → product edge and selected function; take formal labels/defaults from the definition, slot types from the view's field edges and result from the view itself. Preserve written operand order and `AdaptExact` source IDs. The projected signature is a transient read, not a per-call function row. Check that its concrete meaning matches the stored signature. Synthetic signature references must not recursively demand another constructor.

**Producer boundaries.** `parsed_functions.go` owns one signature batch, including pending terms; do not fold a failed batch into a provider. `tuple_application_calls.go` uses B1. At its slot conflicts (explicit vs result and typed field vs established slot), compare closed meanings, not raw IDs; preserve established reference precedence (explicit, then result context, then first typed evidence, then existing literal defaulting). Never overwrite an established slot on an equal later observation. Keep the actual operand's ID independently. `applied_result.go` stages selected union formals and structured result together. `appendCall` currently records the call first: distinguish a failed result request (no products or result edges) from existing diagnostic-only call retention. Do not silently turn a failure to build a result into a successful concrete call. A later independent body error does not invalidate an already successful signature. Keep private candidate union matching private.

### Readers and verification

| Reader | Required cutover |
|---|---|
| `generic_tuple.go`, `types.go`, `value_identity.go` | Validate source edges against the template and concrete links against canonical meaning. Closed comparisons can use handles after admission. Retain symbolic matching and independent validation, not a second production equality engine. |
| `result_type_constructors.go`, `semantic.go`, `query_growth.go` | Drain newly sealed eligible products once. Count one association per product, not per source view. Check owner, scope, generated marker, result, formals, defaults and origins. Keep ordinary, anonymous and storage constructors separate. |
| `function_lookup.go`, `query_functions.go`, `call_resolution.go` | Use one product-owned target and projected signature for scanned, indexed and pending rows. Reject forged owner/view pairs, hidden bases, duplicate signatures and selector abuse. Preserve explicit `new` peers and current visibility. |
| `array_nested_calls.go`, `parsed_value_bodies.go`, `tuple_return_call_lower.go`, `checked_loop_result.go` | A selected constructed result comes from its validated view, not a bare `fn.Result`. Preserve projected member IDs, scalar/array eligibility and checked result provenance. Audit other direct `DefaultConstructor` reads by variant; leave unrelated storage paths alone. |
| `semantic_dump.go`, snapshot and query validation | Dump source → product links and product → constructor once, in deterministic order. Recompute agreement from authoritative rows, not a potentially stale index. Reject mutated argument, member, owner, constructor, source view, phantom or missing edge independently. |

**B2 exit:** cross the second trace with two importers, reversed requests, explicit and inferred forms where already accepted, repeated aliases, private arguments, same-spelled distinct declarations, phantom/order/extent changes, open controls, recursive closure and late failure. Compare by semantic key, not allocation order. Require B1 rollback on both product hits and misses. Preserve diagnostic ordering, source links, candidate visibility and existing execution gates. No compatibility mirror or second source of truth. If a reader cannot move with its producer, stop before landing either.

Use [the inventory cost gates](TYPE_INVENTORY.md) for both cuts. For B1 measure one and 64 accepted/rejected requests at 8 and 512 unrelated types: zero newly introduced full-table copies or index rebuilds per request, zero additions per rejected request, zero additional generated rows on repeated hits. Separate existing Go slice growth from explicit copying; clipping a populated table before every append can itself force a full copy and must be measured. For B2 count internal signature views separately from source references and products. Require at most one internal signature reference per distinct concrete handle needed by stored signatures. Release builder-only directories once no new demands are possible. M2c verifies remaining scan removal and lifetimes; do not defer an essential index or a correctness dependency to it.

## B2 entry checks after B1

See [error-result inference](ERROR_INFERENCE.md) for the producer dependency, baseline and cutover tests.

B1 landed in `bfb5a12`. Keep its transactional boundary. The following
are **B1-era** observations and required checks against [the union rules](SPECIFICATION.md#union-declarations),
not a list of failures on today's compiler. See [restart evidence](#restart-evidence).

- **Known universal constraint.** At the B1 baseline with `x: any`, `Box(x)` has a generated constructor and call plan, but `makebox(x)` selects a candidate without a completed plan. Bind an unconstrained `t` to the known static `any` in both paths. Test independent `any` source IDs, repeated binders and nested applications. Preserve the distinction between an actual argument of known type `any`, a formal accepting anything, an untyped literal and a genuinely unresolved operand. Do not let `any` prove a more restrictive bound or satisfy a concrete parameter by guessing a member.
- **Pending error inference.** Both paths currently accept a producer declared `!Word` with a provisional error marker. That is not a valid product key. Resolve the return dependency before demanding the product: test no errors (a singleton union of `Word`), one error, multiple errors and propagation. Preserve the specific errors for callers, tools and exhaustiveness. A pending dependency is neither an empty set nor a reason to silently drop a previously supported constructor. Stop before cutover if the producer cannot supply its resolved result.
- **Singleton identity.** With `fetch = fn(w: Word) !Word { w }`, require `Box(fetch(w))` and `makebox(fetch(w))` to share one definition, distinct from `Box(w)`. A use narrowed to `Word` shares the latter. Preserve the original operand and projected field types. Run both declaration orders, raw and indexed, and verify exact alternatives, not just counts. A bare `error` result with one inferred error stays a singleton union; no inferred errors there is invalid. Do not publish a product for an unresolved or empty result.
- **Narrowed uses.** Specialize using the static type at the use. Inside `Int, Float { |n| ... }` on an `any` subject, `Box(n)` means `Box[Int | Float]`, not `Box[any]` or one specialization per runtime member. If only `Int` can reach that case, use `Box[Int]`. Infer this once in switch analysis, not in product lookup. General switch lowering is not a B2 prerequisite.

Keep explicit union construction separate. A proposed `Choice(x)` for a member or subset should use the same admission rule as an implicit argument, with no union tag. This is not a claim of current constructor support or a decision to extend the grammar.

## Restart evidence

At `7467869` the focused IR controls `TestAnySpecializationNestedConstructors`,
`TestAnyConstructorRejectedParent`, `TestAcyclicErrorResults`,
`TestResolvedErrorUses`, `TestTransferDependencies`, `TestOrdinaryErrorExit`
and `TestApplyInferredErrorTypes` pass. They cover different boundaries:
acyclic resolution verifies exact arguments and generated constructors on raw
and indexed paths; the last test still protects a marker-preserving API,
not the desired final closure rule. Its in-tree callers are tests. Migrate
those integrity checks rather than assuming the API seals a result.

A private source probe using `buildSelectiveFunctions` and `directDeclarations`
(`Word` backed by `internal.I64`, empty errors `Problem` and `Other`) added:

```tuppence
Bool = type(internal.BOOL)
Box[a] = type(value: a)
makebox[t] = fn(v: t) Box[t] { (value: v) }
fetch = fn(w: Word, e: Problem, b: Bool) !Word { fetch(w,e,b) }
run = fx(w: Word, e: Problem, b: Bool) {
    Box(fetch(w,e,b))
    makebox(fetch(w,e,b))
}
```

Only the body of `fetch` changes below. These are snapshot observations,
not execution claims or evidence of cross-module product reuse.

| Body | Observed result | Recorded consumers |
| --- | --- | --- |
| `w` | closed singleton of `Word` | both resolve to the same applied type ID |
| `e` | `Word` plus `Problem` | both resolve to the same applied type ID |
| `if b { return e }; w` | `Word` plus `Problem` | both resolve to the same applied type ID |
| `if b { return e }; fetch(w,e,b)` | `Word` plus `Problem` in this probe | both recorded; not proof of a general cycle solver |
| `fetch(w,e,b)` | open marker, valid snapshot, no diagnostic | three `fetch` calls, neither outer call recorded |

**Direct cycle diagnostic implemented:** `TestResultCycleRestart` covers
the unseeded last row; the table records the prior baseline.
[Selected terminal groups](ERROR_INFERENCE.md#recursive-terminal-returns)
now have seeded and handled controls, not general recursive inference.
Require one indeterminate-signature diagnostic with dependency
sites and an annotation location, no dependent product or false no-match,
and intact independent diagnostics. Contrast an explicitly closed result,
mutual forwarding with distinct seeds, a handled edge and a stalled sibling.
Reverse declaration order and compare raw/indexed results. Never diagnose
all recursion as indeterminate. Use the existing [component rules](ERROR_INFERENCE.md#ordering-recursion-and-rollback).

Before B2, separately verify concrete checked-operation error declarations
and owners (start at `lib/core-int64.tup` → `internal.checked_add`), bodyless
providers, selector and duplicate checks, generic substitution, imported
private helpers and narrowed uses. Record any missing language decision;
do not invent error types. Require all inference, rollback and scaling gates
before sharing products. The original B2 exit tests still apply.
