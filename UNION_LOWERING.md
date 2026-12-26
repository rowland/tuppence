# Lowering union values

Design checkpoint U0, baseline `7467869`. [IR_MIGRATION](IR_MIGRATION.md)
owns the order of work. This document supplies examples and exit tests, not
a second implementation queue. [Language semantics](SPECIFICATION.md#union-declarations)
are independent of the [storage contract](IR_OWNERSHIP.md#7-union-and-array-representation).

## One value through the stages

Target program. At `7467869`, the driver accepted this file with `-s` and
`-t` (partial checks). `-c` stopped at `main` with `CGEN_UNSUPPORTED` for
the entry result. No executable was produced. This does not establish that
all three semantic results are closed today:

```tuppence
Negative = error ()
TooLarge = error ()

check = fn(n: Int) !Int {
    if n < 0 { return Negative() }
    n
}

validate = fn(n: Int) !Int {
    value = try check(n)
    if value > 100 { return TooLarge() }
    value
}

main = fx() !Int {
    try validate(1)
    debug(42)
    validate(-1)
}
```

1. **M2.** Resolve `A = Int | Negative` for `check` and
   `B = Int | Negative | TooLarge` for `validate` and `main`. These letters
   abbreviate resolved sets, not additional nominal declarations. Only the
   escaping errors contribute. No physical tags or failure flags in signatures.
2. **M3.** Bind `check(n)` once. The normal definition `value` is `Int`;
   the other edge returns `Negative` in `B`. No binding is produced by an
   all-error operand. Check the remaining source for independent diagnostics
   even if it cannot execute. Preserve source spans for refusals.
3. **M4.** One concrete `check` serves both calls. For `Box[a] = type(value: a)`,
   `Box(check(n))` demands `Box[A]`, not a product per runtime member.
   `Box(value)` demands `Box[Int]`. Even a singleton union of `Int` is a
   different argument from `Int`. Never construct a product from an open marker.
4. **M5.** Turn region exits into edges or function returns. Below, block
   parameters are the narrowed views of the tested definition. Notation is
   illustrative; `inject` takes a concrete value, `widen` a covered union.

```text
check(n):
    branch n < 0 -> bad, ok
bad: return inject Negative() into A
ok:  return inject n into A

validate(n):
    a = call check(n)
    partition a by {Int} -> next(i: Int), propagate(e: Negative)
propagate(e): return inject e into B
next(i): branch i > 100 -> high, done
high: return inject TooLarge() into B
done: return inject i into B

main():
    b = call validate(1)
    partition b by {Int} -> continue, leave(errors: Negative | TooLarge)
leave(errors): return widen errors into B
continue: perform debug(42); return call validate(-1)

runtime entry:
    result = call main()
    partition result by {Int} -> exit(status), else exit(1)
```

5. **M6.** For this example a by-value carrier can use a 32-bit logical
   member tag and aligned `I64` storage. Both errors are empty. The false
   edge in `validate` can forward the member with no payload access if the
   layouts agree. The success edge reads the integer only after the test.
   Storage SSA states tests, reads, writes, calls and cleanup explicitly;
   C emission must not reconstruct the source semantics. Expect `42` once,
   no stderr and status 1. Change the first argument to `101`: no output,
   status 1. Change only the last argument to `7`: `42` once, status 7.
   Test both outcomes of the same generated producer with a runtime input
   harness as well as source constants. Inspect unoptimized IR for one call
   per reached site; output alone cannot prove a pure producer ran once.

## Partition and verification

A union is the allowed set, not a nested runtime wrapper. Preserve its
semantic identity through assignment and widening. On a type test, intersect
incoming possibilities with the accepted set and pass the remainder on the
other edge. A singleton narrowed view may expose the concrete member; a
singleton *signature* does not grant implicit extraction. Empty edges are
unreachable, not unknown. For ordered switches subtract only fully covered
alternatives; preserve source order for value tests. Keep `any` symbolic.

`try` separates errors from non-errors, never true from false. For `!Nil`,
`Nil` continues and maps to status zero at entry. For `!Int`, success `1`
must continue even though an unhandled error also gives process status 1.
A discarded call does not propagate. `||` uses ordinary truth rules.

Start with a direct comparison for one success alternative, ignoring the
reference bit. For a known outcome omit the test. For several alternatives
compare the smaller useful set or group identical actions. A descriptor
flag is a fallback, not a mandatory memory access. Do not reserve an error
bit. An exhaustive dispatch is needed only when behavior requires it.

Reject an inadmissible injection, an uncovered widening, a projection proved
for a different SSA definition, a missing predecessor proof, an overlapping
or incomplete partition, or a changed effect order. After a join, retain only
facts proved on every incoming edge. Test aliases, reversed member order,
same-width distinct nominal wrappers, and an invalid sibling after a valid
prefix. Publish no partial executable. A diagnostic must identify the failed
stage, not blame a valid entry signature for unavailable storage lowering.

## Member transfer

After specialization close the reachable runtime inventory, including
metadata dependencies. Assign deterministic dense indices independent of
request order; never use source `TypeID` values as table offsets. A logical
tag is `(index << 1) | isReference` with unsigned 32-bit encoding. The index
identifies the concrete member, not its enclosing union or its layout.
Use [the overflow rules](IR_OWNERSHIP.md#5-type-table-and-layout-descriptors).

Plan layouts per use (local, field, array element or ABI position). Record
size, alignment, tag representation and one variant per member: `Empty`,
`Inline(layout)` or `Indirect(layout)`. At a tag-only boundary use a canonical
payload convention; otherwise both sides must know their layouts. A type
index and reference bit cannot distinguish two inline field orders.

For each possible member, plan **representation** and **ownership** together
but do not infer one from the other. Use source and destination layouts,
source liveness, available ownership and required lifetime. Reuse a plan
only when these obligations agree. Select one complete action per member:

| Source → destination | Required evidence or work |
| --- | --- |
| Empty → empty | Preserve member index; no payload read. |
| Inline → inline | Prove compatible bytes or repack logical fields. |
| Inline → indirect | Provide aligned backing storage valid for the destination lifetime; initialize it before publishing the reference. |
| Indirect → inline | Read while backing storage is live; move only from an exclusively consumable source, otherwise copy as required. |
| Indirect → indirect | Prove compatible layout, lifetime and ownership before reuse; otherwise materialize a compatible destination. |

Update the reference bit, not the member index, if indirection changes.
Identical bytes do not cancel retain/drop obligations. Group equal actions;
if all transfers are identical, no second discrimination is necessary.
Otherwise dispatch on the error edge only. A cheap success path and bespoke
error handling are compatible.

### Three functions, one owned message

Let `FileError = error(code: Int, message: String)`. Assume an owned string
buffer, a consuming transfer, an exclusively owned box and no surviving
aliases. These are explicit test conditions, not universal layout rules.

- **Reader** returns `FileError` inline. Its result now owns the message;
  the reader does not also destroy the moved field.
- **Parser** propagates it in a different union with indirect `FileError`.
  Allocate backing storage that outlives the parser frame. Move the code and
  message into it, mark the source consumed, set the reference bit and
  transfer the box to the caller. No pointer into a dead stack frame.
- **Driver** propagates into an inline result. Move the fields out before
  releasing the empty shell, without dropping the moved message. Clear the
  reference bit. The final owner drops the message exactly once, including
  when entry silently discards the error.

Repeat with a shared box or a live borrowed source: do not steal its fields
or free its shell. Obtain an independent ownership right for the destination
(e.g. retain a shareable buffer); the original owner keeps its cleanup.
Reject an escaping borrow with no legal transfer. On interrupted construction
clean only initialized destinations and still-owned sources. Runtime failure
remains distinct from a returned application error. Test cleanup counts and
lifetimes, not merely the final status. M6 must refuse unimplemented plans;
M7 must demonstrate this trace and its reverse natively.

### Generated operations

Demand private helpers by operation and relevant layouts, member semantics,
ownership contract and ABI. Inline trivial work; share only equivalent
implementations. No mandatory per-type function-pointer table. Helper edges
participate in reachability. User overloads cannot replace storage cleanup.
Future semantic derivation such as `string` instead needs a declaration-site
policy for visible overloads, defaults, ambiguity, recursion, privacy and
`Stringer` satisfaction. No automatic functions for raw descriptors, no
codec by implication and no automatic error reporting.

## Capability ledger

Baseline `7467869`. Each cell is a **proof still required** at that stage,
not a claim of support. Record a test or commit when discharged. Existing
straight-line entry behavior is a regression control, not a dynamic proof.

| Case | Semantic result | Checked operand | Value SSA | Storage | Native proof | Negative control |
| --- | --- | --- | --- | --- | --- | --- |
| Singleton / alias | M2 exact key | M3 narrow | M5 edge | M6 elide | same payload | implicit extraction |
| Empty / scalar union | M2 closed set | M3 inject | M5 join | M6 inline | both arms | forged tag |
| Arguments, returns, forwarding | M2 coverage | M3 widen | M5 calls | M6 ABI | two modules | missing alternative |
| `try` and entry | M2 escaping set | M3 partition | M5 early exit | M6 adapter | traces above | truth substitution |
| Type switch | M2 narrowed set | M3 subject | M5 ordered edges | M6 simple tests | one evaluation | stale proof |
| Generic use | M2 canonical product | M4 demand | M5 concrete call | M6 supported payloads | reuse across callers | open key |
| Mixed scalar widths | M2 nominal IDs | M3 members | M5 same operations | M7 layouts | round trip | wrong alignment |
| Owned errors / tuple fields | M2 field types | M3 projection | M5 exits | M7 conversion | cleanup trace | double drop |
| Arrays / recursion | M2 finite construction | M3 indexing | M5 loop edges | M7 stride and lifetime | nested values | dangling borrow |
| `any` | M2 universal type | M3 symbolic tests | M5 partition | deferred open ABI | deferred dispatch | guessed universe |

Full switch execution, arbitrary generic bodies, indirect payloads and open
`any` execution are not M6 exit conditions. Track their limits here rather
than broadening a backend proof. M6 retires the static-only entry tracker;
M7 retires the scalar-only layout restriction, not the semantic verifier.
