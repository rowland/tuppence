# Call results and binding reuse

Architecture review at `3d723fd5`. This is a baseline and migration plan, not
an expansion of the backend or a claim that the failing examples are fixed.

## What survives today

In a straight-line body, `a = trace(13)` followed by `debug(add(a,a))`
printed `13` then `26` with a native `fx` helper that prints and returns its
argument. Two written calls in `debug(add(trace(13),trace(13)))` printed
`13`, `13`, `26`. Introducing `b = a` and using `add(a,b)` failed at `-t`
with `PARSED_CALL_ARGS_UNSUPPORTED`; that program never ran.

`TestBoundCallReuse` checks both `fn` and `fx` at the unoptimized SSA boundary:
one producer for two reads, two producers for two calls, and the actual operand
IDs in written order for a positional consumer. An isolated mutation feeding
the first ID to both operands failed both distinct-call cases. Preserve this
schedule. Repeated compiler lookup is not evidence of repeated execution.

## Where the type is lost

Reproduce with the following module and `tup -t ./probe` for `probe.tup`:

```tup
Word = type(internal.I64)
Other = type(internal.I64)
makeword = fn(x: Word) Word { x }
take = fn(x: Word) Word { x }
run = fn(x: Word) Word {
    a = makeword(x)
    take(a)
}
```

For the mismatch, change the parameter and result of `take` and the result of
`run` to `Other`. Change both storage annotations together. The inline form
uses only `take(makeword(x))`; the alias form adds `b = a` and uses `take(b)`.
These are type-check results, not execution results.

| Form | I64 match | I64 mismatch | U8 match | U8 mismatch |
| --- | --- | --- | --- | --- |
| Inline | no diagnostic | **silent** | no diagnostic | **silent** |
| Bound | no diagnostic | unresolved | unsupported | unsupported |
| Alias | unsupported | unsupported | unsupported | unsupported |

Here unresolved means `BODY_CALL_UNRESOLVED`; unsupported means
`PARSED_CALL_ARGS_UNSUPPORTED`. The inline mismatches retained a `take` call
with no candidates in a `buildSelectiveFunctions` probe. The I64 operand had
`FromCall`; the U8 operand had the type but no producer link. Replacing the
producer with `makeword[a] = fn(x: a) a { x }` in that IR harness gave
unsupported arguments for every cell. This does not establish that all generic
calls fail, or that any of these wrappers have a native calling convention.

- **Signatures:** `Function.Result` already carries semantic identity for a
  declared concrete result. But `resolvedCallResult` in `array_nested_calls.go`
  mixes selection with `straightLineSignature`, `checkedNestedResult`, and
  specialized integer/array paths. `parsedCallArgumentFromFunctionCall` can
  instead rebuild the call from syntax and return just a type.
- **Bindings:** `collectBodyCalls` ties installation of computed locals to a
  pending checked body. `installLocal` further restricts computed results by
  representation. `templateEnvironment.after` masks unsupported initializers;
  ordinary alias reads do not automatically carry the computed fact forward.
- **Diagnostics:** `ordinaryCallOperands` marks named computed reads, but an
  inline child can inherit no such flag. `callResolutionFailures` gates its
  ordinary fallback on template/computed evidence. A valid snapshot or an
  unsupported body is not proof that type checking succeeded.
- **Execution:** keep `BodyUse` links and `executableBlock.reference`. They
  already read a parameter or an earlier definition without replaying it.
  `CheckedBody.Unsupported` must still prevent partial execution.

## Concrete nominal results: follow-up

`TestConcreteCallValue` now verifies the inline and bound rows with forward
declarations. In the CLI matrix all four matching calls passed `-t`; all four
mismatches reported `BODY_CALL_UNRESOLVED` on `take`. The operand keeps its
nominal type even when it cannot be scheduled. An inline argument refers to
the recorded child; a named argument reads the binding. The rest-parameter
caller in `TestConcreteCallValueWithoutSchedule` has no straight-line schedule
and still reports both the producer effect and the consumer mismatch.

The same result reaches existing receiver lookup. For an `Int` producer with
a rest parameter, only the direct inline form passed the baseline check.
`TestConcreteCallValueRestProducer` checks that direct and UFCS consumers now
select their targets for both inline and bound results, without publishing an
executable schedule. Receiver type eligibility and home precedence are unchanged.

This step does not remove repeated compiler lookup, implement alias propagation
or generic substitution, generalize aggregates, or extend native execution.

## Straight-line immutable aliases

`TestConcreteCallValue` now includes two successive aliases for each concrete
match and mismatch. The environment keeps the established type and original
call. Each checked alias reads its immediate predecessor, with no new call
or literal adaptation. `TestTypedAliasSource` changes those links to same-type
alternatives and requires rejection. `TestTypedAliasDiagnostics` checks denied
writes, unused aliases and incompatible consumers.

`TestBoundCallReuse` checks the same SSA value for pure and effectful producers.
`TestExecutableValuesAlias` prints 13 once, then 99 and two 26s through direct
and receiver calls. A second producer prints 5 once; subtracting the two aliases
in opposite orders yields 8 and -8. `TestTypedAliasConsumer` swaps equal-width
alias reads without moving their spans and requires snapshot rejection.
A parameter can supply an ordinary alias read; using a
parameter-only alias as a receiver remains unsupported. This does not change
guard or loop lowering, generic substitution, or the treatment of captures.

## Established generic results

The selected candidate supplies declaration-order type arguments. Operation
requirements and results share the same substitution logic. The result goes
through the existing ordinary type and producer checks; execution still needs
its own checked plan. Deferred arguments do not gain a new inference rule.

`TestGenericCallValue` repeats the concrete matrix. With the generic identity,
all six matching CLI cases pass `-t`; all six incompatible cases report
`BODY_CALL_UNRESOLVED` on `take`. `TestGenericValueBoundary` checks a second
binder, reordered labels, a fixed result, satisfied and missing requirements,
and an unbound literal. `TestGenericValueDefinitionScope` checks a provider
against a competing caller declaration. The already executable `max_digits`
control printed 20, 40, 40 for an alias, a sum reusing the result, and a sum
of two written calls. This is not general native generic execution.

## Guards and initialized loops

`TestGuardAliasLinks` checks definition links across guard boundaries and
rejects retargeted reads in the prefix, predicates and returns. The native
`TestGuardAliasNative` traces one call before the first guard and a second
only on fallthrough. `TestLoopAliasSSA` checks one preheader call and one
step call whose result supplies both consumer operands. A native and sanitized
run of that loop returned -1, 0 and 15 for -1, 0 and 3 iterations requested.

`TestControlAliasRecovery` checks independent errors and rollback with a
concrete producer, a generic identity and a missing source. In loop recovery,
`TestLoopAliasResolution` requires a bad consumer of an aliased generic result
to retain the overload error after the independent divisor error. A known
signature does not authorize a new executable specialization. This check
covers scalar guards and initialized loop prefixes and steps, not arbitrary
control flow or new backend operations.

## Declared nominal returns

A straight-line terminal call in a concrete non-entry function uses its
selected result; a parameter or immutable alias uses its lexical type.
Explicit `return` and implicit tails compare these known nominal identities
before executable planning. An unsupported plan cannot hide a mismatch or
suppress an independent effect error. Unknown values supply no mismatch.
This does not extend native return support, infer unspecified results or
change literal, structural, guard-arm, loop-exit or receiver rules.

`TestNominalReturn` crosses both spellings with concrete and generic producers,
inline and named results, aliases and parameters at I64 and U8. In the CLI
matrix at `87c8e0e`, 17 of 24 incompatible returns passed silently. All 24
now report `BODY_RESULT_MISMATCH`; all 24 matching returns remain clean.
The eight ordinary direct consumers and eight UFCS controls were unchanged.

## Migration order and exit tests

1. Establish the result at the call site. For a uniquely selected, completed
   ordinary concrete call, retain its identity and declared result independently
   of storage and execution eligibility. Reuse the existing resolution and
   expression identities. Do not key by callee name or argument equality.
   Distinguish pending signatures, ambiguity, partial application and failure;
   none supplies a fabricated result. Test inline and bound match/mismatch
   across both representations, including a forward declaration. Require the
   same selected target or the same primary failure, not just CLI status.
2. Let the lexical binding environment carry that typed definition through
   immutable reads. Keep the immediate binding and use spans for diagnostics;
   a named read is not an anonymous nested `FromCall`. Share the read logic
   with parameters and locals. Preserve deferred untyped constants, shadowing,
   and old values after denied writes. Require the alias row above and the
   native trace through an alias, without an extra invocation or allocation.
3. Apply the same contract to established generic substitutions. Read the
   specialized signature at the definition site; never export a binder as a
   concrete type, infer a result from consumers, or require inlining. Repeat
   the matrix with the generic producer and a failed constraint control.
4. Check the same facts across guard and loop scopes. Keep evaluation local to
   the reached path. Validate independent sibling diagnostics before dropping
   failed bodies; do not publish speculative operations. Retire redundant
   result reconstruction only after comparing these cases and existing tests.

Check diagnostics and effects at each step, not after all migrations. Keep
public snapshot validation independent of builder caches. Stop at typed value
composition. No broader inference, array relay extensions, String features,
ARC, heap changes or optimizer work. A later heap prototype may defer freeing
storage, but must still preserve value semantics and valid lifetimes.

## Nominal results on control-flow paths

The straight-line checker and private control-flow checks use the same
selected result or typed read. Check explicit early returns, the fallthrough
value and both value arms of a terminal scalar if/else. Discarded branch
values are not function results. For initialized integer loops check the
function tail after projection against the declaration, not against the
loop frame's integer type. Only a proven integer slot supplies a projected
integer read. Loop updates and break/continue still use the carried shape.

`TestControlNominalReturn`, `TestControlNominalReturnWidth` and
`TestGuardReturnPrefix` cover these boundaries, including independent
errors and private rollback. Previously collected prefix calls need not
vanish, but a rejected function cannot publish a runnable prefix. This is
not general control-flow inference, arbitrary post-loop bindings, new
literal adaptation or new backend support.

## Known tuple results

The same check now covers concrete tuple results. An alias keeps its target's
identity. Two separately declared tuples are distinct even with identical
fields. Anonymous signature tuples may have different IDs across modules:
compare logical slots, ordered names and member identities recursively, not
constructor IDs or storage layout. Anonymous array members include their
extent and element type. Union members compare as sets. Inline callable
signatures compare parameter labels, ordered types, effect and result.
Unclassified members alone prove neither compatibility nor a mismatch.

`TestTypedCallDiagnostics` checks completed ordinary calls against visible
overloads. When every argument has a concrete type, failure to select an
overload is diagnostic even for direct parameter reads. The dependency walk
and final pass share that decision: a failed producer suppresses dependent
errors, not unrelated failures. Open inputs, partial calls and construction
retain their separate resolution rules. Ambiguity and specific contract
failures take precedence over the general no-match diagnostic.

`TestMixedCallDiagnostics` covers typed arguments beside untyped literals.
A deferred literal cannot conceal a contradiction between known argument
slots. `TestBoundLiteralApplicability` checks storage literals against fixed
or already bound parameter types after mapping all arguments, including
reversed labels. The literal does not establish a generic binding. A complete
plan with constructor evidence allows the declared result to flow through
nested calls and aliases (`TestBoundLiteralForwarding`). This does not add
runtime execution support or a new default for all-literal calls.

`TestLiteralReuse` checks ordinary argument plans for inline, immutable and
aliased literals across different consumers. Integer expressions retain exact
folded values. Float, Boolean and string aliases retain the original literal
separately from the written alias initializer. Constructor preparation for
inline literals must not depend on which other calls came first. These checks
do not extend runtime lowering or assign one concrete type to the binding.

`TestCallableBoundary`, `TestCallableMixedReference` and
`TestCallableReturnBoundary` cover computed callable values passed inline,
through a temporary and through immutable aliases. A declaration reference
in a sibling slot can still need a contextual signature. The computed value
does not. This checks boundaries, not closure execution or context lifetime.

`TestStructuralReturn` exercises both return spellings, calls, typed reads,
aliases, guards and initialized loop projections. `String = type([]Byte)`
uses this rule like any other declared tuple: an integer projection or a
byte-producing call on it is a result mismatch. `TestImportedStructuralReturn`
and `TestNestedStructuralReturn` check module boundaries. Anonymous result
constructors draw from one declaration sequence across modules so synthetic
owner IDs do not collide with later constructors.

## Argument and return identity audit

At `414f281`, two modules could assign different IDs to the same anonymous
signature tuple. Returning the other module's value worked, but passing it
as an argument could fail lookup and planning, or select a generic fallback
instead of an applicable concrete overload. `TestTupleBoundaryParity`,
`TestTupleBoundaryGeneric` and `TestTupleBoundaryPrecedence` reproduce this
in both import directions, inline and through immutable aliases.

Ordinary argument matching and planning now share an exact-match predicate.
For different concrete tuple IDs they consult the return checker's recursive
comparison. An unclassified pair cannot establish an exact match. An exact
argument retains its producer's type and needs no cast. Fixed tuple formals
in generic functions and repeated direct binders follow the same rule;
an established binder keeps its original ID. No new inference or global
reassignment of type IDs is involved.

## Contract provider audit

At `dd8ee26`, a provider could accept an ordinary call but fail to satisfy
an inferred or explicit requirement for the same anonymous tuple. Both
provider paths now use `exactValueType` for typed arguments and results.
`TestTupleProviderIdentity` keeps the caller's binding ID and selects the
provider in the generic's definition module. Reordered inputs or results,
a distinct declaration, the wrong effect and a caller-only provider fail.
`TestTupleProviderLiteral` checks the signature-level path after ordinary
lookup and literal adaptation, with and without the query index.

Top-level array adaptation, explicit overload selectors and nested generic
application patterns retain their separate rules. A conversion is not exact
contract evidence. No new generic body or backend support is implied.
## Nested application identity audit

At `2a6b0a0`, importing `Box[Box[(left: Word, right: Word)]]` could fail
both argument and return checks against the same written type. A binder
seen first inside `Box[Box[t]]` could match a later `t`, but reversing
written argument order failed. Even successful matches could lack a call
plan because the planner tried to convert a concrete value to an open pattern.

Compare applications by the template declaration and ordered arguments,
not by expanded fields. Preserve the first binding and the actual argument
ID in the plan. `TestNestedApplicationIdentity`, `TestNestedApplicationBinding`,
`TestNestedApplicationFixedLeaf` and `TestNestedApplicationPhantom` cover
module-local IDs, named argument order, different template heads, reordered
labels and type parameters that do not appear in the fields.

## Applied generic results

At `51da01a`, `pick[t] = fn(x: Box[Box[t]]) Box[Box[t]] { x }` could
select a function and plan but still have no resolved result. A selected,
complete call now substitutes established arguments into nested tuple
applications in declaration order. The template comes from the signature,
not the caller. Existing applications are reused; otherwise the same builder
as tuple construction stages types and constructors at the call site.
Read-only queries replay the substitution without adding rows.

`TestAppliedResult`, `TestAppliedResultOrder` and `TestAppliedResultIsolation`
cover new and existing identities, alias and inline use, rejected consumers,
argument order and sibling probes. Deferred literals cannot borrow a type
from the consumer.

## Structural result substitution

At `084e5db`, a selected `produce[t]` could bind `t` to `Word` and still
lose the result inside `[]t`, `Box[[]t]` or `Box[(t,t)]`. An anonymous
`(t,t)` result could invalidate even an uncalled declaration because its
generated constructor would refer to a binder owned by another declaration.
Generate constructors only for closed tuples.

For ordinary tuple and array results, use one recursive walk. Resolve
concrete leaves and declaration-owned binders first. Rebuild applications
by template and ordered arguments, anonymous tuples by ordered names and
members, and arrays by element and extent. A nilable member preserves its
wrapper. Stage the entire graph before publishing it. Keep a forwarded
array's original ID when it exactly matches the substituted shape. Array
update eligibility still requires its existing provider evidence.

`TestResultSubstitution` checks cross-module fresh results, inline and
aliased consumers, and incompatible nominal types. `TestResultSubstitutionReplay`
checks isolated creation, immutable replay and deferred bindings. Constructor
inference, specialization keys and backend eligibility are unchanged.

## Union result boundaries

Signature lowering translates `?T` and `!T` into `TypeUnion` before checking
or substitution. Every alternative has a type ID in `Elements`. `Nil` resolves
at the definition site; programs built without a visible `Nil` use an implicit
Nil leaf. The open error set is a leaf, not a flag on the enclosing union.
The diagnostic dump derives its legacy `error_placeholder` column from that
member. Substitution flattens anonymous unions and removes repeated IDs;
exact identity checks membership in both directions, preserving nominal types.
`TestNormalizedUnion` and `TestNormalizedUnionSets` cover these invariants.
 A resolved
fallible signature does not tell us which particular errors can occur.
`TestUnionResultSubstitution` and `TestUnionResultForward` check whole values,
including through aliases and a generic identity function.

Language rule: a union argument requires a union accepting every possible
member, not a concrete parameter accepting just one. Substitution is not
narrowing. Given `g()` returning `?Int` and `f` requiring `Int`, `f(g())` is
invalid. `f(g() || 0)` provides a fallback. In `if g() { f(it) }`, the
selected block receives the tested value narrowed to `Int`; a `switch`
case for `Int` similarly binds the constrained `it`. Neither re-evaluates
`g()`. `TestUnionCoverage`, `TestUnionReturnCoverage` and `TestUnionErrorCoverage`
exercise directional membership for supported typed arguments and straight-line
returns. A widening plan records `AdaptUnion`, the unchanged source and the
wider formal. Exact generic binding and contract evidence do not widen. Array
joins, fallback evaluation, runtime lowering and control-flow narrowing are
separate; this does not implement those operations for general unions.