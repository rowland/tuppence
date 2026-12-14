# Core intrinsic punch list

The source of truth is `ir.IntrinsicSignatures()` in `tup/ir/intrinsics.go`.
The inventory covers 260 concrete signatures in 32 families. Each appears once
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
| `add` | 11 | `N,N → N` | helper |
| `and` | 8 | `I,I → I` | helper |
| `bit_cast` | 9 | `F → signed/unsigned I; signed I → F (same width)` | helper |
| `checked_add` | 11 | `N,N → !N` | helper |
| `checked_div` | 11 | `N,N → !N` | helper |
| `checked_mod` | 11 | `N,N → !N` | helper |
| `checked_mul` | 11 | `N,N → !N` | helper |
| `checked_sub` | 11 | `N,N → !N` | helper |
| `compare_to` | 12 | `N,N or B,B → I64` | helper |
| `concat` | 1 | `B,B → B` | stub only |
| `contains` | 1 | `B,B → BOOL` | helper |
| `div` | 11 | `N,N → N` | helper |
| `eq?` | 12 | `N,N → BOOL or B,B → BOOL` | helper |
| `gt?` | 11 | `N,N → BOOL` | helper |
| `gte?` | 11 | `N,N → BOOL` | helper |
| `index` | 1 | `B,I64 → !U8` | helper |
| `len` | 1 | `B → I64` | helper |
| `lt?` | 11 | `N,N → BOOL` | helper |
| `lte?` | 11 | `N,N → BOOL` | helper |
| `matches?` | 1 | `B,B → BOOL` | stub only |
| `mod` | 11 | `N,N → N` | helper |
| `mul` | 11 | `N,N → N` | helper |
| `neg` | 7 | `signed I or F → same` | helper |
| `not` | 8 | `I → I` | helper |
| `or` | 8 | `I,I → I` | helper |
| `pow` | 11 | `N,N → N` | helper |
| `repeat` | 1 | `B,I64 → B` | stub only |
| `shl` | 8 | `I,I64 → I` | helper |
| `shr` | 8 | `I,I64 → I` | helper |
| `slice` | 1 | `B,I64,I64 → B` | stub only |
| `sub` | 11 | `N,N → N` | helper |
| `xor` | 8 | `I,I → I` | helper |

`N`: signed/unsigned 8/16/32/64-bit integers or 16/32/64-bit floats;
`I`: any of those integers; `F`: any float; `B`: byte span. Repeated letters
require equal storage. `!` means fallible, not exceptions. Current Int is I64.

## Remaining decisions and tests

- [ ] Replace the three byte-result stubs (`concat`, `repeat`, `slice`) only
  after defining ownership, allocation failure, negative counts, slice bounds
  and retention of backing arrays. Test ARC balance and invalid sizes.
- [ ] Specify `matches?` pattern syntax and invalid-pattern behavior. Do not
  substitute byte equality for matching.
- [ ] Settle unchecked integer overflow, zero remainder divisor, negative or
  overflowing shifts, negative integer exponents, unordered three-way comparison
  and checked nonfinite results. The provisional C ABI returns `TU_POLICY` on
  unresolved cases; **never** treat that as success, an exception or a trap.
  `TU_ERROR` is a checked failure, not yet a concrete runtime error payload.
  `TU_OK` alone makes `*out` available. Unchecked division by zero returns zero.
- [ ] Reconcile `BaseNumeric` checked signatures, `checked_pow` and exponent
  types with the actual overloads. Review bit index widths and `!Bool` variants.
- [ ] Support non-tail intrinsic uses and non-formal inputs, storage constructors,
  arbitrary result wrapping and target-dependent Int selection. Test ordinary
  named calls and aliases separately; no implicit cross-representation casts.
- [ ] Bootstrap the rest of core. `core-nil.tup` uses the special `@false`
  annotation and exports `Nil()`; `core-numeric.tup` contains a generic alias
  the parser does not accept. Do not exclude these files in normal builds.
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
