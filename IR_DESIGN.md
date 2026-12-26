# Tuppence intermediate representation proposal

Design draft, revised 2026-11-23 for ownership and storage lowering. For discussion; this document does not authorize or implement
language, parser, runtime, or backend changes.

This proposal records the design discussion and recommends an implementation
structure. **Agreed** means established in that discussion. **Proposed** means a
recommendation awaiting review. **Open** means a decision is still needed. Existing
specification text is not silently superseded: discrepancies are called out below
and should be reconciled when the corresponding design is accepted.

The companion [ownership and layout proposal](IR_OWNERSHIP.md) examines allocation,
union representations, and the proposed strong-count and call-transfer protocol in more detail.

### Implemented: semantic query lifetime

`IndexedProgram.Query()` borrows the ordered snapshot, including nested slices.
Share a handle only among readers; discard it before editing the snapshot, even
for a same-length replacement or reorder. Typed positions and ordered name
buckets are derived facts, not identities, cached winners or serialized IR.
Raw lookup remains available. `Valid` checks the tables and builds fresh facts.

The checker owns a separate view after body scopes and forward array inference
are complete. It records calls, diagnoses overloads and publishes checked bodies
before dropping that view. A constructor trial reads the base plus its own
suffix; a nested winner joins the enclosing trial, not the published program.
Only the outer winner installs declarations, signatures and scope entries.
See [semantic indexing evidence and limits](SEMANTIC_INDEXES.md#handback-results).

### Implemented: module construction

Fresh inventories containing only independent nominal type batches (including
empty batches) can share validation. Validate the base first. Each module adds
only closed declaration/type/entry triples to its own empty initial scope;
check IDs, ownership, names and import collisions at that boundary. No prior
type or reference can depend on these additions. Validate the complete private
union before publishing it. On any failure or ineligible inventory, use the
original dependency walk and individual staged checks on the untouched base.
In particular this optimization does not cover prolog injection, references,
generated tuple constructors, defaults or partial table installers.

The signature pass extends its private identity maps only from committed rows,
removing speculative scope positions on rejection or a no-op. Previously
selected functions in disjoint scopes need no selector reassignment. A prefix
with preloaded functions, additional constructors or overlapping scopes takes
the full family join; selector edits are private until the batch commits.
`beginSignaturePhase` detaches scope headers and clips inherited table tails
once. Intermediate versions are exclusive to the module loop, not snapshots
available to borrowers. A batch may write beyond the committed lengths but
cannot publish those lengths on rejection. For simple returns it replaces the
root entry slice privately, restoring the old header on failure. Defaults and
complex bodies keep separate scope headers with clipped nested tails because
constructors can extend a different root. Standalone installs detach anew.
Signature type positions retain the first row per ID; the private reader
searches only the trial suffix after a miss. Structural interning is separate.
Result constructors still install in scope and type order, without running a
discarded validation after each scope. Public validation derives ownership,
import paths and scope ancestry anew, independently of every construction view.

## 1. Recommendation

Introduce a `tup/ir` package containing two related representations:

1. A semantic representation that retains scopes, declarations, structured
   expressions, generic requirements, and inference constraints. It has explicit
   value identities early, but can represent unresolved information.
2. A typed, monomorphic SSA representation with basic blocks, block parameters,
   explicit calls, and explicit control flow. This is the input to optimization
   and eventually ownership and storage lowering.

Do not require every semantic-analysis intermediate state to be an executable SSA
program. In particular, unresolved overload sets, reusable literals, and generic
requirements are meaningful compiler objects, but not executable instructions.

Use immutable published snapshots and private mutable builders. Keep semantic
type identity, runtime type-table indices, and physical storage layouts separate.
Target C first; keep the semantic and SSA layers independent of C syntax and ABI.

This is a proposal for related stages, not a request to implement every stage at
once. The first coding milestone should establish IDs, semantic tables, binding
versions, and diagnostics; executable SSA follows once a small typed subset works.

## 2. Established constraints

| Area | Agreed direction |
| --- | --- |
| Backend | Whole-program compilation to C in v1. Independently linkable Tuppence libraries are a non-goal. LLVM/WASM are later possibilities. |
| Value semantics | No mutation visible through aliases; no language-level allocation identity. |
| `mut` | Sugar for successive bindings of one fixed type, with rebinding allowed only in the exact declaring scope. Inner bindings shadow outer names. |
| Blocks | Values leave inner scopes through block results or explicit control-flow exits, never by assigning an outer binding. |
| Closures | Capture snapshots of values, not mutable binding cells. |
| Call effects | `fn` may call `fn` by name or reference. It may store an `fx` callable but cannot invoke it. `fx` may invoke either. |
| Parameters | Formal parameters form a tuple definition, including names and defaults. Actual arguments form a tuple construction. Anonymous tuples also have generated types, constructors, and enumerable metadata. |
| Effect ordering | Invocations of `fx` inside `fx` preserve their source order. Pure calls may be deduplicated and reordered subject to dependencies and the eventual failure/divergence rules. |
| Literals | An immutable binding whose value is a literal remains a reusable literal template: each use may instantiate it under the same rules as the literal written at that use. Integer and float literals/templates begin with their category's admissible storage-type superset, including byte arrays. Mutable bindings, function-call results, and values with an established concrete type do not behave this way. |
| Literal defaults | If one non-generic candidate remains applicable, literal/template storage types are tried in the specified priority order through the candidate's ordinary type constructors. When a semantic default is needed, insert `Int`, `Float`, or `String` construction and resolve the spelling lexically at the expression scope. An integer outside integer range defaults through `Float`. |
| Conversions | A known concrete value is not implicitly converted merely because another parameter type would fit. If a suitable existing cast function is in scope, the compiler may insert a call to it; the compiler does not synthesize the cast function. Anonymous structures may adapt to an expected named type; the reverse is not implicit. |
| Lookup | UFCS searches the receiver type's home module before lexical scopes. Unqualified calls, including those lowered from operators, search lexical scopes from the inside out. Within a location, candidates are considered in priority tiers: exact concrete matches, generic matches, then `any` matches. A lower tier cannot displace an applicable higher tier. |
| Module resolution | A relative import path is resolved against the current module, then the program root, then configured module search paths. A leading `/` goes directly to the configured absolute module-path roots rather than applying current-module or program-root-relative lookup. The resolved module identity remains distinct for each path/version, including when local aliases reuse the same name. |
| Core imports | Core standard-library types and functions are introduced through a compiler-provided prolog by default. The prolog is the language's controlled include-like exception: its selected exports and aliases occupy a synthetic lexical scope immediately outside the current module's initial scope. A compile option may suppress it, including when building the standard library itself; the selected core set is architecture-dependent. `Float` defaults to `Float64` unless the target does not support it, in which case the architecture-specific prolog selects a supported alternative. Ordinary module imports bind a module to a local symbol for qualified calls; type constructors and cast functions outside the prolog require explicit local aliases for unqualified implicit resolution. Core symbols therefore participate in an explicit, controlled prolog environment rather than blanket imports being generally available. |
| Storage descriptors | Internal descriptors such as `I8`, `I64`, `U8`, and `F64` are declarations in the compiler's `runtime` module, not compiler-global names. Library code refers to them through `runtime.I8` or an ordinary local alias such as `I8 = runtime.I8` (or a runtime export list). Literal applicability consults the resolved storage descriptor on an ordinary constructor signature; it never special-cases names such as `Int8` or `Int`. |
| Generic environment | Specializations retain the generic declaration's home module and lexical environment. Caller-local functions are not injected into that environment. |
| Contracts | Compile-time requirements, including requirements inferred from operations on generic parameters. No runtime interface or method tables. |
| Unions | Finite unions may dispatch by generated switches when all alternatives have applicable calls. `any` is universal; a finite enumeration of concrete members cannot exhaust it. A return `error` placeholder is resolved by inference; check coverage against the resulting types. |
| Return inference | Infer when unambiguous; require annotations when recursion or other dependencies make inference indeterminate. |
| Types | Only internal primitives have hard-coded type identities. Standard types are language-defined, although the compiler may know their roles. |
| Placement | One semantic type may have stack or heap storage in different contexts. Heap references in stack values still carry ownership obligations. |
| Layout | Logical member order is distinct from physical order. Ordinary layouts sort physical members by decreasing storage size, then name or logical slot, respecting alignment; `@cstruct` follows declared order and target C ABI alignment and padding. Full C ABI support is not guaranteed. |
| Runtime tags | `tag >> 1` is a dense runtime type index. The low bit distinguishes a reference payload (including a stack borrow) from an inline value. It says nothing about ownership. Tag width remains open. |
| Future layout | Separate array tag regions and struct-of-arrays are stretch goals. Logical array elements need not have contiguous storage. |

## 3. Pipeline and stage guarantees

```text
AST + source snapshots
  -> declaration collection and semantic indexing
  -> name/candidate discovery + constraint solving + generic requirements
  -> checked semantic snapshot
  -> reachable specialization and compile-time elaboration
  -> typed monomorphic SSA
  -> value/control-flow optimization
  -> closure, escape, ownership, and representation planning
  -> explicit ownership + storage operations
  -> ownership-aware cleanup optimization and verification
  -> C lowering, runtime metadata, and C emission
```

This is a dependency outline, not necessarily one linear pass per line. Name
resolution and typing require a worklist. Specializing a generic body may discover
more specializations. Layout and escape decisions may require bounded iteration.
Each stage must nevertheless publish a result with a stated invariant.

Effectful-cleanup eligibility must be checked before value optimization, even
though the actual retain/release instructions arrive later. Otherwise dead-value
removal could discard a resource's required cleanup before ownership lowering
ever sees it. Carry abstract cleanup obligations/effect summaries through early
stages; only their concrete implementation is deferred.

| Published result | What it guarantees |
| --- | --- |
| Indexed semantic snapshot | Source identities, scope graph, declarations, and expression identities exist; unresolved references are explicit. |
| Analyzed semantic snapshot | Available resolutions and types are recorded with diagnostics; pending/error states remain usable by the language server. |
| Checked program | All reachable code is valid, except generic operations represented by checked requirements to discharge at specialization. |
| Monomorphic program | Every reachable executable function has concrete parameter/result types and resolved callees; no runtime generics or unresolved literals. |
| SSA program | Definitions dominate uses, edge arguments match block parameters, effects are ordered, and every block has a terminator. |
| Storage program | ABI, layouts, allocation classes, ownership transfers, and cleanup paths are explicit and verified. |

Do not encode stage completeness using an `any` type or a nil type pointer.
Unknown, erroneous, generic, open-union, and concrete types are different concepts.

### Package direction

Proposed initial organization, all under the new `tup/ir` sub-package:

```text
ir/
  ids.go, source.go, diagnostics.go
  scopes.go, declarations.go, bindings.go
  types.go, constants.go, constraints.go, calls.go
  semantic.go, builder.go, verify_semantic.go, format_semantic.go
  ssa.go, instructions.go, terminators.go
  verify_ssa.go, format_ssa.go
```

Add files as their milestones arrive; do not create empty shells. Semantic passes
can initially live in this package with unexported implementation details. A later
`sema` package may own orchestration when a useful boundary emerges. C emission
belongs in a separate backend package. `ast` and `parse` must not import `ir`.

## 4. Identities, snapshots, and builders

The following Go sketches illustrate shapes, not a compilable API. Supporting
types and closed alternatives are described in prose rather than fully expanded.
Exported fields in these sketches show content for review. The implementation
should keep published mutable containers private as described below.

```go
type ModuleID uint32
type ScopeID uint32
type DeclID uint32
type BindingID uint32
type ExprID uint32
type TypeID uint32       // Compiler identity; not the emitted runtime tag.
type TypeVarID uint32
type FunctionID uint32
type FileID uint32
type OriginID uint32

type Span struct {
    File FileID
    Start, End uint32    // Half-open byte offsets in a source snapshot.
}

type Origin struct {
    Primary Span
    DerivedFrom []OriginID
}
```

Reserve zero for invalid IDs. IDs are meaningful in their owning snapshot; SSA
value/block IDs additionally belong to one function. A pass preserving an entity
preserves its ID where practical; cloning gets a new ID with provenance. IDs need
not survive source edits. Verification rejects out-of-range and cross-owner IDs.

Published tables use private slices/maps with query methods. Go does not enforce
deep immutability: constructors copy or take exclusive ownership of input slices,
and getters must not expose writable backing arrays. Builders may append and patch
private state, then freeze it once. They cannot mutate a published result afterward.

Start with copying small tables and sharing unchanged function bodies. Persistent
map libraries and cross-edit caching are not prerequisites. Pass-local caches,
worklists, union-find structures, and predecessor/use indexes may be mutable and
are not part of the published language model.

Keep byte spans derived from the AST's existing source offsets. An IR origin table
can preserve both a generic definition and its specialization/call site, or an
operator and its elaborated call. Do not rely on AST pretty-print output for
semantic identity. Retain source snapshots for diagnostics; never reread a changed
file to interpret an old span.

### Compiler-generated identities

Use typed IDs, not generated source identifiers, for intermediate artifacts.
Allocate each ID in the same owning table or function as its references; mark
compiler-generated entities with provenance, and keep them out of source-name
lookup. A language-defined generated declaration with an intentionally
source-visible name (such as a constructor) instead follows ordinary scope and
collision rules. Render temporary handles such as `?t3` and `%v8` in dumps, but
do not use those spellings as lookup keys or require users to reserve a prefix.

For a projection chain, the type term produced by one hop is an anonymous ID
that becomes the receiver of the next. Keep each source field selector and
access span, not a synthesized contract name. Use deterministic allocation in
source or pass order where IDs appear in dumps. Specialization reuse still keys
on the generic declaration and canonical concrete type arguments, not on any
printable name. If a backend needs an actual symbol, encode source and generated
identities in disjoint emitted namespaces and check the final encoded spellings
for collisions there, including explicitly named external symbols.

## 5. Semantic representation

### Scopes and binding versions

```go
type Scope struct {
    ID ScopeID
    Parent ScopeID
    Module ModuleID
    Kind ScopeKind              // Module, function, block, loop, etc.
    Entries []ScopeEntry         // Name, declaration, visibility/source position.
}

type Binding struct {
    ID BindingID
    Scope ScopeID
    Name string
    Previous BindingID          // Previous same-scope mutable version, if any.
    TypeSlot TypeVarID          // Shared constraint slot for mutable versions.
    Value ExprID
    Mutable bool
    Origin OriginID
}
```

Each accepted local assignment creates a binding identity. Check permission
against the original declaration in this scope, independently of value type
and initializer syntax. Only a `mut` declaration permits replacement. Resolve
the right-hand side before installing a new binding, so `x = x + 1` reads the
old version. Check the right-hand side for independent errors even when
replacement is forbidden; keep the original binding available for later uses.
In an inner scope, the right-hand side can read an outer `x`, but the new
binding belongs to the inner scope. It never changes the parent's environment.

An immutable binding that denotes a reusable literal uses a literal template,
rather than forcing a runtime SSA value immediately. All versions of a mutable
binding share one type constraint slot even when their value identities differ.

Loop-carried values are explicit loop inputs/results, not exceptions permitting
inner assignment to outer state. Liveness diagnostics operate on source binding
versions before optimization; an optimizer removing a use must not manufacture a
new source-level "never used" error. The exact unused-binding exemptions remain
open, including exported values and deliberately discarded effects.

### Declarations and visibility

An exported type exposes all functions scoped to it through the imported type,
including `new`, `from_string`, and any other type-qualified function, without
separate function exports. Preserve the type's own visibility when resolving such
access. Ordinary free functions remain subject to their separate export rules;
exporting a type does not export them.

Desugar a type call such as `Foo(123)` to `Foo.new(123)` and resolve the
type-qualified `new` overloads. Any ordinary function may construct and return
`Foo`; its return type alone neither places it in `Foo`'s scope nor makes it a
candidate for that type call. Such a function follows its own name and visibility
rules and does not collide with `Foo.new` merely by returning `Foo`. Do not
introduce a special classification for functions that construct or return types.

#### Brackets: overload selectors versus type arguments

The parser shares an optional bracket list before `(` between `FunctionCall` and
`TypeConstructorCall`. The language assigns two roles:

- **Callable** (`foo`, `module.foo`, `Type.new`): brackets are overload selector
  prefixes (return-first, then formals in order) on calls, or generic binder
  declarations on function/type declarations—not type-argument lists on a bare type
  head.
- **Type head** (`TypeConstructorCall`): brackets are **type arguments** for
  generic instantiation when constructor arguments and context do not infer them
  (for example `empty[Int]()`). They do not select function overloads by
  return/formal types; library style (`lib/list.tup`) uses this form only for
  type parameters, not overload selectors.

`Type(args)` desugars to `Type.new` resolution; `Type.new[Selector](args)` is a
function call with overload brackets. Implementations must not treat
`TypeConstructorCall.ParameterTypes` as overload-prefix semantics in new language
rules merely because the AST field name matches function call brackets.

Collect function/type declarations independently of checking bodies. Proposed
block policy: functions/types are visible throughout their scope, ordinary values
only after initialization. This policy is not yet a settled language rule.

All files belonging to a module compile as one unit. Import and dependency cycles
among modules are disallowed; this does not decide cycles among initializers within
a module, or ownership/reference cycles.

A module's compile-time namespace contains private and public bindings, including
namespace-only types and contracts. Import and name selection operate on that
namespace (for example binding an exported overload set); that is distinct from
the public module value's per-concrete-callable fields. Initialization establishes
bindings, not necessarily physical slots; for a computed public export,
initialization establishes a public shadow binding whose physical representation
remains open. The public module value is a tuple-like runtime projection of all
exported runtime value-class members, including each exported concrete callable
even when calls elsewhere are direct or inlined. Private bindings and generic
declarations are not fields. Concrete specializations are compile-time products of
the originating module; whether they also appear as distinct public-module-value
fields remains open. An exported untyped numeric literal remains a reusable
compile-time template while its runtime projection materializes an `Int` field;
other exported untyped literals materialize as their corresponding runtime value
types, not as `Int`. Whether type-qualified functions accessible via an exported
type also become module-value fields remains open. Layout, field order, shadow
representation, physical storage versus logical availability, and materialization
timing remain open.

Provisionally allow forward references to module values. Record both initializer
dependencies and source order. A module name being resolvable does not imply its
value is initialized. An initializer dependency graph must distinguish creating a
closure from executing its body; a capture may still require an initialized value.

Intra-module initializer dependency cycles, cross-file order, and effectful
initialization scheduling are open, as are uninitialized reads.
Do not silently topologically reorder effectful initializers. Do not replace this
problem with uninitialized C globals. Publish the graph before choosing its policy.

### Semantic expressions and analysis state

Use closed, typed alternatives for expressions: literal template, binding use,
aggregate construction, member selection, call site, block, conditional, loop,
match, closure, and nonlocal exit. Preserve structured scopes and argument source
order while analysis is incomplete.

```go
type TypeState interface { typeState() }
// PendingType{Variable}, KnownType{Type}, GenericType{Term}, ErrorType{Diagnostic}

type Resolution interface { resolution() }
// PendingCall{Candidates, Constraints}, ResolvedCall{Plan}, InvalidCall{Diagnostic}

type AnalysisSnapshot struct {
    // Private indexed syntax/semantic tables shared with earlier snapshots.
    types       map[ExprID]TypeState
    resolutions map[ExprID]Resolution
    diagnostics []Diagnostic
}
```

Use separate wrapper types such as `IndexedProgram`, `AnalyzedProgram`, and
`CheckedProgram`, with private constructors and validated transitions. A checked
result cannot be obtained by setting a public boolean. The language server may
query candidate sets, definition links, inferred types, and diagnostics without
requiring successful C compilation.

### Recovery from invalid operands

Distinguish a diagnosed failure from pending inference and unsupported
lowering. Invalidity is an analysis fact, not a Tuppence `error` value, a
wildcard type, or a runtime operand. A failed initializer still introduces
its name and mutability. It does not license a lookup of an outer binding.

Propagate the failure only through facts that depend on it. If `b = a` fails
because `a` is undefined, `sub(b * b, b)` supplies no independent evidence
of an invalid multiplication or overload. Check sibling operands, however:
`sub(b * b, 10 / 0)` also has a zero divisor. A second assignment to an
immutable `b` remains invalid regardless of its unknown type. Do not infer
unused bindings from a failed analysis or publish a partial execution plan.

## 6. Types, literals, and constraints

Collect module and type-scoped constant candidates before installing tuple
fields or function signatures. A candidate is not proof of constancy. Reject
mutable, ambiguous and private cross-module references. Resolve aliases and
untyped integer expressions on demand. Reuse the body integer evaluator
with a definition-site lookup callback; do not execute user functions.
Memoize dependencies within one resolution, distinguishing active edges
from completed results. Each nested function sees an immutable prefix of
its enclosing bindings. Resolve each local initializer against its own prior
prefix and each module initializer in its defining module, with
generic binders taking precedence. Discard the source index after signature
construction. Preserve the use span for the slot and the initializer span
for the initializer; the two can differ in length and source file. A folded
magnitude and sign are not a literal spelling at the initializer span. Do
not replay them as source literals in checked native calls. Literal type
selection and constructor checks still belong to the default machinery.

An enum is a nominal type, not an alias for its integer representation.
Its ordered members own exact nonnegative integer values and definition
spans. Preserve the written owner (including an alias) and member when
binding an enum constant. Check the owner through ordinary type visibility
and select the member on that type, never by integer equality. A field or
formal default references the selected member in its declaration scope;
omission reuses the default ID. This is not a literal conversion or a
constructor call. Storage selection, reverse lookup by integer, iteration
and native execution are separate from this semantic representation.

### Type model

Represent primitive, nominal, anonymous tuple, array, callable, finite union,
universal union (`any`), and generic type terms explicitly. Keep unresolved
return and error inference outside sealed types. A contract is a
constraint object, not an existential runtime object with a method table.

```go
type Field struct {
    Name string                 // Empty for ordinal fields.
    LogicalSlot uint32
    Type TypeID
    Origin OriginID
}

type TupleSchemaID uint32
type DefaultID uint32

type TupleMember struct {
    Field Field
    Default DefaultID           // Invalid when required; expression plus environment.
    Mode MemberMode             // Ordinary or rest parameter where permitted.
}

type TupleSchema struct {
    Type TypeID                 // Logical tuple type after type resolution.
    Members []TupleMember       // Logical order, including names and defaults.
    Constructor DeclID          // Compiler-generated constructor.
    Origin OriginID
}

type CallableType struct {
    Parameters TupleSchemaID    // Formal parameter tuple, not just member types.
    Result TypeID
    Effect EffectKind           // Pure or Effectful.
}

type NominalType struct {
    Declaration DeclID
    HomeModule ModuleID
    Arguments []TypeID
    Shape TypeID
}
```

Intern anonymous structures and canonical union sets. Nominal identity is not
erased just because two declarations have equal layouts. Aliases refer to the
aliased identity. Recursive nominal types use declaration identities before their
shapes are complete; interning must not require infinitely unfolding them.

The current signature index also lowers direct local aliases in
plain function-body scopes already modeled for nested signatures. It collects
aliases before resolving their targets, so forward references work and a local
alias shadows an outer name in signatures and declaration selectors. These
aliases must ultimately target an existing nominal type. An unqualified foreign
target can be reached through the exact lexical prolog binding, including through
a chain of local aliases; the canonical foreign nominal must be exported in that
case. A qualified RHS such as `Local = other_module.RemoteType` resolves only
through the exact named import and an exported module-scope member of that
module, which may itself be an alias to a nominal. The snapshot retains the
qualifier and checks the RHS provenance and canonical identity. An inline RHS
`Local = import("other").RemoteType` instead records the decoded requested path
and resolved module identity and checks them against the same module resolver.
It introduces no module binding. Neither form exposes other members to
unqualified lookup. Local contracts, new local types, and aliases in unmodeled
body scopes are not lowered by this pass.

Module-level aliases support a single named import qualifier, such as
`ImportedType = lib.Count`, and plain inline assignments, such as
`ImportedType = import("lib").Count`. The exact member must be exported and
resolve to an existing nominal type (including through an exported alias).
Inline assignments can also name a declared tuple root, including the empty
tuple. Both forms reuse the canonical type identity and retain an explicit link
to the RHS reference. Inline assignments store the decoded path and resolved
module without creating a module binding or exposing other exports. Exported or
parameterized inline assignments are not lowered.

Before lowering signatures, the builder orders module type batches by their
dependencies on parsed exports. Batches with a module-import alias are atomic:
a failed dependency is diagnosed at its RHS without skipping the remaining
references. Batches with only unqualified references retain successful
resolutions alongside missing-type diagnostics. Cycles between batches and
unqualified dependencies within a batch with a module-import alias are not
supported.

Module-level selective imports such as `(Count, Local: Other) = import("lib")`
bind only the listed type names in the importing module's initial scope. `Local`
is the new name and `Other` is the export. Each binding retains the requested
path, resolved module, export spelling and declaration, and source span.
Nominal types, public aliases to them, and declared tuple roots (including the
empty tuple) keep their canonical type IDs. The local spelling makes a nominal
type's literal constructors visible unless shadowed. Type selections happen after
module type RHSs and before function signatures. Rejected lists cannot affect RHS
resolution. An unresolved RHS that names a validated selection receives an
explicit unsupported diagnostic; a list that would shadow an already resolved
RHS binding is rejected with the same diagnostic.

Function selections such as `(pick: take, drop) = import("lib")` bind each
name to its complete exported overload set after all module signature batches.
A concrete callable parameter may have a named or inline signature. Contextualize
bare function references after mapping labels and positions, so the expected
signature selects a declaration even when the reference is overloaded.
`CallExpr.Indirect` identifies an invocation through the enclosing function and
formal slot, not a direct overload. `ResolveParameterCall` checks that identity,
scope, signature and effects, then shares direct call argument planning. A
nested invocation retains its producer edge. This does not emit a runtime call.

A rest formal retains its element type and a distinct rest marker.
If one required callable follows it, reserve the final positional argument
or bind the callback by label. Never count the callable in the pack. Named
callable types keep their nominal identity; inline signatures carry effect,
parameter and result types. Contextual references retain the selected function
ID. Named and anonymous scalar specializations share the typed postfix
expression checker with array initializers.
Resolve names against block parameters before enclosing function parameters.
Retain the owner, literal constructors and operator declarations, and validate
again against the selected signature. Only a winning candidate publishes
new literal providers. This is not execution or general closure conversion.

Each positional element maps to the same formal in source order. Even an
empty pack appears in the completed call plan. Prefer fixed arity only among
applicable peers in the same location and tier, including type-owned `new`.

The binding records the canonical declarations; it creates neither new functions
nor new declaration scopes. The usual nearest-applicable-scope and overload-tier
rules apply, and generic requirements still resolve at the definition site. A
rename does not introduce the original spelling; neither form adds other exports
or a module qualifier. Each list is atomic. An export with an unsupported
signature retains its declaration but has no
callable signature in the snapshot. The signature pass does not lower private
locals in an exported body. Unsupported syntax diagnosed by body preflight
also makes just that export uncallable. Other functions still lower; selection
of the incomplete overload set rejects the whole list. A module import
qualifier that conflicts with an exported function is diagnosed and not
installed.

Lowercase selections can also name exported values, including alongside
functions in the same atomic list. A value selection references the exporter’s
original declaration through the local spelling without creating a consumer
declaration, binding, or storage. The first source-backed slice represents
single-name immutable exports initialized by an integer literal. The original
declaration retains the exact literal spelling and span plus parser-validated, representation-independent integer facts: its positive source sign, radix, and minimal big-endian magnitude bytes. These facts remain untyped and do not select runtime storage; contextual matching may later choose an integer, float, byte-array, or user-defined constructor.
The next narrow template slice admits an exported numeric-labeled tuple only when
its outer members are direct integer literals. It retains source-member order
separately from canonical logical slots, including an optional positional prefix,
plus exact explicit label spellings and member/literal provenance. It creates no
tuple type, schema, constructor, layout, expression, binding, or storage record.
Other export initializers are diagnosed and cannot be selected. After selection
lists publish, a non-generic module function, exported or private, with no body
statements can record a tail identifier or `return name` as a direct reference
to the original value declaration. Either form permits balanced grouping around
the identifier, but not other expressions. The reference retains the local spelling
and identifier span in the function's body scope. The body scope reads source
labels from its owning function, just as
named calls do. An unlabeled formal has only a positional slot and does not
shadow a name. The source-free snapshot checks this agreement, not the original
spelling of a replaced formal. These foreign templates require the owned
selective reference even when a named module import also resolves to their provider.
This does not lower the return itself, infer a type, instantiate a template, or
schedule module initialization. Type lists remain separate from lowercase lists
in this lowering.

### Tuple schemas and construction

Use the same tuple-definition and construction machinery for named types,
anonymous tuple literals, and function parameter tuples. A schema carries member
names, logical slots, types, default expressions, and constructor provenance.
During inference its member types may be type terms; the sketch above shows its
resolved form. Defaults retain their declaration environment and source origins.

Separate a tuple's structural type identity from its construction schema: two
schemas can produce the same structural value type while supplying different
defaults. This permits anonymous type interning without merging distinct default
behavior. For callable types implied by partial application, the remaining
defaults are part of type identity. Different defaults or none give distinct
types. General callable compatibility is a separate question. In particular,
calls through function references must have a defined way
to select defaults, not assume a directly named declaration is always available.

For named tuple types, source declaration order defines logical slots for ordinal
selection and iteration. Distinct named types retain distinct identities; matching
fields or layouts alone does not convert one named type to another. Existing rules
for cast functions continue to apply. Anonymous identifier-labeled tuples intern
together if and only if their ordered field names and types match; a different
order is a different type even when physical layouts happen to be compatible.
A compatible anonymous literal may instead be mapped in context to a named target:
identifier-labeled fields by name, positional and numeric-labeled fields by slot.
Record that adaptation explicitly rather than equating their type IDs.

These are intended semantics, not a claim of implemented grammar or lowering.
For tuple literals, numeric labels designate zero-based logical slots and must
produce a dense range from zero without duplicates. A positional prefix may be
followed by numeric labels; numeric and identifier labels cannot be mixed in a
literal. Semantic evaluation order is source order, even when labels are out of
order; optimizations preserve observable behavior. Map results to logical slots.
Unlike complete literals, updates may be sparse. This literal rule does not
prohibit mixing numeric and identifier selectors in calls or updates.

An anonymous tuple literal elaborates to a generated constructor for an interned
anonymous tuple type. Its metadata enumerates logical members just as for a named
tuple, supporting serialization and introspection. Compiler-generated parameter
and capture tuples use the same machinery; policy for exposing internal capture
names remains separate from preserving their metadata. Retain observable metadata
even if optimization eliminates the allocation or inlines the constructor.

Construction is a semantic operation, not a requirement for an out-of-line machine
call. Generated constructors may lower directly to `tuple.make`, constants, or
separate fields. A zero-argument call constructs the empty parameter tuple.
Constructor selection and actual user-defined constructor behavior must remain
explicit; only generated structural construction may be erased without examining
an arbitrary user-defined constructor body.

Union subset inclusion is distinct from equality and from conversion. A declared
result union may accept a subset; SSA edges may need explicit union injection to
make their block argument types equal. Named-versus-structural adaptation is also
distinct from numeric conversion and should appear in resolved call plans.

Keep the common type of identical normally completing branches. Otherwise
join their semantic member sets, flattening nested unions and removing
duplicates. Do not erase a union constraint because only one member remains.
Narrowing to a single member gives the branch binding the member type; this
is a proof at that use, not a global identity or conversion rule.
Include the implicit `Nil` member for a missing `else`, and keep
function-return values in the function's return analysis instead. Canonical set
membership must preserve distinct nominal identities and aliases' target
identities; source-order metadata is separate. Keep error placeholders open during
inference rather than treating `error` as a fabricated concrete member.

Resolve each producer's returned and propagated errors before dependent
specialization. Substitute the inferred set (possibly empty) into the declared
union and remove the placeholder, not the union. Reject an empty result;
only result-less `fx` permits no value. Never synthesize an error declaration.
No separate fallibility bit participates in callable identity. A singleton
union requires the same admission, widening, narrowing and exhaustiveness
rules as any other union. These are design requirements, not a claim that
conditional result or error inference is implemented.

For a runtime-valued conditional, default untyped numeric branch results using
their ordinary lexical `Int` or `Float` construction before joining their types;
do not propagate an enclosing call or function result type into those literals.
The conditional is not a reusable literal template. Explicit constructions in
the branches select another type. Typed-result conversion and the precise boundary
for folding and reuse of untyped constant expressions are separate work.

A fully resolved finite union or `any` is a valid static constraint in
executable SSA. The actual member supplies the runtime identity. Resolve `_`
and the return `error` placeholder before sealing the signature. Only the
inferred alternatives, not the placeholder, may enter executable SSA. Unbound
generic parameters and other pending inference variables are likewise excluded.

Internal primitives have reserved compiler/runtime identities. Standard types are
ordinary declarations. Numeric and string literal defaults are inserted source
spellings resolved lexically, not identities supplied by `BuiltinRoles`; any
remaining roles for other operations require separate design. Do not infer a
privileged declaration from a spelling.

### Literal handling

Preserve exact numeric syntax or an exact coefficient/exponent representation;
never parse every number through host `float64` before selecting a target. Keep
literal admissibility, precision/rounding policy, and constructor selection
separate. A literal such as `12.34e+500` must not overflow merely because the
compiler's implementation language uses a smaller built-in floating type.

For an immutable direct literal binding:

```text
x = 1
takes32(x)  -> instantiate literal 1 as Int32
takes64(x)  -> instantiate literal 1 as Int64
```

The binding `x` above is therefore matched like the literal `1` written directly in
those call sites. This rule applies only while the binding remains an immutable,
direct literal template. A mutable binding, a function result, or a binding whose
concrete type has already been fixed is an ordinary known-typed value and cannot
silently change type at a later use.

A literal template begins as the superset of admissible storage types for its
category: integer and float templates may use the applicable signed, unsigned, or
floating storage types and an array of bytes, subject to range and representation
rules. If one non-generic function candidate remains applicable, resolve the
candidate's parameter through its type constructor for each admissible storage type
in the specified storage-type priority order. If multiple function candidates
remain, or a generic or `any` consumer does not determine a concrete type, insert
the default construction: `Int(literal)` for integers, `Float(literal)` for
floats and out-of-integer-range integers, and `String(literal)` for strings.
For example, `Foo = type(value: 0)` contextualizes its field default as `Int(0)`;
`0.0` and `"text"` correspond to `Float(0.0)` and `String("text")`.
Resolve the inserted spelling in the expression's lexical scope, including normal
shadowing and normal failure when the nearest binding is unusable. For an
immutable literal template, use the scope of each instantiation site, not the
original binding scope; retain that use-site provenance. Do not fall
back to a hidden core identity. Core aliases, when visible, may select suitable
platform types. The inserted and explicit `Type(literal)` forms both resolve
ordinary `Type.new` overloads and literal-to-storage applicability, including
user-defined constructors accepting byte arrays; preserve exact literal data until
that selection rather than forcing it through a machine-sized intermediate.

For a function result, independent instantiation does not apply. For a mutable
binding, every version must agree on one type. A uniquely determined concrete
consumer provides a constraint; a generic/`any` consumer selects the applicable
spelled default. No allocation is implied by binding a literal.

#### Migration from the current ID path

The current implementation stores `LiteralDefaults.Int`/`Float` type IDs and
`IntConstructor`/`FloatConstructor` function IDs, and uses those IDs in call
resolution and field-default collection. This is existing implementation, not
the target semantics; it does not establish ordinary storage-accepting
`Type.new` selection and must not be extended as a string-default mechanism.
Migrate incrementally: retain literal facts and expression-scope provenance;
resolve inserted spellings through ordinary lexical lookup; share ordinary
constructor and storage-applicability resolution with explicit construction; then
remove default type/constructor ID configuration and its validation, dumps, and
fixtures as each path is replaced. Resolved call plans may still record the
ordinary selected declaration/function ID as a result, not as a configured
default. The separate `Type.DefaultConstructor` association identifies a
generated field-mirroring constructor and is not the literal-default ID path;
preserve it and explicit/user-defined overloads. Test shadowing (including an
unusable nearer binding), missing names and suppressed prolog, aliases, explicit
versus inserted calls, and user-defined storage constructors at each boundary.

Untyped integer constant expressions using `+`, `-`, `*`, grouping, and unary
signs are evaluated exactly before representation selection. An immutable binding
to one is reusable at each use like a direct literal; preserve exact result facts
and use-site provenance. A typed operand instead requires ordinary lexical operator
resolution. Folding a resolved typed call is only valid if its behavior is preserved.
Other operators, floating constant arithmetic, and alias reuse need separate
rules. Runtime-valued conditionals are not constant templates. Division of two
untyped integer constants has an integer result; a floating-point operand
requests floating-point division. Untyped constant integer quotients round toward
zero; for a nonzero divisor, the remainder obeys `a = (a / b) * b + (a % b)`
over mathematical values. Do not infer these semantics from the compiler host language.
Untyped constant division or remainder by zero is a compile-time error; checked operations
are excluded from untyped constant folding. The intended core library's unchecked
division returns zero for a zero divisor and its checked division can return an
error, but typed operator behavior comes from the selected lexical overload;
replacement functions may behave differently. Do not enforce core library behavior
as an intrinsic compiler rule for typed calls.
Defaulting occurs at a solver boundary; do not silently replace that boundary with
unrestricted whole-function backward inference.

### Constraints and recursion

Use explicit constraints for equality, result-union inclusion, literal
admissibility, structural adaptation, callable compatibility, and required calls.
Candidate-local substitutions are speculative; rejecting a candidate must not
leave its inferred types in the shared snapshot.

Construct a dependency graph for signatures and inference variables. Process
acyclic dependencies directly and recursive components with a worklist. If a
recursive component cannot determine a result unambiguously, report the cycle and
an annotation location. An annotation on one function may suffice to resolve the
others. Do not infer an arbitrary union simply to terminate a cycle.

### Generic array arguments

For `[]t` and `[N]t`, first check the actual array kind and fixed length,
then match its element against the declaration-owned binder in the same
substitution as scalar arguments and explicit selectors. Check operation
requirements on that element. A successful match passes the original array
as an exact argument, not a cast. The `array_generic` dump shows provisional
candidate bindings, not an emitted specialization.

For a generic array literal, map arguments to formal slots before collecting
selectors and established types, including typed prefixes. Check remaining
literals independently with that context. A fixed pattern supplies the outer
length only. Trial types and constructors stay private until selection. For
an array result, resolve the declaration-owned element binder from the unique
non-deferred candidate. Reuse a matching concrete array ID; two signature
IDs with the same length, fixed flag and element ID require no cast.

### Declared array unions

`DeclaredArrayUnion` keeps the full signature distinct from the subset
returned by the body. `array_tail` records the actual final type, which can
itself be a union for a forwarding call. Validate each exit by membership,
not by requiring every declared alternative to occur. For literals, try each
shape in a private program and commit only the selected construction. A
losing alternative must not publish types, constructors or local bindings.

### Concrete constructor calls

Normalize `T(...)` to qualifier `T`, name `new` before checking arguments.
Only `CallExpr.Shorthand` records the source spelling. The call span includes
its arguments, so a nested call can identify its producer. Resolve against
ordinary type-owned `new` overloads, not other functions returning `T`.
Generated field constructors share that set with user declarations; generated
functions never own parsed bodies. A shorter full selector list is not a
duplicate of a longer signature with the same prefix.

A parsed integer-literal call argument retains its exact spelling, radix,
magnitude and source span in `CallArgument.IntegerLiteral`, alongside its
storage-applicability and negation facts. This remains an untyped literal
template; it does not assign runtime storage. A backend consuming parsed
syntax must match that template to the same argument node before emitting a
value.

This applies to concrete declared tuples and storage wrappers. Generic type
applications retain their distinct type-argument and specialization step.

### Array arguments to declared constructors

For a concrete tuple such as `Bag = type(items: []Small)`, both `Bag([])`
and `Bag.new([])` use the array parameter of the visible `new` candidate.
Map named arguments before checking the initializer.
Resolve the completed call through the ordinary constructor overload set
before publishing the candidate's operands. A computed binding has one
producer even when used through both spellings; a literal template can be
adapted independently by different constructors.

### Guarded array returns

Keep the ordered truth-test tree and the guard and value spans. On a
nested single-arm path with immutable bindings, `ArrayGuard.Blocks` pairs
one block with each path test. Test the outer condition, evaluate its
bindings if taken, then test the next condition. Do not hoist bindings or
wait for all tests to pass. Resolve each RHS before introducing its name;
aliases retain their source even when an inner block shadows that name.
Sibling guards and the fallback see the original environment.

`ArrayGuard` carries one
initializer, earlier local version, formal or completed call. A guard uses
only bindings visible at that statement. Its initializer or call is on the
taken path, not an unconditional initializer. The call table remains a list
of semantic sites, not an execution schedule. Declared array results supply
literal context. For inferred results, check each exit independently. Join
whole array shapes by element identity, fixed flag and length. Keep an
array with union elements intact. Deduplicate equivalent shapes and compare
alternative sets without regard to order. A single shape stays an array.

For multiple shapes `array_tail` preserves the normal exit type while
`Function.Result` names the union. Validate each initializer, reference or
call against its own exit type and validate the complete set against the
union. A signature probe keeps the fallback private until it has checked
the guards, so an earlier caller cannot accidentally select one alternative.
General conditions and runtime cleanup remain open.

### Direct array call returns

`return_call=ID@offset` links a final call (with or without `return`) to
its function. It is distinct from a constructor `BodyCall` and a named
`return_local`. Check the outer call's exact span and scope, and reject a
producer already consumed by a parent. Publish inferred results immediately.
Before recording calls, collect installed bodies with their lexical scopes.
Probe non-generic bodies whose results are pending. Each successful probe
publishes only an array result type and any structural types it depends on.
Retry pending bodies only while another signature resolves. This permits
`keep(make_list())` and `xs = make_list()` before `make_list` is defined.
The source-order walk alone records calls, constructors, locals, transfers
and diagnostics. Retry any remaining direct return edges after collection.
Neither pass infers unanchored cycles.

### Nested array calls

Visit arguments before their consumer. For a uniquely resolved concrete call
that returns an array or consumes array evidence, `CallArgument.FromCall`
identifies its already recorded result. Keep the child’s construction or local
reference on the child alone. Equal source text at two different positions
means two calls. Validate a preceding, single-use child in the same scope,
contained in the parent, in argument order, with its actual result type.
This does not use an outer formal to guess an ambiguous inner overload.

An immutable local initialized by an array call records `ArrayLocal.Producer`
and `CallSite` instead of construction evidence. After the postorder call walk
resolves the initializer, bind the result by its source offset. Consumers and
aliases reuse the local, not the producer expression. Validate the exact site,
owner scope and result type. Resolve declared or inferred local returns after
this walk; do not manufacture a second `ArrayInit` for the return.

Mutable call results use the same producer representation. Defer dependent
bindings until calls have been checked. In `values = transform(values)`, the
argument references the previous initializer. Only after checking the new
result against the original array type does the name refer to the new call.
Saved aliases keep the prior identity. Merge transfers from the declaration
and call passes by source position, not by the pass that discovered them.

### Computed array constraints across calls

For straight-line concrete calls, identify a computed local by function and
initializer offset, not the spelling of an alias or the text of the expression.
Probe calls with their visible bindings on a disposable snapshot. Revisit
ambiguous sites while a pass adds at least one binding. Only determined shapes
constrain the source-order pass; an unresolved use cannot be resolved by
prematurely defaulting an inferred result. Publish calls and constructors only
in the ordinary pass, keeping one initializer per binding. When concrete propagation
stalls, retain each viable overload as a row mapping computed bindings to
array shapes. Group calls sharing bindings and discard a row if another call
has no compatible row across all shared arguments. Repeat only while rows
are removed. Publish only shapes on which the surviving rows agree. An empty
set yields a conflict, not a fallback to a default or a less visible candidate.
This is pairwise consistency, not exhaustive search over cyclic constraints.

### Checked straight-line bodies

`Function.StraightLine` is an optional `*CheckedBody`, not an index into a
global schedule. `collectBodyCalls` visits statements and then the terminal
expression, observing each initializer before introducing its binding.
`publishCheckedBodies` uses the recorded call's `ExprID`, the overload pass's
selection and `ResolveCallPlan`. `CallTable` also contains unrelated calls;
neither row order nor source containment establishes execution order.

- **Absent:** this analysis did not attempt an eligible body or withheld it
  after an error. Recorded calls can survive independently.
- **Unsupported:** an attempted entry or eligible non-entry direct-call body
  retains an `Unsupported` span locating rejection;
  `UnsupportedCall`, when present, is diagnostic only. Operations are cleared
  and `Result` is zero. `-t` can succeed without an executable entry.
- **Complete:** `Owner` and `Scope` identify the ordered operations. Positions
  are one-based; `CheckedBody.Result` points to the terminal operation, while
  `BodyOperation.Result` is a type ID. A terminal `BareReturn` in a no-result
  `fx` entry instead leaves `Result` zero. All operations are then prefix
  operations subject to the usual checks. Entry eligibility is a separate check.

An immutable integer definition keeps its name, definition span, RHS origin
and exact signed template. Each `BodyUse` keeps its own origin and links to
an earlier definition or a formal position (neither for an inline integer).
Instantiation does not allocate a C local or a module binding version. Calls
retain source-ordered arguments, formal mapping, adaptations, selected function,
result and effect. Check pure callers against selected effects before looking
for unused bindings or discarded pure statements. A terminal result is used;
an unused assignment of an effectful result is still an unused binding.
For straight-line I64-backed scalar calls, a computed local refers to its
producer, not a reusable literal. Nested arguments keep the child call ID
(`FromCall`) and the use links to its earlier anonymous operation. Visit
children in written order before the parent, then map values to formal slots.
Repeated effects remain distinct; pure-call sharing is deferred.

Snapshot validation checks ownership, order, links, origins and plan agreement.
The CLI uses `compiler.Compile` to load and check once, then lowers complete
checked bodies to verified single-block SSA. Public `LowerExecutable` also
checks caller-owned graphs against a fresh parse and check before using AST
positions. `cgen.EmitSSA` sequences direct calls, checking status before
using each data result. See [executable values](EXECUTABLE_VALUES.md).

The earlier `LowerPrimaryMain` API checks the entry contract, source digest and AST correspondence
and requires the selected prolog output intrinsic and an I64-compatible operand.
It translates the checked calls to `MainStep`s; the AST is not the schedule.
`cgen.EmitPrimaryMain` consumes those steps with early failure and final flush.
Array locals, guards, `ScalarStatement` and cleanup retain their own planning.
See the [stage matrix](BODY_FOUNDATION.md#milestone-4--switch-the-backend-boundary-and-prove-composition).

### Switch expressions and checked regions

The switch owns dispatch, not a second expression language. `CheckedSwitch`
records a subject, ordered cases, an optional fallback and the result type.
`CheckedRegion` holds ordinary body operations or a nested selection. In
`switch bump(base) { 2, 8 { bump(x) } else { x - 1 } }` both calls and the
subtraction use the same result collection and operation lowering as an
ordinary function body. Definition numbers are local to a region. A rejected
selection must not publish a prefix of the calls or a partial executable body.

For the current integer subset, lower the subject once, compare its value to
each reached key using the selected equality and truth operations, and route
all matches in a list to one body. Only the selected body runs. Its value
flows to the same kind of typed join used by a value-producing `if`. A generic
instance supplies concrete formal types, not a different dispatch algorithm.
Optimizations must preserve the selected operations, their observable effects
and the order of overlapping matches.

`tup.ebnf` permits more than this executable subset. `match_condition` also
admits non-integer constants, ranges, type and structured matches; a case
uses a function block, not just a value. Extend pattern checks with their
binding environments before checking those bodies, including the switch's
shadowable `it`. Keep exhaustiveness separate from dispatch: `else` is
optional syntax, but this path requires it for `Int`. While error inference is pending,
do not claim coverage from the errors seen so far. Once complete, no placeholder
remains. For a list of types (`Int, Float`), infer the case parameter from
reachable members of the list before checking the body. This is the target
rule, not a claim of general case-parameter support in this integer path. Mixed result types, case
parameters, statements and nonlocal transfers still need shared block support.
Only normally completing paths should supply a value to a join.

**Type-case diagnostics (target policy).** Use the same coverage calculation
for narrowing, reachability and exhaustiveness. Retain the source span of each
written alternative until diagnostics are produced. Test each against the
possibilities on entry to the case, then combine the matches for the binding.
Do not treat a named union's individual members as written alternatives.

- If the entire case is provably unreachable, issue one error on its condition,
  not a warning per alternative. Do not invent a parameter type and cascade
  errors from uses of that parameter. Preserve independent diagnostics.
- Otherwise warn only on a written alternative with no possible match. Point
  to the alternative and explain whether the subject excludes it or an earlier
  case covered it. Show the inferred binding type when useful. Partial overlap
  of a named union is silent. Warnings must not block lowering or execution.
- Accept a redundant `else` silently. For a required but incomplete switch,
  name remaining finite alternatives; suggest `else` for an unbounded remainder.
  Unknown or failed inference is not proof of unreachability or exhaustiveness.

Reserve errors for correctness and definite mistakes, warnings for probable
mistakes, and editor hints for optional simplifications. An editor may present
an advisory as a hint with a suggested edit; do not report the same finding
again as a separate hint. Discard coverage scratch after analysis. See the
[language examples](SPECIFICATION.md#reachability-and-diagnostics).

## 7. Call resolution and generic elaboration

```go
type CallSite struct {
    Origin OriginID
    Form CallForm               // Ordinary, UFCS, operator, constructor, indirect.
    Name string
    LexicalScope ScopeID
    Receiver ExprID             // Present only for receiver-based forms.
    Selectors []TypeTerm
    Arguments TupleLiteralPlan  // Shared literal syntax model: labels, spread, order.
    ExpectedResult TypeState
}

type CallPlan struct {
    Target Callee               // Direct, specialized, indirect, or dispatch plan.
    Arguments TupleConstructionPlan // Construct the target's formal parameter tuple.
    Result TypeID
    Effect EffectKind
    Evidence []RequirementEvidence
}
```

`TupleConstructionPlan` identifies its schema/constructor and maps source arguments
to logical members while preserving source evaluation order. Its member plans have alternatives for supplied value, instantiated literal,
default expression, rest packing, structural adaptation, and a cast-function call when a suitable existing cast is in scope. The compiler
may insert that call, but candidate discovery must not invent a cast function. Literal storage-type
constructors are tried in the specified priority order. This does not permit
arbitrary implicit numeric conversions.

Proposed resolution algorithm:

1. Identify the call form and candidate location groups. UFCS starts with the
   concrete receiver's home module, followed by the declaration's lexical scopes.
   Unqualified calls and overloaded operators use lexical scopes, without a
   receiver-module search. Explicit qualification restricts discovery.
2. Within one location, check arity, labels, selectors, literal/storage-type
   constraints, generic substitutions, contract requirements, and cast-function
   availability. A known concrete argument matches an exact parameter when its
   type is already equal. It may also use an existing suitable cast function, but
   that cast is an inserted call rather than an exact match.
3. Apply exact/concrete, generic-specialization, then `any` priority only within
   the same lookup location. An applicable inner generic therefore wins over
   an outer concrete overload. An immutable literal template is eligible for
   contextual storage-type instantiation in the
   exact tier. If one non-generic candidate remains, try its type constructor over
   the admissible storage types in priority order. If multiple candidates remain,
   insert the applicable lexically resolved default construction described above,
   and then consider existing cast functions. An overload set permits fallback
   only when no candidate is applicable. Parameters and value aliases stop lexical
   lookup even if the call is invalid. Ambiguity in a preferred location is a diagnostic,
   not a reason to fall back.
4. Select argument adaptations, type constructors, cast-function calls, and defaults
   only after choosing a viable candidate. The compiler may insert a call to an
   existing suitable cast function, but must not synthesize the function itself.
   Keep source evaluation order separate from formal parameter packaging.
5. For finite union arguments, construct an exhaustive dispatch plan if necessary.
   Resolve each concrete combination in its appropriate environment, and form the
   result union. Avoid duplicating evaluation of arguments before dispatch.

Open ranking details: union-accepting parameters,
structural adaptations, default/rest preferences, and mixed-specificity signatures
such as `f(Int, any)` versus `f(any, Int)`. Do not rank these by declaration order.
Ordinary-scope hiding by a same-name but inapplicable declaration also needs final
confirmation. Type-qualified members and callable-valued fields need an explicit
precedence relative to UFCS.

A base name has at most one generic declaration per declaring scope. This is
checked at declaration time, independently of applicability or specialization.
Non-generic overloads of that name still participate in the normal candidate tiers.

Multiple finite union arguments may yield a Cartesian product of cases. A compiler
limit must produce a useful diagnostic or retain a correct compact dispatch tree;
it must not silently change overload choice. `any` never becomes finite merely because the
current executable contains finitely many types. Its dispatch needs an applicable
fallback or explicit narrowing with `else`. An inferred error set, by contrast,
is determined by the function's return paths, not by the set of error declarations
in the program. A match on `error` tests the actual member's error classification.

Return selectors disambiguate calls whose inputs are insufficient. Whether an
expected result without an explicit selector can select such an overload remains
open. Store expected-result information without making it a hidden ranking rule.

### Generic requirements and specialization

In `m, q = (0, n)` with `n: Int`, `a(m)` requires `new = fn(0) a` and
`a(q)` requires `new = fn(Int) a`. Neither bound covers the other. Preserve
each immutable operand through aliases and destructuring before checking
the consuming call. A loop initializer instead establishes the types that
every iteration must reproduce; its starting literal is not a constant
substitute for the loop variable. `TestConstructorBodyOrdinalBindings`
checks both constructor spellings under inferred and explicit bounds.

`TestGenericConstructionBound` executes two literal requirements under
a composed bound for `Int`/I64. The checked `format_int` body now uses
`a(0)`; that check does not execute the formatter's loops or produce a string.

Represent each explicitly declared contract member and each operation required
by a generic body (for example, `a + b`) as a compile-time requirement with type
terms and a definition-site origin. An explicit contract in a signature
constrains a type parameter rather than introducing an existential runtime
type. For `double`, the implicit addition requirement and the explicit
`Addable` form both require `add(T, T) -> T` for the selected concrete `T`.

Validate written member prefixes in their declaring scope before composing
contracts. The enclosing binder is already in scope: its use occupies a
selector slot just like any other type reference. Compare the result first,
then inputs. Keep declaration identity separate from the full operation
requirement and from its selected provider. Preserve both literal requirements
when one provider satisfies them; do not reject an inherited diamond as a
duplicate local declaration.

Retain exact untyped integer inputs alongside type terms, with source evidence
for diagnostics. Use the same requirement representation for inferred calls
and declared members; compare integers by mathematical value, not spelling,
storage choice or source span. Constructor requirements identify the type
owner. Substitute that owner and use ordinary constructor applicability, not
unqualified function lookup. A result can be the only use of the binder.

Infer operation requirements from the function calls that overloadable
operators lower to. For example, lower `v + v` to a call to `add` before
inferring its required signature, and retain the original expression span.
Separately, collect the tuple fields accessed through generic parameters as
field-projection requirements, retaining the receiver type term, field selector,
projected type term, and access span. A projection is not a function call, and
unused fields do not become requirements.

Keep one effective contract per constrained top-level generic binder, keyed by
its declaration-local identity. For an unbounded binder, group the inferred
operation and field requirements into that contract. For an explicitly bounded
binder, keep the declared contract as the effective contract and use inferred
body requirements to check coverage, not to widen the bound. Reject uncovered
uses at their spans in the generic definition, independently of call lookup.
Retain the individual origins and the links between
projection hops. An operation involving several binders retains the same
requirement identity wherever it is referenced. A nested field constraint belongs
under the field, not in another top-level contract for its receiver. Tooling can
render the effective contract in source-like form; naming implied contracts is
a presentation decision and is deferred. No generated name participates in
lookup or contract identity.

Match arguments to bind the signature's type parameters, then substitute those
types into the requirements and check them as part of candidate applicability,
**before specialization**. Resolve the required operations using the generic's
captured lexical environment and applicable receiver-module priority. Never use
the caller's local overloads as implicit dictionary entries. Keep rejected
requirements with their origins so that, if no candidate applies, the primary
diagnostic points to the call and related locations point to the unmet
requirements. Preserve successful resolutions for the selected candidate so
specialization can use the same declarations rather than making new choices.
A concrete field projection can fill an otherwise unbound result parameter in
the candidate's ordered substitution. Keep unresolved argument matching
separate from the presence of unbound slots: filling the result slot does not,
for example, resolve a literal argument. Discard substitutions alongside the
candidate when lexical or tier selection drops it.

A specialization key is `(generic declaration, canonical type arguments)`;
compile-time value arguments can be added if the language adopts them. Insert an
in-progress entry before processing a recursive specialization. Diagnose unbounded
specialization growth rather than hanging the compiler. Concrete runtime code has
no generic parameters or contract dispatch tables. Monomorphization occurs at
compile time in the generic declaration's originating module; there are no runtime
generic function values. Source-level resolution may still pick an unambiguous
overload or specialization without written selectors; concrete runtime identity,
when a specific overload or specialization must be named distinctly, uses swizzled
names that incorporate selectors. Exact encoding, collision handling, specialization
emission and deduplication, and whether specializations appear as public module-value
fields remain open; the semantic key does not prescribe emitted symbol spelling.

Explicit conformance annotation versus structural satisfaction, overlapping
contract requirements, and contract composition remain open. Evidence objects
should retain the chosen declarations and field projections for diagnostics.

### Defaults, partial application, and closures

Default expressions belong to the declaration's environment and execute per full
call when omitted. Their precise order and effect restrictions remain open.
Ordinary invocation constructs the formal parameter tuple, supplying default
values for omitted members through the generated constructor's construction plan.
Named and positional arguments, spreading, structural adaptation, and rest packing
use the shared tuple construction rules; function-specific rest constraints are
validated on the formal schema.

`foo(1, *)` produces a callable even if the remaining parameter has a default;
partial application must not eagerly fill that parameter. Evaluation of supplied
arguments occurs once when constructing the partial application, provisionally;
remaining defaults are deferred to completion of the call. Their precise ordering
and interaction with subsequent partial applications still need specification.

Propose a `PartialApplicationPlan` containing the original callee, a generated
supplied-value tuple schema, a remaining-parameter schema, and a mapping from both
sets of logical slots into the original parameter tuple. The remaining schema
preserves unfilled members' names, types, and defaults in their original environment.
The resulting callable accepts that remaining tuple. Its generated body combines
captured values with newly supplied/defaulted values to construct the original
argument tuple exactly once before invocation.

For `foo = fn(a: Int, b: Int = 2) ...` (schematic default notation), partial
application of `a` produces a captured tuple `(a: Int)` and a remaining schema
`(b: Int = 2)`. The latter retains a default; it does not fill `b` at partial
application time. This notation illustrates schemas, not a proposed syntax change.
Repeated partial application composes the slot mappings. Derive and reuse
equivalent remaining callable types on demand, preserving the bound defaults,
result and effect. Share generated code only when mappings, target handling and
capture layouts permit. Captured argument values belong to the instance, not
the type. Neither tuple necessarily requires a heap allocation.

Normalize a trailing callable argument to an anonymous generic function at
its lexical definition site. Give it its own identity, parameter scope and
return target. Use the ordinary generic function machinery to check its body
and specialize it against the expected callable signature. Only the capture
environment varies with the captured values. For single scalar expressions the same
`ScalarSpecialization` now checks named generic references and trailing
blocks. It uses ordinary generic argument binding and operation checks.
A named reference records its definition; an anonymous one records its owner
and brace span. Temporary generic terms do not enter user lookup. Parameter
captures refer to the enclosing signature. For scalar local captures, retain the enclosing
assignment history needed to identify the version visible at formation. The
owner and defining name span identify an existing value, not an instruction
to re-evaluate it. Resolve an assignment RHS before publishing its new name.

The same ordered body plan handles immutable single-name bindings and
one-arm guards with direct returns in both forms. Check the condition in
the current scope; only the taken arm gets its tested value as `it`. Check
that return and the normal tail against the specialization result, not the
caller's result. Runtime truth dispatch for unions, nested closure calls,
effectful blocks and runtime context construction remain separate work.
Do not normalize every parser `FunctionBlock` this way. In particular, `for`
bodies retain loop-carried control flow and inherit the current return target.

Bind `it` for every trailing closure, before applying any explicit binder
pattern. Use each candidate's callable parameter schema, not the outer call's
argument list or the number of names in the pattern. Bind the sole value for
one parameter or the logical parameter tuple otherwise. Shallow destructuring,
renaming and ignored fields leave that value intact. Keep one tuple-valued
parameter distinct from multiple parameters even when the same projections
are valid. Do not infer arity by
counting projections or allocate a tuple solely to bind `it`. Apply normal
lexical shadowing before collecting captures.

Closures explicitly list captured value identities. Early SSA may retain
`closure.make` and `call.indirect`; closure conversion later creates a generated
environment tuple plus code reference. Every function reference carries a context
field, including references to noncapturing functions; a hidden context parameter is
passed only when the referenced function's invocation requires it. Empty context
representation and ownership/lifetime remain open. A captured `fx` callable is data
until invoked. Prefer shared capture and conversion machinery for closures and
partial applications where practical. One or more context records may be
flattened, stack-allocated or eliminated if escape and lifetime rules permit.

### Compile-time elaboration

`inline for`, type-dependent tuple expansion, `typeof`, and meta expressions need
an explicit boundary between compile-time facts and runtime computations. Expand
an inline tuple loop using logical member order after the tuple shape is known;
the member values themselves may still require runtime evaluation. Generic bodies
may defer this expansion until specialization.

Fold `typeof` when static information determines the answer; otherwise lower it
to the actual member tag and runtime metadata as appropriate. A union descriptor
is never the payload tag. A named union pattern tests membership, not equality
with a union descriptor. See [the representation rules](REPRESENTATIONS.md).

For value admission, recursively compare the sets of possible members on
both sides of a union boundary. For identity, retain named unions as declared.
In particular, a compatible union argument can require `AdaptUnion` even if
the two member sets coincide. Within the same concrete overload tier prefer
an exact match over such an adaptation; never use coverage to unify repeated
generic binders or merge specializations.

Meta file/environment inputs must be recorded as compilation dependencies and
their evaluated results frozen in the snapshot. Their evaluation policy and any
compile-time interpreter are separate decisions. Unsupported meta operations must
produce diagnostics before SSA lowering rather than become opaque runtime calls.

## 8. Typed SSA

### Union lowering boundary

[Union lowering](UNION_LOWERING.md) applies the same checked operations to
ordinary unions, nilability and fallibility. The type checker classifies
immediate tuple fields after resolution and substitution, without recursively
opening nominal wrappers. Reject mixed raw and ordinary fields before
publishing a type product. This is a target rule, not a claim that the
current front end accepts every homogeneous representation tuple.

Keep semantic function lookup separate from compiler-private storage
helpers. Derive neither Tuppence functions for internal descriptors nor
memberwise behavior from their bits. Future display derivation needs its own
lookup, contract and privacy rules. Format-specific codecs require explicit
opt-in. Neither is a prerequisite for entry or propagation.

### Process entry

Check the closed result of `main` against the prolog success identities before
lowering. Do not infer permission from the one alternative a particular body
produces. The runtime is the caller: preserve an integer, map `Nil` or no
result to zero, and use a silent `else` returning one for errors. The C
emitter receives a process status, not a list of application error types.

For a straight-line producer with a statically known alternative, keep the
member identity during lowering and use an integer SSA carrier for its payload
(zero when erased). Never test that carrier as a tag. Evaluate constructor
arguments and calls normally. A statement `try` on an error ends that path;
check the remaining operations without emitting them into the returning block.
This optimization only covers results observed for propagation, status or
discard. Runtime-dependent alternatives and consumers of error payloads need
general tagged-union lowering; reject unsupported bodies rather than guessing.

This is the **current bridge**, not a second permanent calling convention.
At M5 express entry as a caller of the ordinary semantic function, with a
success partition and a silent error edge. At M6 replace `activeMember`,
`projectReturn`, the per-function `members` map and `escaped` shortcut,
including suffix suppression via a copied block. After cutover, known tags
fold by ordinary control-flow simplification. Keep the legacy output-only
API's contract separate.


Proposed convention: use block parameters instead of separate phi instructions.
Every incoming edge supplies arguments for the destination block's parameters.
This makes joins, loop-carried values, and ownership transfers visible on edges.

```go
type ValueID uint32             // Function-local.
type BlockID uint32

type SSAValue struct {
    ID ValueID
    Type TypeID
    Origin OriginID
}

type Instruction interface { instruction() }
// Const, Call, IndirectCall, TupleMake, FieldGet, TupleUpdate,
// ArrayMake, ArrayGet, ArrayUpdate, UnionInject, UnionTag, UnionProject,
// ClosureMake, PrimitiveOp, ... each with typed fields.

type Terminator interface { terminator() }
// Jump{Target, Args}, Branch{Condition, Then, Else},
// Switch{Tag, Cases, Default}, Return{Value, Effect}, Unreachable{Reason}.

type BasicBlock struct {
    ID BlockID
    Parameters []SSAValue
    Instructions []Instruction
    Terminator Terminator
    Origin OriginID
}

type Function struct {
    ID FunctionID
    Declaration DeclID
    HomeModule ModuleID
    Signature TypeID
    Entry BlockID
    Blocks []BasicBlock
}
```

Representative concrete instruction alternatives:

```go
type FieldGet struct {
    Result SSAValue
    Aggregate ValueID
    LogicalSlot uint32
}

type TupleUpdate struct {
    Result SSAValue             // Same tuple type and schema as the receiver.
    Aggregate ValueID
    Replacements []FieldReplacement
}

type FieldReplacement struct {
    LogicalSlot uint32
    Value ValueID
    Origin OriginID
}

type UnionInject struct {
    Result SSAValue             // A resolved union type.
    Member ValueID              // A value of one accepted member type.
}

type DirectCall struct {
    Result SSAValue
    Target FunctionID
    Arguments ValueID           // One constructed semantic parameter tuple.
    EffectIn, EffectOut ValueID // Both invalid for pure calls.
}
```

Effect tokens have an internal IR-only type distinct from source/runtime types.
A stronger Go API could split pure/effectful call alternatives to remove invalid
token combinations; either way, verification enforces the distinction.
Indirect calls use the same tuple convention. Function entry initially receives
the parameter tuple and projects logical members for bindings. Block parameters
remain compiler control-flow arguments, not source formal-parameter schemas.
Scalar replacement may split the tuple later while preserving its semantic type
and metadata. The textual SSA examples below abbreviate tuple construction and
projection for readability.

Prefer concrete instruction alternatives over a universal opcode record with many
optional fields. Each instruction exposes defined values and operands through
shared query helpers. Derived use/predecessor indexes belong to analyses, avoiding
two competing sources of truth in the published graph.

Values denote logical language values. They are not automatically registers,
heap objects, stack slots, or owned references. A tuple is initially one logical
value even if later split into fields. Field IDs/slots are logical; byte offsets
appear only during storage lowering.

Resolve named and decimal selectors against the same tuple schema for reads
and updates. Check slot existence, replacement type and duplicate resolved
slots, retaining the selector origin for diagnostics. For a generic tuple,
discharge shape-dependent checks once the shape is known. Lower the receiver
once and evaluate replacements in source order before emitting one
`TupleUpdate`. For `p.(0: p.1, 1: p.0)`, both projections read the original
SSA value. Logical slot numbers survive specialization and field reordering
in the backend. Preserve field labels in the schema.

### Example: rebinding through a block result

```tuppence
x = mut seed()
x = if condition() { replacement() } else { x }
consume(x)
```

Assuming pure calls and a common concrete result type `T`:

```text
entry:
  %x0 : T = call seed()
  %c : Bool = call condition()
  branch %c, yes(), no()
yes:
  %y : T = call replacement()
  jump join(%y)
no:
  jump join(%x0)
join(%x1 : T):
  %r = call consume(%x1)
  return %r
```

No inner assignment updates `%x0`. `%x1` is the new same-scope binding's value.
The branch edge explicitly conveys which value becomes the block result.

Loops similarly have header parameters for accumulators, backedges carrying the
next values, and exit parameters for results. `break`, `continue`, `return`, and
their `try` variants become explicit edges. Their cleanup obligations must follow
the actual exited scopes. Short-circuit operators and pattern guards remain control
flow; they are not eager calls evaluating both branches.

### Effects

Propose a compiler-only SSA effect token. Every effectful call consumes the current
token and produces its successor; branch joins merge tokens through block
parameters. The token is not a Tuppence value or an emitted C argument.

```text
%e1, %a = call.fx read(%e0, path)
%b = call.fn transform(%a)
%e2, %unit = call.fx write(%e1, %b)
return %unit, %e2
```

Foreign operations and effectful resource cleanup participate in this ordering.
Pure instructions have ordinary data dependencies. Declaring an effectful foreign
operation pure is a promise to the optimizer: hidden effects are not protected
against CSE or reordering.

Purity alone is not a complete rule for speculation: nontermination and eventual
panic semantics still need a decision. Proposed conservative initial optimizer:
do not hoist a possibly diverging/panicking call onto a path that did not execute
it. Ordinary error union values are results, not implicit exceptional control flow.

## 9. Pass operations and verification

Suggested operations (names are illustrative):

| Operation | Result |
| --- | --- |
| `Index(astModules, sources)` | Indexed semantic snapshot and collection diagnostics. |
| `Analyze(indexed, context)` | Resolutions, constraints, inferred requirements, diagnostics; literal default names resolve in expression scope, not through configured identities. |
| `Check(analyzed, roots)` | Checked reachable program, or diagnostics preventing lowering. |
| `Specialize(checked, roots)` | Concrete reachable functions and types. |
| `LowerSSA(monomorphic)` | Typed blocks, values, calls, and effects. |
| `VerifySemantic` / `VerifySSA` | Structured invariant failures with origin information. |
| `RewriteFunction(fn, replacements)` | New immutable function plus ID/provenance mapping. |
| `OptimizeValues(ssa)` | New SSA program; invalidated analyses are recomputed. |
| `PlanStorage(ssa, target)` | Escape/ownership summaries and representation descriptors. |
| `LowerOwnershipAndStorage(plan)` | Explicit transfers, cleanup, layouts, and ABI operations. |
| `VerifyStorage(program)` | Valid entry conventions, ownership on every edge, and evidence for each write that reuses storage. |
| `EmitC(storageProgram)` | C source and runtime type metadata. |

`RewriteFunction` must update operands, edge arguments, and origins consistently;
it cannot merely replace one table entry while leaving dangling references.
Effect rewrites and ownership rewrites need their own legality checks.

Builder operations should be small and explicit: `NewBlock(parameterTypes)`,
`Emit(block, instruction)`, `SetTerminator(block, terminator)`, and `Freeze()`.
Reserve IDs for forward edges without publishing half-built blocks. `Freeze`
rejects missing terminators, unresolved reservations, and invalid graph references.
Read-only operations include `Definition(value)`, `Operands(instruction)`,
`Successors(block)`, `TypeOf(value)`, and `OriginOf(entity)`. Dominance, liveness,
and use lists are computed analyses, cached only for the matching immutable body.

Verify SSA at construction and after transforming passes in tests/debug builds:

- Unique definitions, correct function ownership, dominance, and valid targets.
- Correct instruction types and call signatures; no pending types or candidates.
- Edge argument arity/types agree with block parameters; all blocks terminate.
- A union projection is justified by a matching discriminant path or static proof.
- Effects form valid per-path chains and cannot be silently dropped or duplicated.
- Pure functions do not invoke effectful operations.
- Source provenance exists for diagnostics, including synthesized operations.

### From value SSA to verified storage

Compile each entry point with a fixed mode per logical parameter and an owned
result. Record these modes in the storage plan alongside the physical ABI.
Source overload resolution, function types and value SSA use the semantic tuple
signature. Ordinary entries initially borrow their inputs. Update primitives
can consume the aggregate they update. An indirect call needs a convention
known at the call site and obeyed by every target, using adapters as needed.
Modes require no runtime flags.

After value optimization, compute liveness on CFG edges, including values
needed by surviving captures and owners that protect live borrows. For each
call, plan all argument occurrences together. Borrow from an owner that stays
valid through return. For a consumed slot, move an available owner on its
last use or share to deliver a new owner. A move transfers the cleanup duty
without changing the count. For example, with one owned buffer and two
consuming parameters, the last-use call lowers conceptually to:

```text
%second = share %x
%result = call f(move %x, move %second)
return move %result
```

Here `share` adds one strong reference. The callee receives two independent
owners of the same buffer. A stack tuple containing such references uses its
layout's field operations. A scalar with no managed fields needs no ARC code.

Verify the lowered graph before emission and after ARC rewrites:

- Track each owner from acquisition to a drop or transfer on every exit.
  A moved value cannot be read through the old owner. At a join each incoming
  edge supplies the obligations expected by the block. On a loop backedge
  check the same contract as on first entry.
- For each borrow, identify the owner protecting it and verify that it remains
  valid with the required contents through the last read. Promote escaping
  borrows to owners or transfer a suitable owner.
- For each write, require compatible writable storage and proof of exclusive
  access. A consumed parameter supplies an owner. A uniqueness check on its
  backing allocation, or a static proof, establishes whether it can be reused.
  On the shared path construct a fresh result. For a tuple update, secure the
  replacement operands before overwriting fields and discharge displaced owners.
- Preserve lifetime, uniqueness observations and ordered cleanup when removing
  ARC traffic. Treat an unknown call or a uniqueness check between a retain and
  a drop as a barrier unless the rewrite independently proves reuse safe.
  For potentially effectful destruction, preserve the recorded cleanup site and
  order until the language settles the timing policy.

For a tuple update, storage lowering chooses a legal construction, relocation,
or in-place update using ownership, liveness and target layout information.
The storage plan identifies which destination fields acquire owners, which
receive transferred owners, and which displaced owners require cleanup. A
fresh tuple gets its own allocation header. For tagged fields, the active
alternative determines which heap references the copy must retain.

The backend can implement that plan with scalar stores or bulk payload copies
over compatible layouts. For example, when cloning a tuple to change a scalar
field, a bulk copy can carry an unchanged string pointer into the destination.
The plan still requires one retain for the new string owner. If that pointer
field is itself being replaced, copying its bytes incidentally establishes no
owner and requires no drop before initialization. The destination can become
observable only after its fields and ownership obligations are initialized.
An initial backend can emit fieldwise code throughout. Add bulk-copy selection
when target measurements justify it.

For a series of array updates the storage IR can prepare a writable buffer once.
Both successful preparation paths deliver an exclusive owner, whether storage
was reused or copied. A specialized worker may carry this fact through block
parameters and consuming calls whose bodies preserve exclusivity. After an
escaping share the fact expires. Sequential quicksort exercises this contract
across recursion: one preparation for the whole sort, zero backing-buffer
clones for a transferred unique writable input, at most one for a shared input.

Initial optimizations: constant folding with Tuppence arithmetic rules, dead pure
value removal under the chosen divergence policy, CFG simplification, and local
CSE. Add global value numbering and inlining later. CSE uses resolved callee
identity and type arguments, never just a source name. Once ownership is explicit,
rewrites must preserve transfers and cleanup ordering.

## 10. C boundary

Emit sequenced statements for effectful calls; do not rely on C argument evaluation
order to implement Tuppence ordering. Lower block arguments to edge assignments
with parallel-copy semantics, using temporaries when sources/destinations overlap.
An initial label-and-goto emitter is acceptable; structured C is an output-quality
improvement, not a semantic requirement.

Lower language arithmetic to defined C operations/helpers. Do not inherit C signed
overflow, invalid shifts, aliasing violations, or unaligned accesses as accidental
language behavior. Resolve Tuppence's arithmetic/failure rules before the relevant
primitive milestone.

Keep semantic function arguments separate from ABI packaging. The implementation
notes describe parameter tuples and implicit context parameters; neither forces
an actual allocation nor requires all context arguments in every function.
An ABI plan maps the semantic tuple to C parameters, a struct, or another selected
representation, and separately records implicit context inputs such as heap/runtime
state. These implementation inputs are not user-supplied tuple members and do not
participate in overload resolution or partial application's remaining parameters.
Compute context requirements transitively through calls, using a compatible
convention for indirect targets. The universal context field on a function reference
does not imply a hidden argument for every call; the referenced function determines
whether its context is passed. Context lifetime, ownership, empty representation,
and hidden-parameter ABI remain open. Compile-time effect tokens are separate from
these actual runtime context values. Split parameters still denote one logical
tuple. When the full tuple is needed, as in `A[it, it, it]` in the
[representation plan](REPRESENTATIONS.md#logical-tuples-survive-physical-decomposition),
assemble it from incoming values or construct each destination in place.
The target ABI and C compiler ultimately determine register and stack use.

C interop annotations, foreign ownership, callbacks, panic behavior, and platform
resource APIs need a separate ABI design before implementation. They are not
prerequisites for the initial IR package. A minimal C executable can use a small
compiler-owned runtime without establishing the public foreign interface.

## 11. Implementation sequence and acceptance criteria

The outline below describes the original build sequence. For migration of the
existing implementation, use [IR_MIGRATION.md](IR_MIGRATION.md).

1. **Semantic foundation.** Add IDs, spans, immutable tables/builders, scopes,
   declarations, binding versions, deterministic dumps, and diagnostics. Test
   same-scope rebinding, inner shadowing, right-hand-side lookup, and snapshot
   isolation. No backend or ARC implementation.
2. **A small checked subset.** Add primitive/nominal/structural types, literal
   constraints, direct pure/effectful calls, and explicit return constraints.
   Test literal instantiation, fixed mutable types, closure capture identities,
   purity violations, and recursive inference diagnostics. Use reads and updates
   of a concrete tuple as the first aggregate case. Check that name and ordinal
   resolve to one slot and diagnose an update targeting that slot twice.
3. **Resolution and elaboration.** Add overload location groups, generic
   requirements/specialization, UFCS, finite union dispatch, defaults, and partial
   application. Use curated fixtures for ambiguous and rejected calls as well as
   accepted ones. Resolve the relevant open ranking rules first.
4. **SSA subset.** Add block parameters, effects, conditionals, loops, union
   operations, and early exits. Verify every fixture and include deliberately
   invalid graphs to test dominance, type, effect, and edge checks. Lower a
   two-field exchange to two projections followed by one tuple update. This
   fixture can run through semantic checking and SSA before a heap ABI exists.
5. **First C execution.** Select a small concrete runtime subset, fixed baseline
   layouts, and defined primitive semantics. Compile/run generated C and compare
   results/effect traces against expected behavior. Add closure and aggregate
   runtime support incrementally.
6. **Ownership and reuse.** Validate the protocol in the companion document using
   a copying baseline and executable ownership traces before enabling reuse.
   Exercise the storage verifier with duplicate call arguments, a use after
   move and a missing drop on one branch. Test aliases, nested heap
   members, stack containers, returns, loops, union boxing, and effectful cleanup.
7. **Optimization and layout expansion.** Add ARC cancellation, reuse, richer
   escape analysis, and measured layout alternatives. SoA remains optional.

Each milestone should add focused Go tests and readable semantic/SSA golden dumps.
Parser goldens change only when source syntax/parser behavior changes; IR goldens
belong in their own testdata directory. Update `TODO.md` only for implemented,
covered work. Run `make test` for implementation milestones; grammar regeneration
is unnecessary for a document-only proposal.

## 12. Review queue

Review these in small rounds rather than deciding the entire queue at once.

| Priority | Decision | Current recommendation/status |
| --- | --- | --- |
| First | Two semantic/SSA representations; block parameters; immutable snapshots | Proposed architecture for approval. |
| First | Literal defaulting and first-use boundaries | Agreed categories, detailed solver policy open. |
| First | Block visibility and module initialization | Proposed visibility; module dependency cycles disallowed; initializer cycles and execution order remain open. |
| Next | Complete overload ranking and contract conformance | Preserve unresolved cases; no declaration-order tiebreak. |
| Next | Expected-result overload selection and implicit conversions | Open; avoid automatic concrete conversions initially. |
| Next | Tuple schemas and callable compatibility | Preserve names/defaults; define compatibility and default selection through function references. |
| Next | Effect ordering, defaults, divergence, and panic | Effectful calls ordered; speculation details open. |
| Runtime | Strong counts and borrowed/consumed entries | Baseline specified for single-threaded managed storage. Validate against copying, then enable reuse. |
| Runtime | Observable destruction, cycles, foreign ownership and threading | Open. The managed storage baseline alone does not settle these policies. |
| Runtime | Literal construction lowering and C ABI annotations | Ordinary constructor resolution is agreed; backend lowering and C ABI design remain. |
| Later | Tag width, layout heuristics, split tags, SoA | Keep abstract; measure after a baseline implementation. |

Documentation reconciliation after acceptance: reconcile literal categories
with the specification; formalize universal-union dispatch and
overload ranking; clarify purity in examples that call printing from `fn`; keep
logical/physical order and context-parameter notes aligned with chosen layouts.
The existing AST README mentions traversal APIs not present in the current node
interface, so implementation should follow actual AST definitions rather than
depending on that README's illustrative API.
