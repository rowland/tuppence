# Reviewing semantic changes

[Seeded mutual returns](output/success/recursive_result.txt) share both
errors; the [negative control](output/error/recursive_result.txt) cannot
return the union as a plain payload.

[Unseeded recursive forwarding](output/error/result_cycle.txt) needs an
[explicit result](output/success/result_cycle.txt) to break the dependency.

[Fallible entry](output/success/entry_result.txt) shows the error escaping a
statement `try`; the [negative case](output/error/entry_result.txt) rejects
a different nominal success type. Native status tests live in `compiler/entry_result_test.go`.

[Constant expressions](output/success/constant_expression.txt) cover enum
aliases, folded fields, generic and nested defaults. The [cycle](output/error/constant_expression.txt)
must not publish a partially resolved signature.

[Named defaults](output/success/named_defaults.txt) bind a forward name and
a type member; the [negative case](output/error/named_defaults.txt) rejects
a mutable source.

[Enum defaults](output/success/enum_defaults.txt) show omission and explicit
replacement. The [negative case](output/error/enum_defaults.txt) supplies a
member of a different enum with the same integer value.

[Required values](output/success/required_value.txt) contrast with
[no-value bindings and arguments](output/error/required_value.txt): compare
`try read(e)` with `try fail(e)` and one returning arm with two.

[Inline conditionals](output/success/conditional_argument.txt) pass only
continuing values to the consumer. [Word-only failures](output/error/conditional_argument.txt)
reject an error-valued arm and an implicit `Nil`. A conditional with no
continuing arm has no argument type; it receives `BODY_ARGUMENT_NO_VALUE`.

[Omitted else](output/success/nil_initializer.txt) shows `observe[Word | Nil]`
versus `observe[Nil]` after an explicit return. A [Word-only consumer](output/error/nil_initializer.txt)
rejects both arguments before fallback.

[Conditional initializers](output/success/conditional_initializer.txt) show
`observe[Word | Problem]` versus `observe[Word]` for an error value versus
an explicit return. [Concrete consumer](output/error/conditional_initializer.txt)
rejects only the union argument.

[Nested returns](output/success/nested_branch_exit.txt) collect an early
`try` error and an inner guard result in one arm. [Sibling scope](output/error/nested_branch_exit.txt)
rejects a read of that arm's local from the other arm.

[Multiple return paths](output/success/branch_exit.txt) combine a guard
and a complete conditional before specialization. A [mismatched reachable
arm](output/error/branch_exit.txt) blocks the dependent product.

[Generic constructor transfers](output/success/generic_transfer.txt)
share a `Box[Word]` product after propagation. [Rejected fields and type
arguments](output/error/generic_transfer.txt) block construction.

[Concrete constructor transfers](output/success/constructor_transfer.txt)
compare `Pair(...)` and `Pair.new(...)`. [Without propagation](output/error/constructor_transfer.txt)
both reject the remaining union and withhold dependent specializations.

[Nested transfers](output/success/nested_transfer.txt) retain the selected
inner call as the next producer; a [rejected argument](output/error/nested_transfer.txt)
blocks both the enclosing generic call and the downstream constructor.

[Argument transfers](output/success/argument_transfer.txt) pass only the
continuing `Word` to `keep`; `Other` escapes before the call. [Without
`try`](output/error/argument_transfer.txt) the argument still includes `Other`.

[Initializer transfers](output/success/initializer_exit.txt) distinguish a
handled `Problem` from the `Other` returned by the fallback. `try` propagates
`Other` and binds a `Word`. [Without narrowing](output/error/initializer_exit.txt),
`keep` rejects the union and the dependent constructor is withheld.

[Scalar fallbacks](output/success/scalar_fallback.txt) retain two tests in
[the checked body](snapshot/success/scalar_fallback.txt). The last call
supplies its result without testing it. [A pure caller](output/error/scalar_fallback.txt)
cannot hide an effectful call in the fallback.

Compare [a closed union result](output/success/result_dependency.txt) with
[a rejected producer](output/error/result_dependency.txt). In the latter
[snapshot](snapshot/error/result_dependency.txt), only the independent
`Box(w)` installs a concrete constructor.

Compare [equal array unions](output/success/array_union_identity.txt) with
[a changed extent](output/error/array_union_identity.txt). Alternative order
is immaterial; replacing a dynamic array with a fixed one changes the type.

Compare [bound and inline call results](output/success/call_value.txt) with
[incompatible nominal consumers](output/error/call_value.txt). Both wrappers
use U8 storage; only the inline argument has a nested producer edge.

For immutable integer operands, compare [direct and bound arithmetic](output/success/integer_template_operands.txt)
with the [template zero divisor](output/error/integer_template_operands.txt).
The success snapshot records direct reads in source order, not expanded initializers.

Read **`output/`** first. Each golden shows the original Tuppence with
`# =>` annotations from the checked program. Comments without the arrow are
part of the input, not compiler evidence. Line numbers refer to the original
`.tup` file. A step names the result of a nested call. These tests check
semantics, not execution, allocation or lifetime.


[Untyped integer folding](snapshot/success/integer_fold.txt) shows two uses of one
immutable expression and a folded return. [Zero divisor](output/error/integer_fold.txt)
points to the divisor expression. [Positional bindings](snapshot/success/integer_fold_breakout.txt)
fold each initializer before binding; [both errors](output/error/integer_fold_breakout.txt)
use the original environment, including the earlier `z`.

[Initialized loops](output/success/checked_loop.txt) show the carried slots and
zero-based projection. A [step mismatch](output/error/checked_loop.txt) publishes no loop or calls.

[Terminal conditional](output/success/checked_conditional.txt): the
[snapshot](snapshot/success/checked_conditional.txt) lists the comparison,
true arm and false arm in that order, not as three eager operations. Compare
[an effectful comparison in a pure function](output/error/checked_conditional_effect.txt).
[Parameter comparisons](output/success/parameter_comparisons.txt) cover swapped and
repeated `Int` operands in a guard and a terminal equality test. See the
[checked calls](snapshot/success/parameter_comparisons.txt) and
[rejected effectful guard](output/error/parameter_comparisons_effect.txt).
For `>` and `==`, compare [selected predicates](output/success/terminal_predicates.txt)
with [effectful equality](output/error/terminal_predicates.txt).
For terminal `||` and `&&`, see [both comparisons](output/success/short_circuit.txt),
the [ordered plans](snapshot/success/short_circuit.txt), and
[independent effect diagnostics](output/error/short_circuit.txt).
For a no-else guard, compare the [explicit return and normal result](snapshot/success/scalar_guard.txt)
with [both comparison effects on a rejected body](output/error/scalar_guard.txt).
For computed locals before a guard, follow the [ordered prefix and definition links](snapshot/success/scalar_guard_prefix.txt)
through the comparisons and returns, or see [an unused binding](output/error/scalar_guard_prefix.txt).
For consecutive guards, compare [definitions across guards](snapshot/success/scalar_guard_sequence.txt)
with [a rejected sequence](output/error/scalar_guard_sequence.txt).
[A rejected write](output/error/local_reassignment.txt) leaves the original
array visible to the scalar return check.
[An undefined initializer](output/error/invalid_dependency.txt) reports the
missing name once, not the subsequent multiplication or subtraction.


[Checked straight-line body](output/success/checked_body.txt): compare the
[ordered snapshot](snapshot/success/checked_body.txt) for the two equal-valued
bindings, their distinct uses, parameter slots and terminal call. Compare
[effects and unused results](output/error/body_effects.txt) with its
[diagnostic snapshot](snapshot/error/body_effects.txt). These checks precede
entry lowering. Compare [computed locals](output/success/checked_computed.txt)
and [their linked operations](snapshot/success/checked_computed.txt) with the
[wrong nominal type](output/error/checked_computed.txt), despite equal storage.
The same fixture checks a bad read after a rest call and effect diagnostics
alongside invalid scalar results. No rejected prefix is executable.
[Nested calls](snapshot/success/checked_nested.txt) evaluate in source order
before formal mapping; [nested effects](output/error/checked_nested.txt) are
still rejected in a pure caller.
[Infix arithmetic](output/success/runtime_infix.txt) uses the same nested
[call plans](snapshot/success/runtime_infix.txt) and rejects an
[effectful operator in a pure caller](output/error/runtime_infix.txt).

[Local literal templates](output/success/local_templates.txt) compares single
assignments with a flat positional breakout. The [snapshot](snapshot/success/local_templates.txt)
links each use to its function, definition and initializer. Compare the
[rejected calls](output/error/local_templates.txt) for category, order and
arity. `compiler/TestBodyLocalTemplate*` checks the selected plans separately.
Compare [nested template reads](output/success/lexical_templates.txt) with
their [definition owners](snapshot/success/lexical_templates.txt) and
[wrong-type and late bindings](output/error/lexical_templates.txt).

## Unit-to-fixture audit

The `gap_` cases add 57 accepted programs and 105 diagnostic programs to
the original 291. Start with these comparisons in `output/` or `multi/`:

| Fixture family | What to verify | Earlier Go tests |
| --- | --- | --- |
| `gap_tuple_` | Recursive applications, bounds, constructor inference, omitted defaults, ordinal and named results in logical order | `compiler/generic_tuple`, `ir/nested_literal_tuple_body`, `ir/numeric_tuple_body` |
| `gap_bound_` | Field chains, composition, open helpers, method providers, guards, loop-carried types, fallibility and index fallback | `compiler/contracts`, `bounded_calls`, `bounded_method`, `carried_loop`, `bounded_index` |
| `gap_call_`, `gap_signature_`, `gap_selector_`, `gap_index_` | Actual argument slots, currying, overload tiers, deferred bracket interpretation and private/local duplicate formals | `ir/omitted_default_call`, `bounded_selector`, `compiler/indexed_call` |
| `checked_switch` | Ordered integer alternatives, checked regions and rejection | `ir/checked_switch`, `compiler/switch_regions` |
| `gap_truth_`, `gap_storage_`, `gap_switch_`, `gap_export_` | Truth dispatch, intrinsic operand and result types, shadowing and exported constructors | `compiler/truth`, `intrinsics`, `numeric_switch`, `empty_export` |
| `gap_literal_` | Signed and unsigned limits, union element choices, row lengths, capacity and generator scope | `compiler/array_context`, `array_init` |
| `gap_module_`, `gap_origin_` | Relative imports, visibility, alias collisions, rollback, diagnostic order and source positions in interpolations and processor headers | `ir/parsed_selective_*`, `parsed_module_inline_import`, `*_provenance` |

Measured on the same compiler and review formatter, the original fixtures
reach 58.6% of IR statements and the expanded suite reaches 78.4%. Of 9,391
statements hit by non-fixture compiler and IR tests, 3,266 were absent from
the original suite and 1,179 remain absent. This counts instrumented blocks
weighted by statement count, not distinct behaviors. It includes semantic
queries used to annotate the output. Reproduce from `tup/` with a scratch `$D`:

```sh
go test -count=1 -coverpkg=./ir -coverprofile="$D/unit" ./compiler ./ir -skip '^TestIR(Multi)?Fixtures$'
go test -count=1 -coverprofile="$D/before" ./ir -run '^TestIR(Multi)?Fixtures$' -skip '^TestIR(Multi)?Fixtures$/.*/^gap_'
go test -count=1 -coverprofile="$D/after" ./ir -run '^TestIR(Multi)?Fixtures$'
```

Compare hit blocks by file and source range, counting repeated hits once.
The largest remaining differences are snapshot validation, call plans,
lookup and explicit contracts. Keep deliberately corrupted IR, synthetic
lookup environments, prolog configuration and API-only binding plans in Go.
Do not assume every remaining branch is synthetic. In particular, guard and
loop acceptance does not provide a trace of the control flow. Negative cases
pin the current diagnostic rather than endorsing an implementation limit.

| Question | Annotated golden |
| --- | --- |
| Which exit constructs which length? | [Declared alternatives](output/success/array_declared_guard.txt) |
| Did the fallback change the literal's type? | [Inferred union](output/success/array_join_default.txt) |
| Is the same literal constructed in two contexts? | [Template](output/success/array_literal_templates.txt) |
| Do the alias and original share one evaluation? | [Computed array](output/success/array_computed_alias.txt) |
| Which version did each call consume? | [Mutable snapshot](output/success/array_call_mut_snapshot.txt) |
| What did the inner call pass on? | [Nested calls](output/success/array_apply_chain.txt) |
| Where did checking fail? | [Ambiguous literal](output/error/array_declared_ambiguous.txt) |

Run `make test-ir-goldens` at the repository root. The same tests compare the
full debug dump and formatted diagnostics under `snapshot/`. Multi-file cases
keep `golden.txt` and `snapshot.txt` together in `multi/`. Negative cases
also pin diagnostic codes beside the source. Update mode writes both views
only after checking the program, diagnostic status and expected codes.

## Detailed fixture index

The links to raw dumps below are for investigating internal representations.
Use the same filename under `output/` for the annotated source.

## Declared unions of array returns

Start with [subset](input/success/array_declared_subset.tup) and its
[dump](snapshot/success/array_declared_subset.txt). `result` retains both lengths;
`array_tail` is just the pair. Compare [two exits](input/success/array_declared_guard.tup)
and [forwarding a subset](input/success/array_declared_subset_call.tup).

- Compare `array_declared_default` and `reverse` with `range`: ordinary Int
  can break an element tie, but one alternative must fit the whole literal.
- `empty`, `typed`, `alias`, `generator`, `computed`, `template`, `local`,
  `parameter` and `call` show the difference between constructing and
  returning an existing array.
- [Shape tie](input/error/array_declared_shape_tie.tup), `ambiguous` and
  `empty_tie` need an explicit type. `no_fit`, `length`, `wrong_guard`,
  `wrong_local`, `wrong_call`, `scalar`, `scalar_call` and
  [partial call](input/error/array_declared_partial_call.tup) show mismatches.

## Inferred unions of array returns

Compare [default](input/success/array_join_default.tup) with its
[dump](snapshot/success/array_join_default.txt): the guard constructs `[]Int`,
`array_tail` identifies `[]Small`, and `result` names their union.
[Reversed exits](input/success/array_join_reverse.tup) have the same alternatives;
[opposite orders together](input/success/array_join_order.tup) share a union ID.

- Shapes: [fixed lengths](input/success/array_join_shapes.tup), [aliases](input/success/array_join_alias.tup),
  [same shape](input/success/array_join_same.tup), [union elements](input/success/array_join_mixed.tup).
- Values: [parameter guards](input/success/array_join_parameter.tup), [parameter fallback](input/success/array_join_fallback.tup),
  [local](input/success/array_join_local.tup), [calls](input/success/array_join_calls.tup), [forward](input/success/array_join_forward.tup).
- Errors: [empty](input/error/array_join_empty.tup), [range](input/error/array_join_range.tup),
  [parameter fallback](input/error/array_join_param_range.tup), [declared](input/error/array_join_declared.tup),
  [earlier consumer](input/error/array_join_consumer.tup), [later consumer](input/error/array_join_later.tup),
  [call fallback](input/error/array_join_call_consumer.tup), [wrapper](input/error/array_join_wrapper.tup).

## Rest parameters and overloads

Compare [fixed first](output/success/rest_overlap_pair.txt), [rest first](output/success/rest_overlap_reverse.txt),
[explicit selection](output/success/rest_overlap_explicit.txt), [two custom constructors](output/success/rest_overlap_custom.txt)
and [a generated field constructor](output/success/rest_overlap_generated.txt).
`rest args: 0` is a real empty pack; no pack means fixed arity. The overload
line identifies the winning declaration. See [required prefix](output/success/rest_overlap_prefix.txt),
[export](output/success/rest_overlap_export.txt), [body argument](output/success/rest_overlap_body.txt),
[wrong element](output/error/rest_overlap_bad.txt) and [unresolved tie](output/error/rest_overlap_tie.txt).

## Generic closures

[The same multiplication](output/success/closure_equivalent.txt) compares a
named generic reference with explicit and implicit trailing closures. The
open declaration may still say `result pending`; the call shows the checked
specialization. Compare [one tuple](output/success/closure_pair.txt),
[two arguments](output/success/closure_multi.txt), [renaming](output/success/closure_rename.txt)
and [ignored fields](output/success/closure_ignored.txt). `it.0` denotes the
first logical member and `$1` the first parameter. A valid projection may
[leave two candidates](output/error/closure_ambiguous.txt), whereas a named
field can [select just one](output/success/closure_filtered.txt).
The old `callable_param_block_pending` input lacks a multiplication provider;
that failure is now [checked inside the closure](output/error/closure_missing_operator.txt).

Compare a [named guard](output/success/closure_flow_named.txt) with a
[trailing guard](output/success/closure_flow_guard.txt). `guard it` is the
tested value; [a saved tuple](output/success/closure_flow_tuple.txt) still
projects the original input. In [snapshot](output/success/closure_flow_snapshot.txt),
`bias@4` and `bias@6` refer to different versions of the same name. These
are semantic plans, not execution traces.

## Ordinary callable parameters

[Passing a function](output/success/callable_param_apply.txt) selects a declaration;
[invoking a parameter](output/success/callable_param_shadow.txt) bypasses named overloads.
Compare [composition](output/success/callable_param_compose.txt),
[label order](output/success/callable_param_export.txt) and
[effect rejection](output/error/callable_param_effect.txt). The numbered steps
show a producer and its consumer, not repeated execution.

## Callable after rest

Compare [typed and labeled arguments](output/success/rest_tail_formal.txt),
[a named function](output/success/rest_tail_inline.txt), [empty and nonempty
packs with blocks](output/success/rest_tail_block.txt), [fixed priority](output/success/rest_tail_fixed.txt)
and [a required prefix](output/success/rest_tail_prefix.txt). Block parameter
numbers are one-based. Compare [doubling](output/success/rest_tail_expression.txt),
[operator order and capture](output/success/rest_expr_mixed.txt), and
[shadowing](output/success/rest_expr_shadow.txt). `$1` denotes the first
block parameter. [Missing operators](output/error/rest_expr_missing.txt),
[range errors](output/error/rest_expr_range.txt) and [multiple statements](output/error/rest_expr_statements.txt)
are diagnosed rather than silently dropping the block.

## Fixed arrays as slice arguments

Compare [exact shape](output/success/array_slice_reversed.txt) with
[explicit selection](output/success/array_slice_selected.txt). A `slice`
annotation shows the formal name and conversion from the original value:
[one computed fill](output/success/array_slice_computed_fill.txt),
[fixed result retained](output/success/array_slice_retain.txt),
[constructor](output/success/array_slice_constructor.txt).
The [reverse](output/error/array_slice_reverse.txt) is not implicit.

## Constructor resolution

Compare the [zero-argument overload](output/success/ctor_path_zero.txt),
[integer overload](output/success/ctor_path_literal.txt) and
[generated field constructor](output/success/ctor_path_field.txt).
The line reference identifies the selected user declaration, not the call.
[Named factories](output/success/ctor_path_factory.txt) work explicitly but
[do not become overloads](output/error/ctor_path_short_excluded.txt).
See also [nested construction](output/success/ctor_path_outer.txt).

## Array constructor arguments

Compare [terminal operator, direct and receiver calls](output/success/array_terminal_shift.txt)
with [a parameter hiding the operator](output/error/array_terminal_shadow.txt).
Compare [a bound array shift](output/success/array_shift_bound.txt) with
[a distinct element of the same storage width](output/error/array_shift_element.txt).
The shift consumes its input once and supplies a separate result to the constructor.

Compare [one computed value](output/success/array_ctor_repeat.txt) with
[two template adaptations](output/success/array_ctor_template.txt). Check
[reordered fields and a default](output/success/array_ctor_named.txt),
[a fixed count mismatch](output/error/array_ctor_length.txt) and
[a rejected result after a local binding](output/error/array_ctor_local_wrong.txt).

## Guarded array returns

Follow the source lines in [nested aliases](output/success/array_block_nested.txt),
[shadowing](output/success/array_block_shadow.txt) and
[sibling calls](output/success/array_block_call_siblings.txt). Compare the
[escaped argument](output/error/array_block_call_escape.txt) and
[invalid unused binding](output/error/array_block_rollback.txt).

Compare [precedence](output/success/array_condition_mixed.txt) with
[explicit grouping](output/success/array_condition_grouped.txt). The
[nested guard](output/success/array_condition_nested.txt) combines two
single-arm tests as an ordered conjunction; the inner return contributes
`[]Small` even for an [earlier consumer](output/error/array_condition_forward.txt).
These annotations show the checked test tree, not runtime evaluation.

Start with [two guards](input/success/array_guard_multiple.tup) and its
[dump](snapshot/success/array_guard_multiple.txt). Each `guard@` identifies the
condition and its own return value; the final `array_init` is the fallback.
Use explicit `return` before a bare fallback literal: after `}` the parser
can treat `[` as indexing the preceding expression.

- Cleanup: [rest entries and fixed temporaries](output/success/array_storage_rest.txt).
- Construction: [empty](input/success/array_guard_empty.tup), [fixed fill](input/success/array_guard_fixed.tup),
  [generator](input/success/array_guard_generator.tup), [template](input/success/array_guard_template.tup),
  [inference](input/success/array_guard_inferred.tup).
- Identity: [parameter](input/success/array_guard_parameter.tup), [computed](input/success/array_guard_computed.tup),
  [parameter fallthrough after alias shadowing](output/success/array_storage_parameter.txt),
  [snapshot](input/success/array_guard_snapshot.tup), [nested call](input/success/array_guard_call.tup),
  [prior producer](input/success/array_guard_call_local.tup), [forward call](input/success/array_guard_forward.tup).
- Errors: [condition](input/error/array_guard_condition.tup), [bare return](input/error/array_guard_bare.tup),
  [range](input/error/array_guard_range.tup), [length](input/error/array_guard_length.tup),
  [prefix](input/error/array_guard_prefix.tup), [call](input/error/array_guard_wrong.tup),
  [scalar](input/error/array_guard_scalar.tup), [nonarray result](input/error/array_guard_nonarray.tup),
  [fallback literal](input/error/array_guard_tail.tup), [fallback call](input/error/array_guard_tail_call.tup).

## Forward array inference

Compare [consumer first](input/success/array_forward_chain.tup) with
[producer first](input/success/array_forward_reverse.tup). Both infer `[]Small`.
The [first dump](snapshot/success/array_forward_chain.txt) records `relay` before
its consumer `keep`, then the calls from the later function bodies.

- [Nested](input/success/array_forward_nested.tup), [siblings](input/success/array_forward_siblings.tup),
  [local](input/success/array_forward_local.tup), [fixed](input/success/array_forward_fixed.tup),
  [mutable](input/success/array_forward_mutable.tup), [capture](input/success/array_forward_capture.tup),
  [shadowed name](input/success/array_forward_scoped.tup), [mixed elements](input/success/array_forward_mixed.tup).
- Errors: [consumer](input/error/array_forward_wrong.tup), [return](input/error/array_forward_return.tup),
  [alias](input/error/array_forward_immutable.tup), [replacement](input/error/array_forward_replace.tup),
  [range error reported once](input/error/array_forward_range.tup).

## Direct array call returns

Compare [a fixed result](input/success/array_direct_fixed.tup) with
[explicit return](input/success/array_direct_explicit.tup). In the
[nested dump](snapshot/success/array_direct_generic.txt), the inner call feeds
`from_call=1`; only the outer call is `return_call=2`. No local is needed.
See [named arguments](input/success/array_direct_named.tup),
[saved versions](input/success/array_direct_version.tup),
[forward inference](input/success/array_direct_forward.tup) and
[a later consumer](input/success/array_direct_consumer.tup).

Errors: [element](input/error/array_direct_element.tup), [length](input/error/array_direct_length.tup),
[shape](input/error/array_direct_shape.tup), [scalar result](input/error/array_direct_scalar.tup),
[forward mismatch](input/error/array_direct_forward_shape.tup) and
[inner range error](input/error/array_direct_range.tup).

## Generic literals and concrete results

Follow [the nested call](input/success/array_apply_nested.tup) into its
[dump](snapshot/success/array_apply_nested.txt): `keep` constructs one array,
then `inspect` reads `from_call=1`. Compare [two generic calls](input/success/array_apply_chain.tup),
[a local](input/success/array_apply_local.tup) and [a saved version](input/success/array_apply_mutable.tup).

- Context: [explicit](input/success/array_apply_explicit.tup), [later argument](input/success/array_apply_later.tup),
  [scalar](input/success/array_apply_scalar.tup), [default](input/success/array_apply_default.tup),
  [template](input/success/array_apply_template.tup), [bounded](input/success/array_apply_bound.tup),
  [fixed](input/success/array_apply_fixed.tup), [inferred pair](input/success/array_apply_inferred_pair.tup).
- Diagnostics: [empty](input/error/array_apply_empty.tup), [range](input/error/array_apply_range.tup),
  [length](input/error/array_apply_length.tup), [selector conflict](input/error/array_apply_disagree.tup),
  [missing operation](input/error/array_apply_missing.tup), [consumer](input/error/array_apply_wrong.tup)
  and [return](input/error/array_apply_return.tup).

## Generic array parameters

Start with [two nominal elements](input/success/array_generic_dynamic.tup).
The [dump](snapshot/success/array_generic_dynamic.txt) shows `types=[3]` and
`types=[4]` even though both use `I8`. Compare [a fixed array](input/success/array_generic_fixed.tup),
[an alias and scalar](input/success/array_generic_alias.tup), [a computed local](input/success/array_generic_computed.tup),
[a mutable local](input/success/array_generic_local.tup), [a generator](input/success/array_generic_provider.tup)
and [a bounded element](input/success/array_generic_contract.tup).

Negative cases: [length](input/error/array_generic_length.tup), [shape](input/error/array_generic_shape.tup),
[scalar literal](input/error/array_generic_literal.tup), [different arrays](input/error/array_generic_conflict.tup),
[scalar disagreement](input/error/array_generic_scalar.tup), [explicit type disagreement](input/error/array_generic_explicit.tup),
[missing operation](input/error/array_generic_missing.tup) and
[explicit selection with a missing operation](input/error/array_generic_selected.tup).

## Replacing a mutable array with a call result

In [snapshot](input/success/array_call_mut_snapshot.tup) and its
[dump](snapshot/success/array_call_mut_snapshot.txt), two `from_call` locals have
one `mutable_root@`. The second call and `inspect(saved)` read the first value;
`inspect(values)` reads the second. The return refers to the saved value.
Compare [nested calls](input/success/array_call_mut_chain.tup),
[a literal root](input/success/array_call_mut_literal.tup),
[a literal replacement](input/success/array_call_mut_replace.tup),
[dynamic lengths](input/success/array_call_mut_dynamic.tup),
[restoring a snapshot](input/success/array_call_mut_restore.tup),
[a separate capture](input/success/array_call_mut_capture.tup) and
[interleaved transfers](input/success/array_call_mut_order.tup).

Errors: [shape](input/error/array_call_mut_shape.tup), [scalar](input/error/array_call_mut_scalar.tup),
[range](input/error/array_call_mut_range.tup), [repeated mut](input/error/array_call_mut_redeclare.tup),
[immutable alias](input/error/array_call_mut_alias.tup) and
[wrong return](input/error/array_call_mut_wrong_return.tup).

## Binding the result of an array call

Compare [reuse](input/success/array_call_local_reuse.tup) with its
[dump](snapshot/success/array_call_local_reuse.txt). One `array_local@` points
to the producer via `from_call`. Both `inspect` arguments and `return_local@`
refer to that one binding. Compare [an inferred alias](input/success/array_call_local_alias.tup),
[chained locals](input/success/array_call_local_chain.tup), [distinct sites](input/success/array_call_local_distinct.tup),
[a zero-argument producer](input/success/array_call_local_producer.tup),
[a later declaration](input/success/array_call_local_forward.tup) and
[an unread value](input/success/array_call_local_unused.tup).

Errors: [invalid initializer](input/error/array_call_local_range.tup),
[immutable reassignment](input/error/array_call_local_immutable.tup),
[wrong array consumer](input/error/array_call_local_consumer.tup),
[scalar consumer](input/error/array_call_local_scalar.tup) and
[incompatible return](input/error/array_call_local_result.tup).

## Nested calls with arrays

Read the [chain](input/success/array_nested_call_chain.tup) alongside its
[dump](snapshot/success/array_nested_call_chain.txt). Only the innermost call
constructs the literal. `from_call=1` and `from_call=2` carry the two results.
Compare [identical siblings](input/success/array_nested_call_siblings.tup),
[a shared local](input/success/array_nested_call_local.tup), [mixed arguments](input/success/array_nested_call_mixed.tup),
[outer overload selection](input/success/array_nested_call_overload.tup) and
[a scalar result](input/success/array_nested_call_scalar.tup).

Errors: [inner range](input/error/array_nested_call_range.tup), [ambiguity](input/error/array_nested_call_ambiguous.tup),
[wrong outer shape](input/error/array_nested_call_shape.tup) and
[wrong shape beside a literal](input/error/array_nested_call_mixed_shape.tup).

## Starting a mutable binding from a local

In [generator](input/success/array_capture_generator.tup), `first = mut indices`
and `second = mut first` create independent bindings. In the [dump](snapshot/success/array_capture_generator.txt),
the two `array_transfer@` entries have distinct roots but the same `source@`.
Only one generator exists. Compare [later changes](input/success/array_capture_snapshot.tup),
[computed source](input/success/array_capture_computed.tup), [fixed alias](input/success/array_capture_alias.tup),
[earlier context](input/success/array_capture_context.tup) and [literal template](input/success/array_capture_template.tup).

Negative cases: [immutable source](input/error/array_capture_immutable.tup),
[range](input/error/array_capture_range.tup), [shape](input/error/array_capture_shape.tup),
[unresolved overload](input/error/array_capture_ambiguous.tup) and
[incompatible uses](input/error/array_capture_conflict.tup).

## Assigning one local array to another

In [snapshot](input/success/array_transfer_snapshot.tup), `target = source`
captures the old value of `source`. In the [dump](snapshot/success/array_transfer_snapshot.txt),
`array_transfer@` connects the receiving `root@` to the captured `source@`;
there is no new initializer for the assignment. Compare the [chain](input/success/array_transfer_chain.tup),
[generator](input/success/array_transfer_generator.tup) and [fixed context](input/success/array_transfer_context.tup).
A [literal template](input/success/array_transfer_template.tup) instead has a
`template@` origin and a separate initialization at its use.

Negative cases: [fixed vs dynamic](input/error/array_transfer_shape.tup),
[distinct types with identical storage](input/error/array_transfer_element.tup)
and [incompatible destinations](input/error/array_transfer_conflict.tup).

## Mutable array bindings

Start with [snapshot](input/success/array_mut_snapshot.tup) and its
[dump](snapshot/success/array_mut_snapshot.txt). Each `array_local@` is a distinct
initializer. The shared `mutable_root@` identifies the initial binding that fixes
the type. The two calls see different values; the return sees the saved one.
[Restore](input/success/array_mut_restore.tup) swaps the call order without
creating a third initializer. Compare [contextual reassignment](input/success/array_mut_context.tup),
[a fixed pair](input/success/array_mut_fixed.tup) and [reservation followed by generation](input/success/array_mut_generator.tup).

- Binding errors: [immutable name](input/error/array_mut_immutable.tup),
  [immutable alias](input/error/array_mut_alias.tup), [repeated mut](input/error/array_mut_redeclare.tup).
- Type errors: [scalar](input/error/array_mut_scalar.tup), [different prefix](input/error/array_mut_prefix.tup),
  [range](input/error/array_mut_range.tup), [fixed length](input/error/array_mut_length.tup).
- Inference boundaries: [no template replay](input/error/array_mut_call.tup),
  [untyped empty initializer](input/error/array_mut_empty.tup).

## When neither call decides alone

[Shared shape](input/success/array_joint_shared.tup) accepts `Pair` or `List`
at `pick`, and `Numbers` or `List` at `send`. In the [dump](snapshot/success/array_joint_shared.txt)
both calls refer to one `List` initializer. Compare [reversed order and inferred
return](input/success/array_joint_reversed.tup), a [chain](input/success/array_joint_chain.tup)
and [correlated arguments](input/success/array_joint_correlated.tup), where
only `(List, Pair)` is common to both calls.

Negative cases: [disjoint sets](input/error/array_joint_disjoint.tup),
[three-way conflict](input/error/array_joint_three.tup), [diagnostic location](input/error/array_joint_location.tup)
and [independent template uses](input/error/array_joint_template.tup).

## Resolving an earlier overloaded call

Compare [pick before list](input/success/array_multiuse_later.tup) with
[list before pick](input/success/array_multiuse_earlier.tup). Both select the
`List` overload, but `calls:` stays in source order. In the [chain](input/success/array_multiuse_chain.tup),
`list(b)` fixes `b`, `link(a, b)` fixes `a`, and only then is `pick(a)` known.
Compare the [fixed pair version](input/success/array_multiuse_result.tup): the
inferred result refers to `a`, not another construction.

[No concrete use](input/error/array_multiuse_ambiguous.tup) and an
[inferred result alone](input/error/array_multiuse_pending.tup) leave ambiguity.
A [different binding](input/error/array_multiuse_isolated.tup) or a
[reusable template](input/error/array_multiuse_template.tup) cannot settle it.
[Conflicting uses](input/error/array_multiuse_conflict.tup) fail at the incompatible call.

## Unused computed arrays

Compare the identical initializers in [later use](input/success/array_unused_later.tup).
In the [dump](snapshot/success/array_unused_later.txt), only the second local is
passed to `inspect`: its `1` is `Small`, while the unused local's `1` defaults to
`Int`. [A returned alias](input/success/array_unused_return.tup) needs no `Int`
declaration. [An alias without a consumer](input/success/array_unused_defaults.tup)
does not supply context or create a second initialization.

Unused bindings still report [an unknown element](input/error/array_unused_unknown.tup),
[an out-of-range literal](input/error/array_unused_range.tup) or
[a wrong fixed length](input/error/array_unused_length.tup).

## Generator locals

In the [dynamic example](input/success/array_generator_dynamic.tup), `n * 2`
sets the count once, while `i * 2` computes each element. The [dump](snapshot/success/array_generator_dynamic.txt)
keeps `capacity` and `generator` on the same local, even through an alias.
Compare [fixed length](input/success/array_generator_fixed.tup), [reservation only](input/success/array_generator_reserve.tup)
and an [inline call argument](input/success/array_generator_argument.tup).
Errors cover [index scope](input/error/array_generator_capacity.tup),
[element type](input/error/array_generator_element.tup), [fixed vs dynamic](input/error/array_generator_shape.tup)
and an [unused invalid initializer](input/error/array_generator_unused.tup).

## More examples

| Question | Source |
| --- | --- |
| Where does the expected type come from? | [Concrete call](input/success/array_computed_context.tup), [inferred return](input/success/array_computed_inferred.tup), [rejected overload](input/success/array_computed_overload.tup) |
| When do siblings influence a literal? | [Inferred vs contextual and heterogeneous arrays](input/success/array_inference.tup) |
| Which union member is selected? | [Unique fit and lexical default](input/success/array_union_selection.tup), [ambiguous](input/error/array_union_ambiguity.tup) |
| Which operations initialize elements? | [Fill, ragged rows, reservation and generator](input/success/array_shapes.tup) |
| What gets resolved at specialization? | [Receiver chain and helper](input/success/bounded_chain.tup), [tuple binders](input/success/tuple_binders.tup), [unknown bound](input/error/tuple_unknown_bound.tup) |
| Which types must a loop step preserve? | [Matching slots](input/success/bounded_loop.tup), [swapped slots](input/error/bounded_loop_step.tup) |

For new behavior, add a short standalone source and any expected codes first.
Run the case before editing the checker. Regenerate only the intended snapshot,
then inspect it and rerun without the update flag. For example, from `tup/`:

```sh
UPDATE_IR_GOLDEN=1 go test ./ir -run '^TestIRFixtures$/success/^array_computed_alias$' -count=1
go test ./ir -run '^TestIRFixtures$/success/^array_computed_alias$' -count=1
```