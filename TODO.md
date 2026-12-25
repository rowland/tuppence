# TODO

See [compiler driver punch list](COMPILER_PUNCHLIST.md) for staged compilation.

- [x] [A3z](ARRAYS.md): Resolve concrete final rest arguments and prefer applicable fixed arity within each tier.
- [x] Reserve a callable after rest for explicit arguments and blocks returning a parameter.
- [x] Check pure scalar expressions and enclosing parameter references in trailing rest blocks.
- [x] Check concrete callback parameter invocation and explicit function references.
- [x] Share scalar specialization for named generic references and trailing closures.
- [x] Check scalar local snapshots, immutable bindings and direct guarded returns.
- [ ] Extend closure bodies to calls, nested closures and general statements.

- [x] Resolve local single-binder operation contract aliases and unions of requirements (E4d.2).
- [x] Resolve generic tuple fields, applied signatures, concrete constructors and Range comparison requirements (E4d.3).
- [x] Relax abs to Numeric and format digits via remainder magnitude.
- [x] Support dividend-typed remainders, unsigned string/bit indexing and separate decimal float formatting helpers.
- [x] Add lossless numeric constructors, concrete integer `string` overloads delegating to `format_int`, and a shared Float64 formatter.

## Tokenizer

## AST

- [ ] MetaExpression details
- [x] ContinueExpression
- [x] CheckedOperators
- [ ] @type:implements
- [ ] Short circuiting
- [x] CompoundAssignment
- [ ] BuiltinFunctionCall
- [ ] UFCSFunctionCall (or in CST?)
- [x] Preserve grouped receivers and callees when printing postfix expressions:
      member access, indexed and safe-indexed access, tuple updates, and calls.
      Structural parse/print/reparse tests cover grouped operands and numeric members.
- [x] Preserve grouped pipeline inputs when printing chained expressions,
      with structural parse/print/reparse checks and complete token consumption.
- [x] Preserve grouped expressions when printing range end bounds; test nested
      operators, `try`, ranges, and use inside a conditional.
- [x] Parse a grouped range start such as `(a + b)..c` as a range rather than
      leaving `..c` unconsumed; the grammar permits postfix-expression bounds.
- [x] Separate float receivers from numeric selectors with whitespace when
      printing (`1.5 .0`), matching integer numeric-member disambiguation.
- [x] Make `MetaExpression.String()` deterministic by printing keys sorted.
- [x] Preserve rename originals when printing labeled assignment LHS
      (`(a: b)`, function-block params, for/inline-for loop vars).
- [x] Reparse pretty-printed blocks whose first statement is a labeled
      assignment after `{` newline (skip statement separators before each
      Statement so OpenParen sees `(`).

## AST / parse / test

- [x] literal
    - [x] number
        - [x] float_literal
        - [x] integer_literal
            - [x] binary_literal
            - [x] hexadecimal_literal
            - [x] octal_literal
            - [x] decimal_literal
    - [x] boolean_literal
    - [x] string_literal
        - [x] escape_sequence
        - [x] byte_escape_sequence
        - [x] unicode_escape_sequence
    - [x] interpolated_string_literal
    - [x] raw_string_literal
    - [x] multi_line_string_literal
    - [x] tuple_literal
    - [x] array_literal
    - [x] symbol_literal
    - [x] rune_literal
- [x] namespace
- [x] namespaced_annotation
- [x] function_identifier
- [x] size
- [x] add_sub_op
    - [x] add_op
    - [x] checked_add_op
    - [x] sub_op
    - [x] checked_sub_op
    - [x] bit_or_op
- [x] mul_div_op
    - [x] mul_op
    - [x] checked_mul_op
    - [x] div_op
    - [x] checked_div_op
    - [x] mod_op
    - [x] check_mod_op
    - [x] bit_and_op
    - [x] shift_left_op
    - [x] shift_right_op
- [x] rel_op
    - [x] eq_op
    - [x] neq_op
    - [x] lt_op
    - [x] lte_op
    - [x] gt_op
    - [x] gte_op
    - [x] match_op
    - [x] compare_op
- [x] compound_assignment_op
    - [x] plus_eq_op
    - [x] minus_eq_op
    - [x] mul_eq_op
    - [x] div_eq_op
    - [x] shift_left_eq_op
    - [x] shift_right_eq_op
- [x] unary_op ( "+" | "-" | "!" | "~" )
      [x] pos_sign_op
    - [x] neg_sign_op
    - [x] logical_not_op
    - [x] bit_not_op
- [x] logical_and_op "&&"
- [x] logical_or_op "||"
- [x] is_op
- [x] pipe_op
- [x] annotation
- [x] annotation_value (including negative integers and floats)
- [x] chained_expression
- [x] binary_expression
- [x] prec1_expression -> logical_or_expression
- [x] prec2_expression -> logical_and_expression
- [x] prec3_expression -> comparison_expression
- [x] prec4_expression -> add_sub_expression
- [x] prec5_expression -> mul_div_expression
- [x] prec6_expression -> pow_expression
- [x] primary_expression
- [x] try_expression
- [x] type_reference
- [x] unary_expression
- [x] function_call
    - [x] function_parameter_types
        - [x] local_type_reference
            - [x] identifier
    - [x] function_arguments
        - [x] labeled_arguments
            - [x] labeled_argument
        - [x] arguments
            - [x] argument
                - [x] expression
                - [x] spread_argument
        - [x] partial_application
    - [x] function_block
        - [x] block_parameters
            - [x] assignment_lhs
                - [x] ordinal_assignment_lhs
                - [x] labeled_assignment_lhs
                    - [x] rename_identifier
                    - [x] rename_type
        - [x] block_body
            - [x] statement
                - [x] type_qualified_function_declaration
                    - [x] annotations
                    - [x] type_identifier
                    - [x] function_declaration_lhs
                    - [x] function_declaration_type
                        - [x] labeled_parameters
                        - [x] parameters
                            - [x] parameter
                                - [x] nilable_type
                                - [x] type
                                    - [x] fixed_size_array
                                        - [x] array_type
                                    - [x] dynamic_array
                                    - [x] function_type
                                    - [x] tuple_type
                                    - [x] error_tuple
                                    - [x] generic_type
                                        - [x] type_argument_list
                                            - [x] type_argument
                                    - [x] inline_union
                         - [x] union_type
                                - [x] union_declaration
                                    - [x] union_members
                                        - [x] union_member_declaration
                                            - [x] union_member_no_annotations
                                - [x] union_member
                                    - [x] named_tuple
                                    - [x] contract_declaration
                                        - [x] contract_members
                                            - [x] contract_member
                                                - [x] contract_function
                                                - [x] contract_field
                        - [x] return_type
                            - [x] union_with_error
                            - [x] union_declaration_with_error
                    - [x] block
                - [x] type_qualified_declaration
                - [x] type_declaration
                    - [x] type_declaration_lhs
                    - [x] type_declaration_rhs
                - [x] function_declaration
                - [x] compound_assignment
                - [x] assignment

- [x] array_function_call
- [x] array_members
- [x] array_pattern
- [x] break_expression
- [x] case_block
- [x] character
- [x] comment
- [x] condition
- [x] constant
- [x] content_line
- [x] continue_expression
- [x] decimal_digit
- [x] structured_match
- [x] else_block
- [x] enum_declaration
- [x] enum_members
- [x] enum_member_declaration
- [x] exponent
- [x] export_assignment
- [x] export_declaration
- [x] export_function_declaration
- [x] export_function_type_declaration
- [x] export_type_declaration
- [x] export_type_qualified_declaration
- [x] export_type_qualified_function_declaration
- [x] eol
- [x] for_block
- [x] for_expression
- [x] for_header
- [x] for_in_header
- [x] iterable
- [x] function_call_context
- [x] function_type_declaration
- [x] function_type_declaration_lhs
- [x] function_type_identifier
- [x] hex_digit
- [x] if_expression
- [x] import_expression
- [x] indented_closing
- [x] indented_line
- [x] index
- [x] indexed_access_tail
- [x] initializer
- [x] inline_for_expression
- [x] interpolation
- [x] iterable
- [x] iterable_header
- [x] labeled_parameter
- [x] labeled_pattern
- [x] labeled_rest_parameter
- [x] labeled_tuple
- [x] labeled_tuple_member
- [x] labeled_tuple_members
- [x] labeled_tuple_type_member
- [x] labeled_tuple_type_members
- [x] leading_whitespace
- [x] letter
- [x] list_match
- [x] lowercase_letter
- [x] match_condition
- [x] match_element
- [x] member_access_tail
- [x] meta_expression
- [x] module
- [x] nonzero_digit
- [x] not_eol
- [x] octal_digit
- [x] pattern
- [x] pattern_match
- [x] range
- [x] range_bound
- [x] relational_comparison_tail
- [x] rest_operator
- [x] rest_parameter
- [x] return_expression
- [x] safe_indexed_access_tail
- [x] simple_annotation
- [x] step_expression
- [x] switch_expression
- [x] top_level_item
- [x] tuple_member
- [x] tuple_members
- [x] tuple_pattern
- [x] tuple_type_member
- [x] tuple_type_members
- [x] tuple_update_expression
- [x] typeof_expression
- [x] type_comparison_tail
- [x] type_constructor_call
- [x] type_parameter
- [x] type_parameters
- [x] uppercase_letter
- [x] negatable_expression

## Language design agenda (not specification changes)

- [ ] **Union equality — before generating `eq?` or lowering union comparisons.**
  Decide static comparability before generating any dispatch. For `A` covering
  `Int8 | Int16` and `B` covering `Float | String`, should `a == b` be rejected
  absent an applicable cross-type comparison? Do not assume universal equality,
  bitwise equality, reflexivity (NaN), or that handles and buffers are comparable.
  Test equal, overlapping, disjoint and singleton domains, `any`, partial pair
  coverage, reversed operands and explicit mixed numeric overloads. Decide
  separately which pairs are illegal, always unequal or invoke a provider.
  Tags alone cannot decide equality if unlike types can compare equal. Keep
  runtime value comparison separate from compiler type identity. Coordinate
  `a == b` versus `a.eq?(b)` with the operator lookup decision below.
- [ ] **Operator lookup — before expanding operator providers or prolog imports.**
  Compare current lexical `mul(a,b)` with proposed UFCS `a.mul(b)` (applicable
  left-home providers first, then lexical fallback). Test importing only the
  `BigInt` type: `b * 9` versus `9 * b`, also with a typed left `Int`, explicit
  reverse-provider import, nearer shadows, ambiguity, and a noncommutative
  operator. An untyped literal has no established home: decide how to discover
  candidates without premature defaulting. Evaluate right-home lookup as a
  separate choice, never silently swap operands. Preserve evaluation order.
  Include generic definition-site providers, anonymous unions without a home,
  and explicit unqualified calls. Keep compiler-only operators and constant
  folding distinct. Reconcile the spec, IR design and lookup tests together
  before changing the current rule.

## Punchlist

- [ ] **Unreachable code warnings.** Reuse semantic reachability for provably
  unreachable statements, arms and fallback operands. Warn once per contiguous
  region, without blocking compilation or suppressing independent errors.
  Do not warn on unresolved inference, a merely redundant expression or a
  fallback that always executes. Preserve the specific `switch` policy.

- [x] continue_expression
- [x] type_qualified_declaration
- [x] type_qualified_function_declaration
- [x] function_call_context
- [x] interpolated_string_literal
- [x] interpolation
- [x] multi_line_string_literal
- [x] content_line
- [x] indented_line
- [x] indented_closing
- [x] leading_whitespace
- [x] not_eol
- [x] contract_declaration
- [x] contract_members
- [x] contract_member
- [x] contract_function
- [x] contract_field
- [x] switch_expression
- [x] case_block
- [x] pattern
- [x] pattern_match
- [x] structured_match
- [x] tuple_pattern
- [x] array_pattern
- [x] list_match
- [x] labeled_pattern
- [x] match_element
- [x] match_condition
