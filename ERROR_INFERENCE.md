# Resolving returned errors before type specialization

Partial implementation: direct and acyclic exits, selected branches and transfers,
and static entry results. Original baseline `5bb1990`; see the [restart evidence](TYPE_CUTOVER.md#restart-evidence)
at `7467869`. This is the
[entry gate for B2](TYPE_CUTOVER.md#b2-entry-checks-after-b1), not a second
function-body checker. See [union results](SPECIFICATION.md#union-declarations)
and the [pre-header dependency rule](REPRESENTATIONS.md).

**Infer what can leave a function, not what it calls.** A caller returning a
callee's result forwards its error alternatives. A caller handling every error
and returning a success forwards none. Both may contain the very same call.
Counting calls, scanning error declarations or inspecting emitted code cannot
answer this question.

## Reproducer and expected results

```tuppence
Word = type(internal.I64)
Problem = error ()
Box[a] = type(value: a)
makebox[t] = fn(v: t) Box[t] { (value: v) }
run = fx(w: Word,e: Problem) { Box(fetch(w,e)) }
fetch = fn(w: Word,e: Problem) !Word { fail(e) }
fail = fn(e: Problem) !Word { e }
```

Vary the body of `fetch`, the outer call (`Box` or `makebox`), and put `run`
before or after both producers. The table lists **members of a union**, even
when the row has only one. `Word` remains because it is explicitly declared;
we are not inferring the whole result from the body.

| Body | Members | Evidence required |
|---|---|---|
| `w` | Word | Complete success-only exit |
| `e` | Word, Problem | Direct error value |
| `fail(e)` or `return fail(e)` | Word, Problem | Selected result flows out |
| `try fail(e)` | Word, Problem | Error exits here; success continues |
| `fail(e) \|\| w` | Word | Error handled; fallback contributes Word |
| `fetch(w,e)` | No independent return evidence | Cycle control, never assume successful empty inference from silence |

Private parser-to-snapshot probe on the baseline: all 28 combinations had a
valid snapshot and no diagnostics. Both raw and indexed reads found the outer
application with the provisional result as argument and a generated constructor.
`fail(e)` was recorded once in each forwarding body but not at all under `try`
or fallback. **No recorded error exits is not proof of no errors.** These are
observations about semantic collection, not evidence of execution.

## One writer per decision

1. **Signature collection** binds explicit alternatives and creates an obligation
   for the producer, not for a shared union row. Key it by declaration and, for
   a specialization, the established enclosing and local substitutions in
   definition order. Distinct callable inputs that affect the result must have
   resolved signatures. Never use a provisional result to key its own producer.
   A selector or contract spelling `!a` is a pattern to check against a producer,
   not a body from which to infer errors. Keep `_` inference separate.
2. **Body analysis** supplies typed exits and dependencies from the same bound
   expressions used for return checking. Use the selected declaration, original
   binding environment, source order and producer links. A call needed before
   its result exists suspends its consumer; it does not supply a wildcard type.
   Each path ends in normal completion, a transfer to its actual target, or a
   recorded failure. Do not silently count a declined lowering as completion.
3. **Result resolution** solves these dependencies, checks all exits against
   the declaration and produces an ordinary closed signature. Publish it once,
   before dependent calls can commit. A caller sees the declared constraint
   after substitution, not a narrower guess from a callee's implementation.
4. **Consumers** use the same result for direct construction, generic binding,
   ordinary calls, immutable reads, selectors, contracts, tools and exhaustiveness.
   Discard worklists, predecessor links and partial sets after resolution. Keep
   source anchors for diagnostics, not a permanent fallibility flag or a second
   signature table. A frozen query cannot finish inference.

The transient states are `Waiting(dependencies)`, `Resolved(signature)` and
`Failed(cause)`. A solved empty error contribution differs from waiting. Only
an explicitly result-less `fx` may omit a value. Never use a missing type ID,
`any`, fabricated error or singleton member as a substitute for an obligation.

## Exit accounting

- Include explicit returns and the implicit final expression on each normally
  completing path. Evaluate once. An alias is a read, not another invocation.
  An inner function owns its own returns. A `break` supplies a loop result,
  not a function result; only propagate it if that result flows out.
- At an exit, use the possible alternatives at **that use**, after narrowing.
  Admit error declarations from the escaping portion; check all other members
  by ordinary directional coverage against the written alternatives. Preserve
  existing explicit alternatives, including explicitly named errors. Deduplicate
  by semantic identity, not spelling or storage. Never infer a new success type
  to repair a mismatch. `Nil` is not an inferred error. `any` alone cannot prove
  that every non-error member fits a narrower destination.
- Split `try` at its actual expression boundary, including propagation points
  in chains. Route error members to the enclosing function and continue only
  with non-errors. For fallback, guards and cases, use the existing language
  truth and narrowing rules; do not equate falsehood with error. A handled
  error contributes only if returned again. A fallback can itself propagate.
  Do not specialize on constant inputs or optimize away declared alternatives.
- Seal the union of written members and solved errors. Keep a singleton union
  distinct from its member. Bare `error` needs at least one error and every
  normal exit must satisfy the result. An invalid exit keeps its own diagnostic;
  do not follow it with a derivative empty-result or dependent-call error.

## Recursive terminal returns

Drain the producer queue first. For each waiting result, include the current
operand of **each** remaining reachable exit, not just the operand that
suspended the queue. Group mutually dependent results by strongly connected
component. A group with only single unconditional forwarding edges, no
admitted values and no remaining fallback still gets one `RESULT_INFERENCE_CYCLE`
at its first declaration's forwarding site. Exclude incoming relays.

For a seeded group, use private alternatives, initially absent. An absent
draft contributes nothing, not even a singleton success. Feed admitted
exits and actual members through ordinary return and truth checks. Newly
established alternatives can enable, not disable, a fallback. Iterate until
no set grows. A complete group must have valid results for every member and
no references to probe-only types. Publish all signatures before resuming
argument selection or waiting callers. Never run a second source traversal
or invoke a callee to discover a set. Membership, not list order, defines
convergence. Group discovery is linear in the remaining graph; fixed-point
rounds revisit bound operands, not the full source inventory.

`TestRecursiveResults` and related tests cover direct and terminal `try`
forwarding, tested `||`, multiple return edges, singleton seeds, resuming
callers and withholding a blocked group. `TestResultCycle` covers unseeded
forwarding. This is not general recursion: discovery does not add conditional
fallback suffixes as unconditional dependencies. Cycles requiring those
edges, pre-selection arguments, unresolved local bindings or generic recipes
still require a richer dependency graph. Do not guess missing results.

## Ordering, recursion and rollback

`program_build.go` currently collects calls before `publishCheckedBodies` checks
terminal values. `appendCall` already invokes `installCallResult`; direct tuple
construction can commit even earlier. A pass after body publication is too late.
Move the dependency boundary **before the first consumer needs the result**.
Bind heads after declarations and imports are available. Reuse existing candidate
selection and typed return analysis, factoring out their inputs rather than
walking syntax a second time. If ranking depends on an unfinished result, keep
the decision pending, not a premature fallback winner. Never infer backwards
from a destination. Resume from the bound use once its prerequisites are met.
Keep independent diagnostics in source/phase order, not worklist order.

For acyclic edges resolve producers first. Within a recursive component with
known transfers, propagate new error identities along forwarding edges until
stable. For example, mutually forwarding functions with independent `Problem`
and `Other` exits each acquire both. A handled edge is not a forwarding edge.
Do not decide an overload, negative fact or exhaustive match from a partial set.
Seal a component together only when all exit paths are accounted for, external
dependencies are resolved and the return constraints are justified. If a
choice still depends on itself with no determining evidence, report the
pre-header cycle once with its dependency sites and where to annotate. Do not
invent a result for a pure self-call. General nontermination analysis is not
part of this work.

Commit successful producer facts independently of any failed use. Discard
failed component reservations, speculative candidate facts and dependent
applications, constructors and indexes. A failed use cannot claim `FirstUse`.
Preserve unrelated valid siblings and the original error cause. B1 still owns
constructor publication. No partial executable body after failure.

## Implemented boundary: producer-first single exits

The normal builder closes statement-free parameter returns, including an
explicitly returned generic binder already present in the written union.
It probes simple top-level forwarding calls with bare arguments in one private
pass using the ordinary collector. A queue keyed by the producer result row
releases waiting forwarders when their input closes. The ordinary body pass
then publishes calls, diagnostics and specialization first uses in source
order, including the forwarders. Inference changes only the copied type table;
source result IDs stay stable and the shared placeholder itself never changes.
`TestDirectErrorExit` uses the normal builder. `TestAcyclicErrorResults`
checks both declaration orders through 64 forwarding edges. The unchanged
`TestUnionResultForward` requires the final mismatch through `keep`.

An incomplete or rejected producer cannot supply a generic specialization
or inferred tuple constructor in these paths. Keep independent selectors,
siblings and producer diagnostics. Suspend mixed overload families rather
than promoting a fallback. Fixed-only calls retain ordinary coverage checks.

Terminal `||` chains accept simple calls with bare arguments and typed
reads, including immutable call bindings and aliases. Bind sites in source
order, once per written invocation. A binding evaluates before the chain;
reading it again is not another call. The semantic sites do not authorize
an eager executable schedule. The same operand check drives inference and
return diagnostics. Only **non-final** operands are tested: `PlanTruthTest`
retains possible true members and continues only if false is possible.
`Nil` can be false without being an error. A reachable final operand supplies
its own type, even when it is an error or a singleton union. Terminal `try`
propagates error members and narrows success. It takes the full expression:
`try f(x) || g(y)` handles false results of `f` before the terminal transfer.

Before selection, a call whose immutable argument still has an open result
cannot determine even fixed overload applicability. Retry only that private
body probe when the argument closes. Never publish the trial sites. This
is distinct from waiting on an already selected call's result.

Suspend at the first reachable unresolved result, preserving admitted
alternatives and remaining operands. Resume there, not at the start of the
chain. An unreachable fallback need not close its result to establish the
chain's type; its written calls and names still undergo ordinary checking.
`TestFallbackChain`, `TestFallbackReadiness`, `TestFallbackRejected` and
`TestFallbackFinalValue` cover both consumers, call order, aliases, delayed
and cyclic operands, producer diagnostics and final-value narrowing.

Execution is narrower than inference. A concrete scalar helper returning
`a || b || c` can use the ordinary checked operations when each operand has
the same supported integer type. `FallbackTests` separates unconditional
bindings from the terminal suffix. A reached producer runs even for a
constant truth test. For `@bool` the branch consumes `true?`'s result but
returns the saved operand on success. Only the false edge reaches the next
operand. This does not supply a runtime layout for unions or lower `try`.

Immutable initializers in simple prefixes use the same operand partition
as terminal chains. For `value = read(e) || other`, a reached `other` is a
normal value, even if it is an error. `word = try value` instead contributes
its error members immediately to the enclosing result and binds only the
non-errors, including false non-errors. An all-error `try` has no continuation.
A proven empty normal result at a required value site is an error:
`BODY_INITIALIZER_NO_VALUE` for immutable bindings, `BODY_ARGUMENT_NO_VALUE`
for arguments. Apply this to both `try` and conditional joins. Point to the
whole expression, not a nested producer. A branch tail need not supply a
value by itself. A failed child does not prove an empty enclosing join;
preserve independent diagnostics and withhold dependent specialization.
Only admitted early exits and the reachable tail determine the result.

A read reuses the definition's type. Preserve an intact named alternative;
join different paths through the ordinary anonymous type builder, not the
consumer's expected type. An untested singleton union is still a union.
A pending initializer blocks dependent selection until the producer closes;
failed reads block cascades without hiding independent diagnostics. No
initializer transfer supplies an executable straight-line schedule.

`TestInitializerExit`, `TestInitializerBoundary`, `TestInitializerIdentity`
and `TestInitializerSibling` cover immutable reads, simple calls with bare
arguments, successive transfers, and ordinary or transfer tails. This is not
general resumption: recursive solving, arbitrary nested arguments, mutable
bindings and general control flow still need body evidence. An unsupported body is not
proof of an empty error set.
B2 remains stopped.

### Transfer arguments

In the same concrete, typed bodies, ordinary function calls at the tail or
in an immutable initializer may consume these transfers at any depth along
ordinary argument lists. The transfer itself still uses typed reads and
simple producers. The syntax pass records only transfer leaves, never call
selections. Each qualifying expression contributes all of its leaves or
none, so an unrelated prefix cannot enable part of an unsupported tree.
`keep(try read(e) || other)` and `v = try read(e) || other` followed by
`keep(v)` share one continuing type calculation. Only the latter creates a
binding. Neither labels a joined or narrowed argument as the original call.
The ordinary resolver sees the continuing types in written argument order,
including named arguments. A `try` with only errors leaves no argument and
no parent call. Independent siblings still require checking.

`TestNestedTransfer` checks fixed and generic consumers through depth 64.
In `id(keep(try read(e)))`, `keep` receives the narrowed type without a
false link to `read`; `id` receives the exact result and call ID of `keep`.
`TestNestedTransferOrder` and `TestNestedTransferDelayedMiddle` check named
siblings, stopped paths, temporaries and pending intermediate producers.

`TestArgumentTransfer`, `TestArgumentTransferParity` and
`TestArgumentTransferBoundary` cover typed reads and simple producer calls,
selection, withheld consumers and diagnostics. This does not add contextual
literal typing, transfer arguments inside conditionally reached calls,
or an executable schedule.

Generic tuple constructors use the same continuing types. For `read(e)`
returning `Word | Problem` and `o: Other` (an error), `Box(try read(e))`
constructs `Box[Word]` and propagates `Problem`. `Box(read(e) || o)` stores
`Word | Other` without propagating either error. `Box.new(try read(e) || o)`
constructs `Box[Word]` and propagates `Other`. Unqualified template heads and
unselected type-owned `new` share field binding and transactional publication;
`Box[Word](...)` supplies type arguments, not function overload selectors.
An open field suspends specialization. No result link is available until
construction commits. `TestGenericConstructorTransfer`,
`TestGenericConstructorProducts` and `TestGenericConstructorSibling` check
source order, reuse, first use, rejected products and pending fields.

Concrete constructors participate through their existing resolver. Both
`Pair(try read(e) || o)` and `Pair.new(try read(e) || o)` pass only the
continuing `Word` into `new`; `Other` escapes from the enclosing function.
Without `try`, the field must accept the entire remaining union. The same
rule applies to nested producers, aliases and written named arguments.
An all-error argument supplies no field, so neither the constructor nor its
dependent consumers are selected. A semantic result link is not permission
to execute the constructor. See `TestConstructorTransfer` and its boundary
and delayed-sibling controls.

### Multiple return paths

For inferred error results, retain an ordered list of reachable terminal
exits instead of one tail. The existing terminal checker applies to each.
Guard tests are typed reads, including previously bound calls. Use the same
truth partition as fallback: true reaches the return arm, false continues,
and a predicate can do either. A tested error does not itself propagate.
Check written names, calls and effects even when their results cannot escape.
An unresolved reachable test prevents closure, not independent diagnostics.
Once exits are selected, suspend at the first open result and resume there
without repeating earlier arms. Only publish after all paths are admitted.

`TestBranchExit`, `TestBranchExitBoundary` and `TestBranchExitBareError`
cover immutable prefixes, explicit return guards, a final expression or
complete `if`/`else if`/`else`, and simple reads, calls, `try` and fallback
results in those arms. Arms may themselves contain such guards or nested
conditional results. Each arm reads the enclosing bindings before installing
its own immutable aliases, simple calls and transfers. An initializer's
propagated errors enter the ordered exit list at that statement. A stopped
arm cannot suppress a sibling, and only fallthrough reaches the next guard.
A nested guard without an `else` can fall through; a conditional supplying a
function result directly must be complete in this collector. `TestBranchExitDepth` checks shadowing through 64
levels. This does not model mutable branch bindings, narrowing via `it`,
arbitrary predicates, correlated tests, loops or switches, or produce an
executable branch schedule.

### Complete conditional initializers

Within that same subset, an immutable binding can take a complete conditional
as its right-hand side, including inside an arm. Only implicit values on
normally completing paths join at the binding. Explicit returns and errors
propagated by `try` go to the function, in source order. If all paths exit,
there is no binding value. Later written calls still need independent checks.
The shared fallback join preserves equal types and combines distinct ones.
A pending reachable value blocks publication, not the checking of siblings.

For `b: Bool`, `w: Word`, `e: Problem` in a helper returning `!Word`:

```
x = if b { w } else { e }
x || w                       # x: Word | Problem; result: union(Word)

x = if b { w } else { return e }
x || w                       # x: Word; result: Word | Problem
```

These are separate bodies. The `conditional_initializer` fixtures also
observe the binding through generic and concrete calls. Literal defaulting is outside this slice.

### Omitted else in an immutable initializer

In this same subset an unmatched, reachable path contributes `Nil` to the
binding, including through nested conditional values. A guard instead falls
through. An explicit return contributes only to the function. For example:

```
x = if b { w }          # Word | Nil
x || w                  # function result: union(Word)

x = if b { return e }   # Nil
x || w                  # function result: Word | Problem
```

With an always-true `w`, `x = if w { w }` has type `Word`. With no
continuing path there is no binding. As for `?Word`, use the lexical `Nil`
when available and the implicit leaf otherwise. `TestBranchExitImplicitNil`,
`TestBranchExitNilableSignature` and the `nil_initializer` fixtures check
these boundaries. No new executable schedule is implied.

### Inline conditional arguments

In the same inferred-error helpers, an eager call can take a conditional
where it would take a read of that conditional's immutable binding. Use the
same branch collector, rather than treating the arms as eager argument calls:

```
consume(if b { w } else { return e })  # consume(Word); e exits the function
optional(if b { w }, w)                # optional(Word | Nil, Word)
consume(if b { w } else { e })         # not applicable for consume(Word)
```

Only continuing values participate in selection, with no producer link to
an individual arm. If no reachable path of a conditional argument completes
normally, report `BODY_ARGUMENT_NO_VALUE` on the conditional, not an overload
failure. Do not select the parent or publish dependent products. A pending
or invalid join is not proof of no value. Written siblings still receive
independent checks. Conditional exits and sibling
`try` errors retain written order, even for named arguments. This covers
ordinary eager call trees, including completed tuple constructors, within
the typed operand subset. It does not add literal inference, arbitrary
operators, `it`, partial application or executable conditional arguments.
See `TestConditionalArgument`, `TestConditionalArgumentBoundary`,
`TestConditionalArgumentParity` and the `conditional_argument` fixtures.

### Sequential exits and program entry

The primary entry can use the same exit analysis as helpers. For a sequence
of calls, a standalone `try` contributes only escaping errors; a discarded
call contributes none. The tail may supply a selected call result, signed
integer literal or visible empty construction. A terminal `try` after those
calls returns both success and error to the same caller. A single immutable
call binding returned directly forwards its producer's result without another
call. Keep the operation's actual type
when checking inclusion in the declared union. See the [entry adapter](IR_DESIGN.md#process-entry)
for the narrower executable subset.

## Implementation order and stops

1. **Direct exits first.** Start with `w` and `e` above, then an error-valued
   parameter union with two distinct declarations, bare `error`, an invalid
   success and two producers with identical written signatures but different
   exits. Test both source orders and both consumers. Require exact members,
   linked operands, result IDs, generated constructors and raw/indexed agreement.
   Prove the singleton is not `Word`. First demonstrate privately that the
   shared exit collector distinguishes complete from incomplete bodies. Do not
   land a syntax-specific shortcut or change publication for only one reader.
2. **Forwarding and handling.** Cross the remaining nonrecursive rows with
   aliases, explicit early returns, a second independent error, nested `try`,
   fallback that fails, imported providers with private helpers, same-spelled
   errors from different modules and generic substitutions. Test omission of
   a branch, forged result edges and stale projections. A missing body or
   unsupported transfer blocks closure; it is not an empty set. No new backend.
3. **Cycles and cutover.** Test seeded recursion, stalled dependencies and
   rejected siblings in both orders. Compare sealed signatures by meaning,
   preserving deterministic source presentation independently of traversal.
   Replace the marker-preserving `ApplyInferredErrorTypes` path and migrate its
   integrity tests. Verify `!T` selectors, duplicate signatures, operation
   providers and checked arithmetic before removing provisional readers. Keep
   inferred error identity out of overload search until known; do not change
   operator lookup or invent new ranking. Stop before B2 until all gates pass.

**Specific dependency to settle before cutover.** `FalliblePayload` recognizes
one success alternative in both open and closed unions, including a singleton.
That query alone cannot prove closure. Check the actual error alternatives
and absence of open markers for contracts, guards, intrinsics and executable
providers; a plain success type is not a singleton union. Core checked operations such
as `internal.checked_add` need authoritative semantic error declarations per
operation. A backend failure bit cannot supply those identities. Inventory the
existing providers first; where no mapping exists, agree on the declarations
and ownership before sealing those results. Names in specification examples
are not an intrinsic registry. Likewise require actual result information for
bodyless sources; do not infer from a missing implementation.

**Work gates.** Measure chains and shared diamonds at 8 and 64 producers, with
8 and 512 unrelated signatures. After indexing: zero full-table rescans per
request, one body collection per demanded producer instance, one publication
per successful instance, zero on failed groups and zero inference on frozen
reads. Track forwarded additions per (edge, error identity) at most once for
fixed forwarding edges. Measure setup separately. Compare existing call-work
and checked arithmetic controls; require the parsed-call regression group for
traversal changes and the primary final gate on the reviewed implementation.