# Core intrinsic punch list

The source of truth is `ir.IntrinsicSignatures()` in `tup/ir/intrinsics.go`.
The inventory covers 685 concrete signatures in 36 families. Each appears once
as a direct body in the tested core subset. This includes the 242 previously
empty bodies, nine bit casts, eight integer complements and byte length.

## How the pieces fit

```
eq?[Bool, Float16]: fn(a: Float16, b: Float16) Bool {
    internal.eq?(a.0, b.0)
}
```

The explicit spelling `internal.eq?[internal.BOOL, internal.F16, internal.F16](a.0, b.0)`
selects the same operation. `Bool` and `Float16` are library declarations, not
IR primitives. The compiler recognizes the storage of a single ordinal field.
A dynamic array of U8 wrappers is projected as a borrowed byte span (`BYTES`
is a backend label, not a new Tuppence type name).

1. Parse ordinary qualified calls. Use the installed owning function, not its
   spelling, to resolve each parameter index and its `.0` representation.
2. Match the name, storage inputs, result storage and fallibility against the
   registry. Context distinguishes the two float-to-integer bit casts. Check
   explicit selectors against the inferred signature. This is exact storage
   selection for direct bodies, not general nested call or cast resolution.
3. `IndexedProgram.Intrinsics` stores owner, ordered operand indices, signature
   and origin. `Valid` checks ownership, projections, signature, result and
   uniqueness. `Dump` prints the calls. Invalid operations produce diagnostics.
4. `cgen.TemplateFor` returns one typed helper per signature. `EmitIntrinsicBodies`
   emits just the lowered wrappers, not an executable or all functions. Helpers
   take already evaluated storage operands and write the output only on success.
   The prototype uses GNU C11, fixed-width integers, `_Float16`, overflow
   builtins, IEEE floating point, `memcpy` for bit casts and libm.

## Implementation checklist

- [x] Parse predicate members and dynamic byte-array tuple members.
- [x] Index nominal scalar wrappers and aliases; keep result-distinguished
  overloads separate. Check real fallible selectors against success types.
- [x] Validate every registered signature against actual core files and test
  explicit versus inferred calls, reversed operands, bad arity, unknown names,
  mismatched result, wrong field, wrong storage and corrupted snapshots.
- [x] Prepare C templates for every row. Compile/run smoke cases and verify
  error paths and representative edge cases. This is not exhaustive testing.

| Family | Overloads | Signature pattern | C coverage |
| --- | ---: | --- | --- |
| `add` | 25 | `N,N → N`; `M → left` | helper |
| `and` | 22 | `I,I → I`; `M → left` | helper |
| `bit_cast` | 9 | `F → signed/unsigned I; signed I → F (same width)` | helper |
| `checked_add` | 25 | `N,N → !N`; `M → !left` | helper |
| `checked_div` | 25 | `N,N → !N`; `M → !left` | helper |
| `checked_mod` | 25 | `N,N → !N`; `M → !left` | helper |
| `checked_mul` | 25 | `N,N → !N`; `M → !left` | helper |
| `checked_pow` | 22 | `I,I → !I`; `M → !left` | helper |
| `checked_sub` | 25 | `N,N → !N`; `M → !left` | helper |
| `compare_to` | 26 | `N,N or B,B → I64`; `M → I64` | helper |
| `concat` | 1 | `B,B → B` | stub only |
| `contains` | 1 | `B,B → BOOL` | helper |
| `div` | 25 | `N,N → N`; `M → left` | helper |
| `eq?` | 26 | `N,N → BOOL or B,B → BOOL`; `M → BOOL` | helper |
| `gt?` | 25 | `N,N → BOOL`; `M → BOOL` | helper |
| `gte?` | 25 | `N,N → BOOL`; `M → BOOL` | helper |
| `format_float` | 1 | `F64 → B` | caller buffer |
| `index` | 72 | `B,I → !U8`; `I,J → BOOL or !BOOL` | helper |
| `len` | 1 | `B → I64` | helper |
| `lt?` | 25 | `N,N → BOOL`; `M → BOOL` | helper |
| `lte?` | 25 | `N,N → BOOL`; `M → BOOL` | helper |
| `matches?` | 1 | `B,B → BOOL` | stub only |
| `mod` | 25 | `N,N → N`; `M → left` | helper |
| `mul` | 25 | `N,N → N`; `M → left` | helper |
| `neg` | 7 | `signed I or F → same` | helper |
| `not` | 8 | `I → I` | helper |
| `or` | 22 | `I,I → I`; `M → left` | helper |
| `pow` | 25 | `N,N → N`; `M → left` | helper |
| `repeat` | 1 | `B,I64 → B` | stub only |
| `shl` | 15 | `I,I64 → I`; `M → left` | helper |
| `shr` | 15 | `I,I64 → I`; `M → left` | helper |
| `slice` | 1 | `B,I64,I64 → B` | stub only |
| `sub` | 25 | `N,N → N`; `M → left` | helper |
| `to_int` | 4 | U64 or float → I64; truncate toward zero, clamp overflow, NaN → 0 | helper |
| `widen` | 33 | exact numeric widening only | helper |
| `xor` | 22 | `I,I → I`; `M → left` | helper |

`N`: signed/unsigned 8/16/32/64-bit integers or 16/32/64-bit floats;
`I`, `J`: independently selected integers; `F`: any float; `B`: byte span. Repeated letters
require equal storage. `!` means fallible, not exceptions. Current Int is I64.

`M` adds both operand orders between Int and every other integer identity.
For shifts, `I,I64` already covers one direction, so only the reverse is new.
Regenerate `lib/core-int-mixed.tup` from `tup/` with `go generate ./cmd/genmixed`.
It also supplies same-type checked integer power. For wrap, checked failure,
division, remainder and shift rules see SPECIFICATION.md, “Core integer operations
with Int”. The GNU C11 prototype uses arithmetic signed right shift and two’s
complement integer conversions. No intermediate signed overflow is required.

`format_float` uses caller-owned `tu_float_buffer` storage and returns a span
valid until that buffer is reused or destroyed. It never borrows a pointer to a
local temporary or static scratch space. The C prototype uses `%g` with 17 significant digits for Float64, adds `.0` for integral decimal
text, and spells special values `NaN`, `Inf`, `-Inf`. It expects C numeric
locale conventions and rejects incompatible output. This is not a shortest
representation algorithm. `TestFloatStringBodies` exercises the shared Float64 body.
Float16 and Float32 delegate after widening, so the decimal representation
may expose more digits than a shortest source-width conversion.

## Remaining decisions and tests

- [ ] Replace the three byte-result stubs (`concat`, `repeat`, `slice`) only
  after defining ownership, allocation failure, negative counts, slice bounds
  and retention of backing arrays. Test ARC balance and invalid sizes.
- [ ] Specify `matches?` pattern syntax and invalid-pattern behavior. Do not
  substitute byte equality for matching.
- [ ] Settle unordered floating three-way comparison
  and checked nonfinite results. The provisional C ABI returns `TU_POLICY` on
  unresolved cases; **never** treat that as success, an exception or a trap.
  `TU_ERROR` is a checked failure, not yet a concrete runtime error payload.
  `TU_OK` alone makes `*out` available. Unchecked division by zero returns zero.
- [x] Match all six fallible `Numeric` requirements for every integer width.
- [ ] Reconcile floating `checked_pow` and exponent
  types with the actual overloads. Review inconsistent bit-index `!Bool` versus `Bool` results.
- [ ] Support non-tail intrinsic uses and non-formal inputs, storage constructors,
  arbitrary result wrapping and target-dependent Int selection. Test ordinary
  named calls and aliases separately; no implicit cross-representation casts.
- [ ] Bootstrap the rest of core. `core-nil.tup` uses the special `@false`
  annotation and exports `Nil()`; `core-numeric.tup` needs exported bounded
  functions with default arguments and whole-body checking. Do not exclude these files in normal builds.
- [ ] Decide whether result-less `fx` permits an empty body and yields `nil`.
  Keep value-returning empty bodies invalid. No placeholder trap or ARC unwind.

## Reproduce from `tup/`

```sh
go test ./compiler -run 'TestCoreIntrinsics|TestIntrinsic|TestInternalAlias' -count=1 -v
TUP_UBSAN=1 go test ./cgen -count=1 -v
```

The compiler fixture collects the real `bool`, `byte`, `float*`, `int*`,
`uint*` and `string` files under a temporary module prefix. It is deliberately
not a claim that the entire prolog or the ordinary language backend works.