# Tuppence · Representations and their lifetimes

**Design for review. No implementation change.** Baseline `a9e29cf`. This replaces the temporary call handoff, eligibility classifier and rollout proposed in [CALL_HANDOFF](CALL_HANDOFF.md). Its examples remain behavior checks, not a mandate to reproduce the old records. The [assessment](ARCHITECTURE_ASSESSMENT.md) explains the problem. This document defines the destination before choosing a migration.

**A decision should change the representation.** Once a name becomes a reference, no later pass should have to look it up. Once a generic reference becomes a concrete reference, no later pass should have to specialize it. Keep the result, not the argument that led to it. Retain an explanation only where a diagnostic, independent check or explicit tooling request needs it.

## 1. What a consumer sees

```tuppence
identity[t] = fn(x: t) t { x }
choose = fn(a: Int, b: Int) Int { a }
run = fn(x: Int) Int {
    a = identity(x)
    b = a
    choose(b: identity(x), a: b)
}
```

Below, names prefixed by `@` are illustrative declaration identities. `%` denotes a value. This is notation, not Tuppence syntax or an ABI.

```text
Bound                 Typed, concrete                            SSA, before optimization
x ↦ parameter 0       %x : Int                                   entry(%x: Int)
a ↦ identity(x)       %1 = call @I(%x)                             %1 = call @I(%x)
b ↦ a                 [b denotes %1; no second evaluation]       %2 = call @I(%x)
identity(x)           %2 = call @I(%x)                             %3 = call @C(%1, %2)
choose(b: …, a: b)    %3 = call @C(%1, %2)                        return %3
                      return %3
```

`@I` is an ordinary function with signature `Int → Int`, owned by the module defining `identity`. `@C` is `choose`. The signature table supplies result and effect; the lines do not store second copies. The first use requests `@I`, the second reuses it. **One concrete function, two calls, one alias, no alias operation.** The argument expressions have already been evaluated in written order before their values are arranged in formal order. No selector string, source label, generic substitution, alias chain or candidate list is needed to execute these calls. A jump or a merge would distinguish the structured and SSA forms more clearly; straight-line code should not need two physical copies.

## 2. Representations, not a pile of snapshots

Use three families: **source**, **semantic**, **execution**. The rows below are logical guarantees, not a requirement for a file format, a whole-program traversal or a resident copy per row. A transform can construct its consumer's rows directly. A completed unit is immutable. Share a component only if the new consumer needs it; a pointer to a prior snapshot is not disposal.

| Product | Invariant and remaining questions | Last use and disposal |
| --- | --- | --- |
| Parsed module | Syntax, spelling, grouping, spans. No binding claims. | Once an item's declaration and body have been consumed and required source checks run, release its tree and tokens. Retain source slices only via the separate source service. |
| Declared module | All files contribute declaration identities, signature terms, imports, scopes and original overload families before checking bodies. | Release import search and collection scratch after sealing the namespace. Keep exported compile-time interfaces until the final importer and template use, not in runtime module values. |
| Bound body | Local reads identify definitions, not names. A callable head identifies an ordered search domain, not a premature winner. Receiver-dependent lookup may still need a type. | Drop the spelling environment on leaving scope once captures, templates and unresolved obligations have their needed references. Drop each search domain when resolved or diagnosed. |
| Checked template | Binder terms and explicitly typed requirements stand for the operations not yet concrete. Everything independent of binders is checked. | Keep one compact recipe per needed generic until demand closes. Drop a substitution frame when its instance has been built. Drop the recipe and lookup context after the last possible demand, not after the first instance. |
| Concrete typed body | Explicit definitions, typed operands, concrete targets, ordered effects, structured branches and exits. No generic, unchosen conversion, overload set or untyped literal. A target's concrete header may be known before its body. | At whole-program closure verify all required targets have definitions or permitted intrinsic implementations. Drop work queues, template indexes and instance registries after exporting any required symbol/diagnostic data. Release each structured body after SSA construction and verification. |
| Value SSA | Block parameters, typed definitions, explicit edges and terminators. Calls refer only to concrete targets or concrete callable values. | Drop source scope, structured control, binding versions, temporary block maps and discharged obligations. Replace optimized units, discard old versions and invalidate dependent analyses. Preserve effects, possible observable cleanup, runtime type distinctions and failure behavior. |
| Storage SSA → target | Concrete layouts, ABI, contexts, ownership transfers, cleanup and runtime tags are explicit before emission. | Drop escape/liveness proofs after their last verifier. Keep only machine-relevant descriptors, symbols and requested provenance through emission. Runtime data is not a copy of the compiler's type table. |

A language server may deliberately retain a bound or analyzed unit for queries. That is a separate owner with an explicit revision lifetime. A batch compilation should be able to drop it. Immutability means no observer sees a prior value change; it does **not** mean retaining history.

## 3. Make alternatives explicit

Illustrative algebra below. `A | B` means a closed choice of compiler data constructors, not a proposal to change user-facing union syntax. Each constructor has exactly its own payload. An empty argument vector is valid for a zero-argument call, not a failure sentinel.

```text
Binding      = Constant(ExactTemplate) | Value(Def) | Rebindable(Version, FixedType)
Head         = Family(SearchDomain) | Member(Receiver, MemberName) | ViaValue(Def)
BoundRead    = Local(Def) | Formal(Param) | Capture(CaptureID) | ModuleMember(Decl)

Progress[A]  = Done(A) | Waiting(Dependencies) | Invalid(DiagnosticID) | Blocked(CauseID)
Check[A]     = Accepted(A) | Refused(NonemptyDiagnostics)

TypeTerm     = Known(TypeID) | Binder(BinderID) | Apply(TypeTemplate, TypeTerms)
             | Shape(StructuralTerms)
RecipeTarget = Fixed(FunctionID) | Demand(FunctionTemplate, TypeTerms)
             | Required(RequirementID) | ViaCallable(TemplateValue)

Output       = NoResult | Returns(TypeID)
Target       = Direct(FunctionID) | Indirect(CallableValue)
Definition   = SourceBody(ConcreteRegion) | Intrinsic(Primitive)
Function     = (ConcreteSignature, Definition)
Call         = (Target, LogicalArgumentTuple)
Step         = Let(ValueID, ProducingOp) | Perform(NoResultOp)
Control      = Yield(Values) | Return(ReturnPayload) | Break(Values) | Continue(Values)
Terminator   = Jump(Edge) | Branch(Test, TrueEdge, FalseEdge) | Exit(ReturnPayload)
```

These are excerpts of different types, **not** fields of one node. In particular:

- `Progress` lives in analysis, never in a checked operation. `Waiting` names an actual dependency; it is not a type. Failed bindings mask prior names; a denied write keeps the prior valid version. Independent siblings are still checked. `Blocked` suppresses only diagnostics requiring the missing fact. A forbidden effect does not erase the callee's known result during recovery. A clean diagnostic list alone does not construct `Accepted`.
- `TypeTerm` and `RecipeTarget` are for templates only. Concrete signatures cannot contain a binder. A union constrains a cell. `any` is the resolved universal union. Return `_` and the error set in `!T` or `T | error` are inference obligations, never concrete arguments. Resolve them before sealing the dependent signature; `?T` includes `Nil`. Exact identity, directional coverage and explicit narrowing are distinct checks.
- A resolved union keeps its union identity even with one member. Substitute zero or more inferred errors; never seal an empty result union. A singleton and its member give different concrete arguments. The resolved signature needs neither the inference marker nor a fallibility flag. A narrowed use can refer directly to the member without changing the producer's signature.
- `Let` binds a result; a discarded result can still have effects. `Perform` cannot be read as a value. Direct calls take the signature of a concrete declaration. An indirect target carries a concrete callable signature and context; it is not an unresolved name. Taking a function reference and invoking it are separate operations. A partial application creates a callable with captured values, not a call with missing operands.
- `ConcreteRegion` sequences steps and structured alternatives, including tests with branch-local values and loops with explicit carried slots. Its terminal control is checked against the enclosing region. `Break` and `Continue` target only the innermost loop. For initialized loops their values must match the initialization shape; do not impose that rule on initializer-free loops. `Return` exits the function. SSA replaces those constructs with edges and function exits, not a union of old and new control forms.
- Sum types exclude irrelevant fields. They do not prove that a target belongs to this program, that operands match its signature, or that a use is dominated. Stage constructors and verifiers must still enforce these relational invariants. In Go use private constructors and closed variants with exhaustive checks; do not encode a tag and every variant's fields in a public struct. In a self-hosted compiler these boundaries can become native sums and pure pattern matches.

## 4. Pure transformations and demand

```text
declare    : ParsedModules × BuildContext → Analysis[Declarations]
bind       : Declarations × ParsedBody → Analysis[BoundBody]
check      : World × BoundBody → (World, Analysis[ConcreteRegion | TemplateRecipe])
request    : World × ValidatedDemand → (World, Progress[ConcreteRef])
finish     : World × Roots → Check[ConcreteProgram]
lower      : ConcreteProgram → VerifiedValueSSA
optimize   : VerifiedValueSSA → VerifiedValueSSA
place      : VerifiedValueSSA × TargetABI → Check[StorageSSA]
emit       : VerifiedStorageSSA → Artifact
```

`Analysis` pairs recoverable facts with ordered diagnostics. `World` is a build-local value containing sealed declarations, recipes, module products and outstanding work. The source loader and artifact writer handle I/O outside these transforms. `BuildContext` fixes target, prolog, source revision and language options. Results depend on explicit inputs, not a process-global registry. Lowering and emission above show the success path: unsupported target operations and verifier failures return explicit errors, never a partial artifact. Verify storage before emission.

Use one pass of meaning per fact, not one pass over all syntax. A generic caller can build a recipe while a concrete caller requests an instance. Checking declared source obligations and deciding which implementations to emit are distinct: dead code is not permission to suppress source diagnostics. A check-only client may inspect a known concrete signature without claiming an executable definition exists. `finish` cannot succeed for a reachable unresolved implementation. No backend may fill in missing language semantics.

**Before a header exists**, analysis owns a dependency graph of signatures and unknown terms. Process acyclic dependencies directly. Within a cycle, retry only dependents of changed facts. If no progress is possible and the result is indeterminate, report the cycle and an annotation site. Never choose a union to break the tie. This is not recursive instance construction: a `Building` entry cannot stand in for an unknown signature. Nor does a known signature prove a finite storage layout.

### A module owns two distinct collections

1. **Source namespace:** closed after declaration collection. Public/private visibility and overload tiers see only source declarations. A caller selects the declaration before requesting an instance.
2. **Concrete products:** source-defined concrete entities and generated instances share one typed inventory per kind. The defining module owns both. Adding an instance never adds an overload, changes an import or creates an automatic field of the runtime module value.

The lookup index is temporary. The product is not. On disposal of the index, direct references to the concrete type or function remain valid. A build-local ID can be a compact index; an emitted symbol must be deterministic, not derived from request order. Type identities, function identities and value IDs are disjoint.

### Request protocol, common to types and functions

```text
TypeKey     = (TypeDeclarationID, ordered canonical concrete type arguments)
FunctionKey = (FunctionDeclarationID, ordered canonical concrete type arguments)
Entry[R,H]  = Building(R, H) | Complete(R) | Failed(DiagnosticID)
ValidatedDemand = (ClosedKey, SelectedProviders)
```

Absence is a lookup miss. `R` is a typed concrete identity. `H` is a concrete function signature or a nominal type header, **not** a dummy body or layout. A type alias resolves to its target. Preserve distinct nominal declarations, ordered arguments including phantom ones, structural member names/order, extents and canonical union membership. Neither storage identity nor printed signatures are keys. Canonicalization must agree with semantic equality; an implementation may use an interned representative or a checked structural key. Never structurally expand a recursive nominal to compute its identity.

For a nested declaration, include enclosing type substitutions that affect its meaning in the ordered key, outermost first, then its own arguments. Runtime captures never enter the key. `SelectedProviders` is temporary evidence for the winning demand, not a key component: each requirement points to its chosen declaration and any closed arguments or projection needed to use it. No requirements means an empty vector.

1. **Choose before requesting.** Match arguments privately, substitute into effective contracts and check requirements **before ranking applicable candidates**. Resolve required operations in the generic's captured lexical environment with receiver-home priority, never the caller's local overloads. A failed requirement eliminates that candidate; keep searching eligible alternatives. If none applies, report at the call with related requirement origins. Retain the winner's provider identities, discard losing trials, then request the instance. No losing candidate mutates the world. Per-use adaptations use the appropriate expression scope. A dependent invocation inside a template records an obligation until substitution permits this same applicability check. A trial signature does not register an instance.
2. **Hit.** For `Complete`, return the existing reference. For `Building`, permit a reference requiring only the known header; add the dependency. A request needing the body or layout waits. For `Failed`, return the prior cause, not a second error at every use.
3. **Miss.** Reserve the identity in the defining module, establish the header and publish `Building` in a successor world **before** expanding dependent members or bodies. For a function, close parameter and result types first using the type registry; for a nominal, the declaration and arguments suffice to reserve the header. Inferred results that cannot yet be established stay in analysis, not a falsely concrete header.
4. **Expand.** Substitute in the definition environment. Replace requirements with the selected providers, without repeating lookup or ranking. A provider that is itself generic requests its own validated instance. Concrete type members, constructors, functions and references may request further instances. Rewrite each closed demand to its ordinary concrete identity. An identity is not a runtime evaluation or a fresh allocation.
5. **Seal.** Accept a recursive group together when each local body/definition checks and all external dependencies are complete. Reject impossible by-value size cycles at layout; allow representable indirection. Propagate a failed dependency to unfinished dependents, preserving its primary cause. Bound expanding chains such as `f[T] → f[Box[T]] → …` with a deterministic diagnostic and demand trace; a repeated identical key is not growth. No `Building` or `Failed` entries escape into executable IR.

The key assumes a given declaration and arguments uniquely determine its requirements in the definition environment. If two callers could supply different implementations for the same key, reject that design premise before coding; silently choosing the first would be incorrect. Caller-specific conversions and captured context **values** belong at uses, not in the shared body. No cross-build persistence is proposed.

**Example:** module `M` declares `Box[t]` with a field of type `t` and `wrap[t]` returning `Box[t]`. Two importing modules request `wrap[Int]`, one through a type alias. The first closes the result via `M.Box[Int]` and reserves `M.wrap[Int]`; the second gets the same function and type identities. An unrelated I64-backed `Meter` requires distinct products. Reversing importer traversal changes neither overload selection nor semantic identity. Generated references back to a caller-owned type do not introduce a source import or permission to inspect private names. Keep source dependency order separate from the graph of compiler products.

### Generated callables: share the type, not the captured values

At each final `*`, derive the remaining parameter tuple on demand. Keep unfilled slots in declaration order, including names, types and defaults bound in their original environment. The implied callable type includes that remaining schema, result and effect. Different default values, different defaulted slots, or the absence of a default **distinguish these types**, even if their completed argument tuples have identical layouts. Reuse an equivalent schema across sites. A conservative implementation can compare bound default recipes and their lexical dependencies rather than trying to prove arbitrary expressions equivalent. Captured runtime values are not type keys. General callable conversions remain a separate question.

For `f` with five parameters `a…e`, defaults on `d` and `e`, and compatible supplied values:

| Expression | Remaining slots | Supplied original slots |
| --- | --- | --- |
| `g = f(1, *)` | `b, c, d, e` | `a` |
| `h = g(2, *)` | `c, d, e` | `a, b` |
| `i = h(3, *)` | `d, e` | `a, b, c` |
| `i()` | Full invocation | Fill `d, e` from their defaults now |

Compose slot mappings, including named arguments, back to the original tuple. Preserve supplied values without re-evaluation. Never force a remaining default because the partial could already be called. A new instance from `f(9, *)` can share `g`'s type and generated code, not its captured `a`. Reusing `g` to form another partial must not mutate `g`. Code reuse additionally requires compatible targets, mappings and capture layouts. Reuse closure conversion and capture analysis where practical, not as a correctness requirement. One or more environment records can carry lexical captures, the original callable's context and supplied arguments. Eliminate, flatten or stack-allocate them only when lifetime and escape analysis permit it. Heap avoidance is an optimization.

### Logical tuples survive physical decomposition

```tuppence
A = type(i: Int, s: String)
f3 = fn(i: Int, s: String) []A {
    A[it, it, it]
}
```

The entire input here is the logical tuple `(i, s)` in formal order, excluding hidden context. It remains available as `it` even if the ABI splits the arguments. At each array position construct the required `A` from those values under ordinary tuple construction rules. This does not equate an anonymous tuple with a nominal type. A backend may assemble a struct or initialize element fields directly; the result has three logical elements, no dependency on a dead parameter frame and no repeated argument evaluations. Handle `String` according to the chosen ownership plan. A projection-only use need never assemble a struct. Tuppence selects its C interface; the target ABI and C compiler determine actual register and stack use.

**Choose representation per use.** One semantic type may be inline in a field, passed indirectly, split among locals and stored inline or indirectly in an array. Consider size, alignment, union siblings, array stride, escape and calling convention. Prefer inline small immutable values when feasible. Do not turn a storage choice into a different overload, nominal identity or source-level ownership rule.

**Recursive values require both termination and indirection.** A direct recursive field needs a nonrecursive alternative such as `Nil` or a leaf, and the recursive alternative is indirect. Apply this to each participating link in mutual recursion. A slice such as `children: []Node` already provides both an empty case and indirection; no nilable element is required. A positive fixed-length inline array does not supply that escape. Check termination of the concrete type graph, not just the presence of a union token. A pointer alone cannot establish finite construction.

**Static constraint versus actual member.** A union-typed SSA definition records what its consumers may assume, not a union-valued payload. Evaluate a switch subject once. For a type list such as `Int, Float`, combine the matched member sets and intersect with the incoming possibilities not already covered. Infer the block parameter at that edge, before checking its uses. Keep singleton identity and distinguish an unreachable edge from an unknown type. Only subtract an entire type when all its values are covered. Track exclusions from `any` symbolically if needed; do not enumerate a universe or fabricate a new nominal type. This inference is distinct from joining the results of the case bodies. Carry the resulting static type and necessary tests into lowering, not the history of inference.

**Union operations** ([worked traces](UNION_LOWERING.md)). `Inject(member, destination)`
and `Widen(value, destination)` are distinct producing operations. A
`Partition(subject, acceptedSet)` test feeds a branch whose edges bind the
intersection and remainder. `Project(subject, member)` needs proof for that
same definition on every incoming path. Partition is not a demand for a
multiway switch. Retain the original value and both static types through
widening; discard the inference history. Do not select boxes or assign tag
numbers in value SSA.

**Runtime type indices are dense.** After specialization, close the set of fully resolved types needed by tags, runtime metadata and their dependencies. Assign deterministic consecutive indices to that set, translating from semantic identities; never allocate by the largest compiler ID. The logical unsigned 32-bit tag (31 index bits plus one reference bit) encodes `(runtimeIndex << 1) | isReference` for the **actual member**, never the union. A descriptor for a union (including `any`) may be needed for metadata; that does not authorize its index as a payload tag. An array `[]any` or tuple `Box[any]` can itself be a member. Injection supplies the member tag when needed. Widening and narrowing preserve member identity even if the payload must be repacked. Elide tags when proven redundant. Right shift recovers the table index. The low bit describes the payload, not ownership, allocation region or calling convention. A stack-backed reference is legal only within its lifetime. Layout and escape rules are in [IR_OWNERSHIP §§5–7](IR_OWNERSHIP.md#5-type-table-and-layout-descriptors).

## 5. Eliminate dependencies, not individual table entries

| Decision | Replace with | Do not carry forward |
| --- | --- | --- |
| Name, shadow, version, capture | Resolved definition or captured value | Scope search, old spellings, alias chain once validated. Preserve binding locations separately where needed. |
| Immutable literal or exact integer fold | One construction per **use** from the shared template; discard the template after all users, including exports | Candidate storage sets and fold work. `n = 7` may supply two wrappers; `n = identity(x)` never becomes a template. |
| Selected call | Evaluate written operands in order, materialize the selected conversions, map their values into formal slots | Ranking, label map, candidate failures and provisional bindings. Do not erase observable conversion calls. Preserve default evaluation rules; do not invent an order for unsettled cases. |
| Generic obligation | Ordinary concrete target or a diagnostic | Contract search, substitutions and provider proof after closure verification. No runtime generic dispatch machinery. |
| Branch/loop | One test evaluation, explicit narrowings and edge arguments; all step operands see old carried state | Implicit `it` lookup and lexical frames. Do not lose the runtime tag test or evaluate its producer twice. |
| Storage and cleanup | Concrete allocation, move, sharing and cleanup actions where required | Abstract analyses after verification. SSA use counts are not ownership counts. Never discard a possible finalizer merely because its value is unused. |

**Compiler disposal is not runtime destruction.** Before discarding structured control, transfer abstract cleanup obligations and ordered scope-exit sites to SSA, including fallthrough, return, error propagation, break, continue and loop backedges. Preserve the distinction between transferred results and iteration-local obligations. Before any value optimization, verify this transfer and check effects conservatively, including potentially observable destruction of an unused value. Preserve exit order and do not move cleanup across observable operations. Only discard these obligations after storage lowering replaces them with verified actions or proves no action necessary. This does not settle ARC or early destruction policy.

**Provenance is not a back door to old representations.** Keep a sparse side relation from current identities to compact source anchors `(revision, file, start, end)` and, when needed, a definition or instantiation anchor. Rewrite it when transforming values; keep multiple causes only for consumers that need them. Materialize diagnostic code, ordered spans and printable arguments before releasing the evidence that explains a failure. Release source buffers after rendering or transfer their ownership to a diagnostic client. Avoid a chain of parent snapshots or recursive origin graphs. No operational transformation may use provenance to rediscover a callee, type, slot or evaluation order.

**Trust boundary:** validate lexical links, source correspondence and chosen adaptations while both sides exist. Public lowering of externally supplied source and IR must still independently verify their correspondence or reject; a source span alone proves nothing. Retiring the syntax early in a trusted batch build is not permission to trust externally supplied graphs. Verify concrete closure, SSA dominance/edges/effects and storage obligations at their respective boundaries. Compiler invariant failures are not user type errors.

**Reclamation policy.** “Drop” in §2 means the next representation no longer depends on that information, not that the transform must free it. After folding `6 * 7` to `42`, return the constant without a link to the old expression. Ordinary reachability handles pointer-based nodes. In an indexed arena the unused rows can remain untouched until the entire arena is released. No placeholders, per-row deletion, renumbering or last-use accounting are required. IDs are valid within their owning table's lifetime. A new table may use new IDs; translate live references before retiring the old table. This tolerance for unused compiler rows does not apply to emitted runtime type tables.

Group storage by natural body, module or build lifetimes. Keep recipes and indexes while any phase can request another specialization; an empty queue alone is insufficient until all producers have closed. Retaining them through the build is acceptable. Avoid accidentally pinning an old arena through a diagnostic closure, borrowed slice or chain of prior worlds. Measure retained memory before introducing finer reclamation. A private transient builder is acceptable if old inputs remain observationally unchanged and no borrowed slice escapes.

## 6. Review gates before a migration plan

| Counterexample | Required result |
| --- | --- |
| Five-slot chain above, branch twice from `g`, vary or remove defaults | Reuse equivalent residual types, distinguish changed defaults, preserve each context and allow explicit overrides at completion. |
| `f3` with aggregate and split inputs; return the array beyond the frame | Same three `A` values, field order and lifetimes under both conventions. No mandatory temporary struct. |
| Direct or mutual recursion without a leaf; then add a leaf or use a slice | Reject unguarded links; accept finite alternatives and empty child slices. No infinite inline layout. |
| Sparse compiler identities; same type inline and via a borrowed stack reference | Dense runtime entries, same decoded index, opposite low bits. No dangling pointer or release based on the bit alone. |
| Inner generic with unmet contract, viable outer function; then remove the fallback | Select the outer function without registering the inner instance. With no fallback, diagnose at the call and identify the missing requirement. A caller-only provider cannot change either answer. |
| Mutually inferred results with no anchor; then add a sufficient annotation | First report the indeterminate cycle without allocating instances. Then establish headers before body recursion. |
| Unread resource in one loop arm, early exit in the other | Preserve ordered cleanup on the owning path only, including iteration exits; dead-value removal cannot erase it. |
| Same generic used from two modules, alias vs unrelated wrapper, phantom argument, shuffled traversal | One product per semantic key in its home module; source candidate sets unchanged. Compare by canonical identity, not sequential IDs. |
| Self and mutual recursion; one rejected member; growing type arguments | Finite group references reserved identities, failure prevents closure, growth terminates diagnostically. No placeholder bodies. |
| One effectful producer read twice vs two identical written calls; reversed labels with effects | One vs two evaluations. `choose(b: trace(2), a: trace(1))` traces `2, 1` and returns `1`. No alias instruction required. |
| One immutable `256` used at Wide, Octet, Wide; mixed invalid and independent siblings | Separate constructions at valid uses, one range-related primary for the failing use under existing policy. No first-use commitment, cascade or executable prefix. |
| Known generic result with unsupported backend; body using a failed generic requirement | First keeps its semantic type; second cannot enter a closed executable program. No reinterpretation by the emitter. |
| Destroy previous stage roots, then verify, optimize, render diagnostics and emit; repeat with IDE retention | Batch result remains usable without old snapshots. IDE retention changes lifetime only. Compare source diagnostics and runtime behavior, not obsolete operation counts. |
| Corrupt a same-typed operand and its metadata together; remove a cleanup effect | Independent source check or stage verifier rejects the substitution before disposal; optimization cannot silently erase the effect. |

**Proposed decisions:** use one concrete product inventory per module, separate from source lookup; use compact recipes only while generic demands can arise; lower structured concrete values directly to SSA without a second call-plan IR. Reject a permanent history of invocation decisions. Do not settle runtime module projection of specializations, symbol encoding, full defaulting, closure ABI or ARC here. Those are distinct language or runtime decisions, not reasons to preserve old compiler records.

The [migration plan](IR_MIGRATION.md) maps current subsystems to these contracts and proposes the first independently testable change. This document does not authorize code changes.

Sources: [SPECIFICATION](SPECIFICATION.md) §§ module values (329–344), generic declarations (1237–1242), function references (1371–1392); [IR_DESIGN](IR_DESIGN.md) §§2–4, 7–9; [IR_OWNERSHIP](IR_OWNERSHIP.md) §§1, 4–5. These specify constraints and earlier proposals, not evidence that the current compiler implements this design. The compiler namespace is `internal`.
