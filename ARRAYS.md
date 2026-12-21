# Arrays: decisions and implementation queue

Read alongside SPECIFICATION.md and IR_OWNERSHIP.md. This is a design and a
tracking list, not a claim that the runtime exists. Check items only with a
positive case, rejection tests, snapshot validation and the module test gates.

## Language boundary

* One element type, potentially an anonymous union. `Int[1,2,"x"]` is invalid;
  `[1,2,"x"]` defaults to `[](Int | String)` (notation here describes the
  semantic type). Use context before defaulting. Anonymous tuples participate
  without a named declaration. Defer flow inference for `a = mut []` followed
  by heterogeneous appends; do not default it to Any.
* Fixed `[N]T` has length in its type. Dynamic `[]T` and slices are the same
  semantic type. Allow compact inline fixed values even inside dynamic arrays.
  Do not attach a descriptor to every IPv4 address. An escaping fixed-to-slice
  conversion must preserve lifetime. No new literal-with-reserve syntax.
* The array itself is the construction vehicle for collections. Use ordinary
  constructors taking an array or rest arguments; no separate builder protocol.
  A compatible anonymous return value may construct the named result; this
  does not give a tuple its field's operations. String wraps []Byte explicitly,
  permits binary bytes and is counted. Rune stays an alias. Defer CString and
  short-string representations.
* `<<`/`>>` map to shl/shr, appending/prepending one element. Compound forms
  rebind mutable bindings. Nested arrays append an array only as one element.
  Keep one generic per name: use index2, index3, with2, with3. Ordinary index
  and with are fallible. Begin compiler safe-index proofs with constant fixed
  indices; user-defined safe_index can define its own fallback.
* Clamp requested capacity to [0, limit] before unsafe arithmetic. Limit, actual
  exhaustion policy (likely process panic), growth past limit and whether to
  keep public cap are open. Do not expose reuse or ARC counts through cap.

## Operation inventory and declaration gaps

The following are semantic shapes, not new source syntax or a claim of
complete operator support. `a` is the element type. See SPECIFICATION.md
(operators, indexing and dynamic array instantiation) and the D queue below.

| Operation | Intended meaning | Current boundary |
| --- | --- | --- |
| `array(a, n)` | Reserve capacity, initially empty without a generator | The formatter uses `SSAReserveBytes`; capacity is not length. Construction is distinct from an ordinary call on an existing array. |
| `len(xs)`, `cap(xs)` | Initialized length and capacity | Specified as built-ins. Public capacity policy remains open. Do not infer generic array coverage from String wrappers. |
| `xs << item` / `shl(xs, item)` | `([]a, a) → []a`, append one element | `lib/core-array.tup` declares generic `shl[a]` and concrete `shl[[]Byte]` overloads. Both shift directions require a visible, applicable declaration, including when the core prolog is disabled. |
| `xs >> item` / `shr(xs, item)` | Same shape, prepend one element | `lib/core-array.tup` declares `shr[a]` using `internal.prepend`. Checked byte loops lower it to `SSAPrependByte`. |
| `xs[i]`, `with`, slicing, concatenation, reverse | Array access, update and composition | See D. A working String operation does not establish an operation on arbitrary `[]a`. |

`format_int` in `lib/core-numeric.tup` appends bytes in two loops, constructs
`String` from each projected array, then uses `"-" + magnitude` for a negative
number. Only the last step is concatenation. `lib/core-string.tup` declares
`add(String, String)` with `internal.concat(a.0, b.0)`. The compiler checks
the selected wrapper and operand order before emitting `SSAConcatBytes`.

Reproduction at `5b08e07f`: in a loop copying `"AB"` into `array(Byte, 1)`,
read the second byte after packing. `out << b` prints 66. Replacing that
expression alone with `shl(out, b)` gives `PARSED_CALL_ARGS_UNSUPPORTED`;
`out.shl(b)` gives `PARSED_CALL_LOCAL_UNSUPPORTED`. Adding a local pure
`shl` that returns its input makes the operator type-check but fail with
`CGEN_UNSUPPORTED`. Never silently append in place of that selected body.

### Checked byte append and prepend

For a byte obtained by guarded indexing in an initialized loop, `out << b`,
`shl(out, b)` and `out.shl(b)` can now select the same core declaration.
`internal.append` takes the whole array and element in order. The checked
loop retains the selected result ID; the backedge uses the initializer's
array ID after checking shape and element identity. The compiler emits
`SSAAppendByte` for the verified implementation, not for a function name.
`TestArrayAppendNamedProvider` uses `push` and `TestMixedLoopRejectShiftOverload`
checks that an unrelated body is not replaced with an append. No general
array calling convention is implied. This loop path records two positional
operands, not omitted defaults, rest packs or conversions.

`TestArrayPrependNative` checks `>>`, direct `shr`, UFCS and a differently
named provider. A local `shl` implemented by `internal.prepend` inserts at
the front even when invoked with `<<`. Both directions use the same C
helper. A write that would replace a visible byte copies the live prefix
into a fresh buffer. This preserves aliases but makes repeated prepends
quadratic in bytes copied. Do not replace `format_int`'s two linear passes
with repeated prepends under this storage strategy.

- [ ] Evaluate front slack or a reversed builder before optimizing repeated
  prepends. Measure allocations and bytes moved, including live old views,
  empty input, reserved capacity and growth. Keep observable array order.

### Delegating byte updates

After a guarded byte read, `next = push(item: b, xs: out)` followed by
`(i + 1, next)` uses the same update as the inline step. The immutable
local is evaluated once, in statement order. The checked result retains the
provider's type; SSA carries the reservation's type. If a later check fails,
only the local's type survives for diagnostics, not the speculative update.
An immutable alias such as `alias = next` can carry that same value into
the next iteration, including through further aliases. Each alias reuses
the original SSA value. A later update may consume that value and the
same guarded byte, for example `twice = push(alias, b)`. Each update
uses the preceding result or an alias of it, and the final result must be
carried. This lowering does not cover branching or discarded updates.
The provider is selected using the semantic input type at each call;
the SSA array type stays fixed across the chain.

`twice = push(push(item: b, xs: out), b)` uses the same two updates as
its named equivalent. The inner call runs once. The enclosing call reads
that result directly, whether written as a receiver or a labeled argument.
This also works in the final step without a `twice` binding. Only the
array operand may be nested; the byte is still the guarded read.
The carried array can be aliased before or after the guarded read. The
byte is available only after that read succeeds. For example,
`start = out` and `item = b` let `push(start, item)` use the same array
and byte as `push(out, b)`. Further aliases preserve those values without
repeating the read or the update.

In a checked byte-array loop, a selected concrete module function can delegate
through other functions without introducing an array calling convention:

```
push = fn(xs: []Byte, item: Byte) []Byte { shl(xs, item) }
relay = fn(xs: []Byte, item: Byte) []Byte { xs.push(item) }
```

Each hop must forward both parameters to their corresponding slots in a
pure call. A relay may first bind immutable aliases of either parameter:

```
push[a] = fn(xs: []a, item: a) []a {
    source = xs
    shl(x: item, xs: source)
}
```

Each alias must extend a chain consumed by that call. Other statements
are not transparent, and the terminal intrinsic body must still be
statement-free. Concrete and generic relays retain written order
and labels: `shl(x: item, xs: xs)`, `shl(1: item, 0: xs)`, `shl(xs, x: item)`
and `xs.shl(x: item)` require the same exact array/element plan. Checked
byte-array loop updates use that plan too: `push(item: b, xs: out)` reads
`b` first but supplies `out` in formal slot zero. Neither path admits
conversions, defaults, packs or computed operands. An explicit return or a
terminal operator such as `xs << item` is also supported. Resolve each call
in its own lexical environment. Only the
final checked intrinsic determines insertion direction; a generic intrinsic
wrapper can terminate the chain. Reject cycles and unsupported bodies before
emission. Generalize this proof to ordinary array arguments and results once
their lifetime and calling conventions are defined; do not erase intermediate
computations merely because a function ends with a recognizable call.

Generic relays use the same one-hop proof at specialization. Resolve each
edge at its definition site with the concrete array input; prefer applicable
concrete declarations within that scope. A mixed chain must still end at a
verified implementation. Native coverage is limited to byte updates in
checked loops, not a general array ABI. Uninstantiated generic declarations
need no emitted body. Unused concrete declarations still face the primary
module coverage check until initialization and reachability are separated.

For named array parameters, direct and receiver calls contribute the same
argument slots to contextual inference, including captures. Check immediate
two-stage relay applications against the remaining slots without publishing
a synthetic flattened call. This is diagnostic support only. Generalize to
stored partial applications and runtime-valued arguments before lowering
them; never fold a typed operator as if it were literal arithmetic.

### Migration checks (no new syntax)

- [x] Classify supported `Int` and `String` parameter and result types from the resolved signature,
  independently of the body. Remove the use of `indexedParameterType` and
  `StringForward` as permission to pass a String. Test an unused parameter,
  two forwarding layers and a real reader; reject unrelated byte wrappers.
  Keep checking every reachable body and the ownership of each call separately.
- [ ] Give the core array operations discoverable declarations. Prefer generic
  Tuppence bodies over hidden fallbacks. Use a checked `internal` primitive
  for storage work that cannot be expressed in the language. Preserve the
  distinction between whole operands and field-zero storage projections.
  Specify borrow, result ownership and failure for each new operation.
- [ ] Exercise `<<`, direct `shl` and UFCS on one fixture. With the same visible
  providers, require the same selected declaration and bytes. In one scope
  prefer an applicable concrete byte overload to a generic; preserve lexical
  shadowing and UFCS home lookup. Check a different element type, a custom
  no-op body, ambiguity and an unsupported selected implementation. Remove
  the no-callee fallback only once the replacement covers its existing uses.
- [ ] If a primitive needs a bodyless declaration, associate its implementation
  with the resolved declaration, not the spelling. Keep intrinsic identity
  separate from any future foreign symbol, calling convention, link or load
  policy. No FFI syntax or project configuration is decided here.

## Lowering constraints

Evaluate initializers in source order except for unobservable pure optimizations.
Reserve unpublished storage once; initialize known slots directly, never by
repeated append, bounds or uniqueness checks. Publish only on success. A fill
is a single evaluation, not N evaluations. Track a managed initialized prefix
at exits (static count for straight-line stores, iteration index for loops).
Drop outstanding temporaries, initialized owners and allocation exactly once.
Do not require a temporary per slot. Transfer owned results; retain borrowed
ones as needed. Scalar tables need no per-store length updates; constants can
use static data or bulk copies. Distinguish immortal backing (especially string
literals) from ordinary ARC storage; sentinel versus tag is not settled.

Share element operations/layout metadata across length-specific type entries.
Keep semantic identity independent of location. Break recursive layout cycles
with indirection. Support caller-provided result storage, escape analysis,
configurable stack limits and per-alternative inline/boxed union representations.
Use absolute waste and size ratios together: test Byte | Int32, 512/1024-byte
alternatives, a rare large alternative and a homogeneous 1024-byte array.
A representation bit in a tag is an option, not a second semantic type.

Slices retain the backing owner, not an interior pointer alone. Consider compact
indices. On exclusive ownership, reclaim unused ends or recenter elements for
append/prepend. Preserve every live alias and account for managed slots outside
the visible range. See IR_OWNERSHIP.md for the prepare/write distinction.

## Ordered slices

- [x] A1. Direct, statement-free, nongeneric array returns (TestArrayResult,
  TestArrayInitIntegrity): explicit and contextual fixed/dynamic shapes,
  source-ordered literal elements, fixed counts and fill, typed empties. Record
  constructor evidence, not synthetic shl calls. Reject corrupt IR.
- [x] A2. Infer direct `_` array results and a single immutable binding returned
  by name. TestArrayInference and TestMixedArrayBinding check anonymous unions
  with ordered tuple fields. Deduplicate types, not values.
- [x] A2b. TestArrayElementContext: siblings do not constrain numeric literals.
  In an explicit union use a unique applicable member or an applicable lexical
  default, never branch order. TestArrayUnionRejectsNondefaultEvidence checks IR.
- [x] A3a. Nested literal rows, fixed dimensions and ragged arrays in this
  result subset (TestNestedArrayInit). No storage or layout implied.
- [x] A3b. TestArrayGenerator and TestArrayGeneratorIntegrity: check direct
  reservation and single-expression block returns (fixed and dynamic),
  named/implicit index, formals and pure scalar arithmetic. Preserve the
  capacity expression separately from the per-index expression. This is
  semantic IR, not a runtime capacity policy or a general block checker.
- [x] A3c. TestContextualArrayCalls, TestArrayLocalReturnAndUse and
  TestArrayCallEvidence: direct literal arguments and straight-line immutable
  literal locals/aliases in concrete calls and returns. Probe formal slots
  independently; retain source and constructors per use. Never replay computed
  array locals as templates. TestSingletonArrayBeforeCall covers parser fallback.
- [x] A3d. Straight-line immutable computed array literals: retain one initializer
  and refer to it through aliases, concrete calls and returns. Check the first
  applicable concrete use before defaulting an inferred result. Reject conflicting
  shapes. See [review fixtures](tup/ir/testdata/README.md) and TestComputedArrayIdentity.
- [x] A3e. Immutable local generators and reservations in straight-line bodies.
  Check at definition, retain one plan through aliases, concrete calls and returns.
  See `array_generator_*` fixtures and TestGeneratorLocalIdentity. Not execution.
- [x] A3f. Check otherwise unused computed literals in straight-line immutable
  bindings. Preserve call and return context through aliases; default only the
  unconsumed definitions. See `array_unused_*` fixtures.
- [x] A3g. Propagate concrete array shapes through ambiguous straight-line
  calls on shared computed bindings. Check chained constraints, aliases, source
  order, conflicts and unanchored ambiguity (`array_multiuse_*` fixtures).
- [x] A3h. Joint inference by intersecting viable concrete call shapes until
  stable. Preserve correlated arguments and report empty intersections. See
  `array_joint_*` and TestJointArrayUses. No exhaustive cyclic search.
- [x] A3i. Straight-line mutable array bindings initialized by literal,
  reservation or generator. Check replacement initializers against one type;
  aliases retain their snapshots. See `array_mut_*` and TestMutableArraySnapshots.
- [x] A3j. Reassign an existing mutable array from another local. Preserve
  source identity through subsequent assignments; instantiate reusable templates
  at the use. See `array_transfer_*` and TestArrayTransferIdentity.
- [x] A3k. Initialize a new mutable binding from a local value or template.
  Keep independent roots and preserve prior call constraints (`array_capture_*`,
  TestArrayCaptureRoots). No placeholder initializer or second evaluation.
- [x] A3l. Feed uniquely resolved concrete nested array calls to consumers.
  Keep each result edge in evaluation order; see `array_nested_call_*` and
  TestNestedArrayResultEdges. No outer-to-inner overload search.
- [x] A3m. Bind a uniquely resolved concrete array call to a fresh immutable
  local. Check uses, aliases and returns against its one producer
  (`array_call_local_*`, TestArrayCallLocalIdentity).
- [x] A3n. Initialize and reassign straight-line mutable arrays from concrete
  calls. Test self-rebinding, snapshots, mixed literal/call sequences, captures
  and fixed-type errors (`array_call_mut_*`, TestMutableArrayCallVersions).
- [x] A3o. Infer direct element binders in `[]t` and `[N]t` from concrete
  array arguments; check repeated terms, length, shape and operation contracts.
  Review `array_generic_*` and TestGenericArrayArguments.
- [x] A3p. Check literal/template arguments for direct generic array patterns
  and substitute matching array results in nested calls and local bindings.
  Review `array_apply_*` and TestGenericArrayLiteralResults.
- [x] A3q. Check direct array-valued calls in final expressions and final
  explicit returns, including forward chains of inferred direct returns
  (`array_direct_*`, TestDirectArrayCallReturns).
- [x] A3r. Infer later array producers before checking nested consumers,
  aliases and mutable assignments (`array_forward_*`, TestForwardArrayConsumers).
- [x] A3s. Check direct array returns in single-arm parameter guards,
  including declared array context and matching inferred shapes. Review
  `array_guard_*` and TestArrayGuardReturns.
- [x] A3t. Join distinct inferred array exits without retargeting literals
  (`array_join_*`, TestArrayGuardJoins). Retain the concrete fallback type.
- [x] A3u. Check explicitly declared unions of array results (`array_declared_*`,
  TestDeclaredArrayResults). Preserve unused alternatives and reject ambiguous literals.
- [x] A3v. Retain short-circuit guards over parameters and boolean literals,
  including nested single-arm guards leading straight to a return. Test
  `array_condition_*` and `TestArrayGuardConditions`. Keep union syntax unchanged.
- [x] A3w. Check immutable array bindings on nested single-arm paths to a
  return (`array_block_*`, `TestArrayGuardBlocks`). Keep aliases, shadowing
  and call producers scoped. Mutable block locals and general control flow
  remain separate work.
- [x] A3x. Contextual array operands for concrete declared tuple constructors
  `T(...)` and `T.new(...)` (`array_ctor_*`, `TestArrayConstructorOperands`).
  Preserve typed locals and adapt literal templates per use. This does not
  insert implicit wrapping of anonymous returns or specialize generic tuples.
- [x] A3y. Check `[N]T` to `[]T` at concrete function and constructor
  arguments. Preserve the fixed source and prefer an exact shape. No reverse
  conversion or element coercion.
- [ ] Follow up on generic slice formals and result contexts separately.
  Lower escaping views only once ownership and lifetime planning are available.
- [x] A3z. Check final concrete rest arguments, including empty packs, explicit
  selectors and same-tier fixed-arity preference for functions and constructors.
- [x] A3z.1. Reserve one final callable outside the pack for concrete calls.
  Accept callable parameters, named functions and parameter-returning blocks.
- [x] A3z.2. Check pure scalar trailing expressions including `|x| x * 2`
  and references to enclosing parameters. Preserve the selected providers.
- [x] Move pure scalar trailing arguments to shared generic closure checking
  (see `IR_PUNCHLIST.md`); keep `for` bodies on the loop path.
- [x] Check direct references and indirect invocation of concrete callable parameters.
- [ ] Check block statements, local captures,
  generic and inferred-export rest signatures, and lower pack storage in B.
- [x] Check dynamic single-element `<<`/`>>` in guarded generic bodies
  (`format_array_*`). `format_int` uses two checked `String([]Byte)`
  constructions and a backward copy. No storage policy is implied.
- [x] B1. Plan direct return initializers by element representation and source
  (`PlanArrayReturn`, `array_storage_*`). Bind logical counts with a supplied
  dynamic limit. Test publication and abandoned prefixes at every slot in
  `TestArrayStorage`. These are plan queries, not emitted cleanup or allocation.
- [x] B2. `PlanArrayLocals` schedules straight-line local initializers once at
  their evaluation sites. Transfers and snapshots keep producer identity;
  existing call results need no new construction. See `TestArrayLocalStorage`.
- [x] B3. `PlanArrayGuard` selects local constructions for the entered prefix
  of one guard. `array_storage_guard` and `TestArrayGuardStorage` distinguish
  outer-only, nested and sibling paths without replaying aliases.
- [x] B4. `PlanArrayExit` combines completed top-level and branch producers
  for a supplied sequence of guard outcomes. Preserve the escaping value;
  end other local lifetimes on fallthrough or return (`array_storage_exit`).
  These are logical releases, not backing-store frees or emitted ARC.
- [x] B5. `ArrayStoragePlan.PlanFailure` combines an unpublished destination's
  initialized prefix with reverse-order release of still-live local values.
  `array_storage_failure` and `TestArrayFailure` cover interrupted builds, not
  emitted control flow. No already-exited branch or spare slot is released.
- [x] B6. `PlanNestedFailure` handles nested array literals in local and
  return builds (including guards). Unwind from the innermost destination
  to the root, then release earlier locals. Index source operands, not copies
  of a fixed fill. See `array_storage_nested` and `TestArrayNestedFailure`.
- [x] B7. `PlanArrayArgumentFailure` handles interrupted array construction
  in a resolved non-rest call. Discard nested prefixes, then release earlier
  array temporaries by written position, not formal order. Borrowed locals
  and parameters stay live. Enclosing call and scope cleanup are separate.
  See `array_storage_arguments` and `TestArrayArgumentFailure`.
- [x] B8. For interrupted direct array arguments, `PlanArrayArgumentFailure`
  drops the initialized rest prefix before earlier fixed temporaries. Each
  packed entry takes its temporary or retains its borrowed source. See
  `array_storage_rest` and `TestArrayRestFailure`. This is a plan, not ARC.
  Array literals combined with a final callback still need call lowering.
- [ ] B9. Exercise actual early
  exits in loops before enabling reuse.
- [ ] C. Backing ownership, static data, views, layout decisions and C emission.
  Exercise alias retention, element destruction and overflow under sanitizers.
- [ ] D. Core length, indexing, with, shifts, slices, concatenation, reverse,
  multidimensional helpers and explicit string delegation. Exercise format_int at runtime.
- [ ] Stretch: mutable empty-array flow inference, broader proofs, compact strings.

From the repo root run make test-goldens test, then go test ./... -count=1
and go vet ./... in tup and tools/tupls. Probe both CLI modes on ../lib/core
from tup. Distinguish checking from execution. Use TUP_UBSAN=1 for C tests.
