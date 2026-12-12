# Control-flow audit

This is a source audit, not a new language specification. Distinguish specified
rules, examples suggesting intent, parser behavior, and unimplemented semantics.
Open questions require a decision before the corresponding lowering relies on
an answer. Track implementation in `IR_PUNCHLIST.md`.

## Blocks and conditionals

### Specified or illustrated

- `SPECIFICATION.md` § Blocks says sequential statements occur in brace-delimited
  blocks, block-local identifiers shadow surrounding identifiers and cease to be
  in scope at the end of the block, and the last expression supplies its value.
- § Functions says return-type inference may produce a union when code paths
  return different types; an explicit result constrains the body to that type or
  a subset. That is not a complete rule for typing every conditional.
- A `return` exits the current function. Its value participates in function
  return-type analysis, not the evaluated type of an enclosing block or
  conditional; only normally completing paths contribute to that evaluated type.
  This distinction is now explicit in § Blocks of `SPECIFICATION.md`.
- `examples/if.tup` illustrates `if`, `else if`, nested and expression-position
  conditionals. A missing `else` yields `nil` when no condition selects a branch
  and the conditional result type includes `Nil`, as specified in § Conditional
  Tests. The example of differing branch types producing a union indicates intent,
  but the specification does not yet give a complete conditional typing rule.

- § Conditional Tests specifies default truth, the built-in truth annotations,
  error and `Nil` falsity, and branch-local `it` narrowing of a tested union.
  `lib/core-bool.tup` demonstrates an existing `@bool` type and `true?` overload;
  parser acceptance does not establish semantic support for those rules.
- § Conditional Tests also identifies `it` in each `if`/`else if` branch with
  that branch's tested condition value and in the final `else` with the last
  condition value, and specifies lexical shadowing among implicit bindings.
  Inside each condition, `it` retains its enclosing binding, if any; the branch
  binding is not in scope while its condition is being evaluated.
  Function parameter tuples, switch values, and block arguments also introduce
  `it`; semantic identity and context-specific boundaries still need modeling.

### Grammar, parser, and AST

- `tup.ebnf`: `block = "{" block_body "}"`, with `block_body = { statement }
  expression`; `if_expression` has a condition and block, zero or more
  `else if` condition/block pairs, and an optional final `else` block. A
  condition is an expression. A loop's `for_block` is a separate production
  with an optional final expression; do not extrapolate its syntax to blocks.
- `tup/parse/block.go` parses statements and requires the final one to be an
  expression. `tup/parse/block_test.go` covers rejection of `{}` and blocks
  ending in an assignment, plus accepted earlier expression statements, exits,
  and `if` expressions. This establishes parser behavior, not reachability or
  runtime behavior.
- `tup/parse/if_expression.go` preserves conditions and blocks in order;
  `tup/ast/conditionals.go` stores parallel condition/block lists and `HasElse`.
  `tup/parse/if_expression_test.go` covers simple, `else`, and `else if` forms;
  `tup/parse/block_test.go` also covers an `if` before a final expression.
  Focused tests passed during this audit. They do not test conditional typing,
  scope resolution, runtime execution, or all malformed/nested forms.
- `tup/parse/block.go` attaches a source span to a parsed block. The
  `IfExpression` constructor itself initializes no source span; before relying
  on conditional-level provenance, check all construction paths and add a
  parser-backed span regression.

### Semantic and IR boundary

- `tup/ir/scopes.go` defines block and loop scope kinds, but their presence does
  not establish parsed conditional scope installation. The parsed-call walker in
  `tup/ir/parsed_call_sites.go` handles a function's block and selected linear
  expressions; it has no `ast.IfExpression` traversal. Calls in conditions and
  branches are therefore not collected through this walker. No `IfExpression`
  reference was found under `tup/ir` in this audit.
- Existing direct-value body handling includes selected tail and `return` forms;
  it is not evidence that early returns in branches are lowered. Conditional
  branch joins, result typing, divergence, and execution require separate work.

### Conditional evaluation order and reachability audit

- The `if` grammar and `tup/parse/if_expression.go` preserve the source order
  of conditions and their corresponding blocks. That describes the parsed
  structure, not execution or an optimization contract.
- § Conditional Tests specifies sequential first-match evaluation: each reached
  condition is evaluated once, and later conditions and unselected blocks are
  skipped. It also specifies preservation of observable effects and exits.
- § Logical Operators explicitly requires short-circuiting for `&&` and `||`;
  that is a separate expression-level rule, not a complete `if` chain rule.
  Calls in a condition can matter even if its result type has statically known
  truth; the conditional evaluation rule explicitly preserves those effects.
- No conditional execution or `ast.IfExpression` lowering was found under
  `tup/ir`; existing parser tests do not exercise runtime order or reachability.
  Compile-time diagnostics for unreachable branches are also unspecified.

These evaluation rules do not settle reachability diagnostics or the details of
legal optimizations. Runtime tests remain outstanding.

### Conditional result-type audit

- § Blocks specifies that only normally completing paths contribute values to
  an enclosing conditional; explicit function returns instead participate in
  function return-type analysis. § Conditional Tests says an omitted `else`
  contributes `Nil` to the conditional's result type.
- `examples/if.tup` explicitly illustrates `String | Int` for distinct branch
  values. `examples/union.tup` illustrates flattening, and `IR_DESIGN.md` calls
  for canonical union sets and separates subset inclusion from conversion.
  § Union Declarations now specifies set membership and conditional result joins;
  contextual typing still requires separate analysis.
- The implicit cast rules in § Functions describe argument matching, not an
  unconditional rule to cast one conditional branch to the type of another.
  Literal construction has separate contextual rules. Do not infer conversion
  merely from a union join or from the existence of an available cast.
- The grammar parses branches as blocks with final expressions; it does not
  specify the semantic join. `tup/ir` represents unions and open error
  placeholders for signatures, but the parsed-call walker and body lowering do
  not establish conditional-result inference. Singleton result identities,
  duplicate and nested union members, open error placeholders, contextual
  literals, and paths with no normal completion need focused semantic coverage.
- Focused parser tests pass (`go test ./parse -run
  '^(TestIfExpression|TestBlock)$' -count=1`); this verifies syntax only.

### Contextual typing of conditional branches

- `SPECIFICATION.md` § Simple Literals keeps integer, float, and string literals
  independent of a particular representation until contextual construction. A
  direct immutable literal binding is reusable at each use, whereas a value
  whose concrete type is already fixed is not. When a semantic type is needed
  without a determining context, inserted `Int`, `Float`, and `String` names
  resolve lexically at the expression or template-instantiation site. Ordinary
  `Type.new` overloads and storage applicability still govern construction.
- § Call Matching Priority specifies candidate-based literal matching, defaults
  for multiple candidates or undetermined generic/`any` consumers, and existing
  cast-function insertion for already-typed arguments. These call rules do not
  establish how a contextual type propagates through an `if` to its branches.
- § Union Declarations specifies set-union of the semantic members of normally
  completing branch results. It does not answer when each literal receives a
  semantic type relative to that join. `IR_DESIGN.md` § Literal handling treats
  function results as non-reusable and a uniquely determined concrete consumer
  as a constraint, but leaves solver boundaries and control-flow first use open.
- `examples/if.tup` gives an unconstrained mixed literal example (`String | Int`),
  not an example proving propagation of a declared result type into both branches.
  `tup.ebnf` admits `if` in expression position, and parser tests cover syntax;
  the current parsed-call walker does not traverse `ast.IfExpression` and no
  conditional literal elaboration was found under `tup/ir`.
- Distinguish questions: whether an explicit *single concrete* expected result
  reaches each literal branch; when an otherwise unconstrained branch defaults;
  how a union or overloaded consumer constrains branches; and whether a known
  value can use an existing cast. Do not assume that a sibling branch's type,
  an inferred union, or an implicit cast automatically determines another branch.
  Preserve branch-local lexical lookup and do not turn an already-evaluated
  conditional result into a reusable direct-literal template.

#### Proposed narrow rule: concrete declared function result

§ Function declaration forms constrains a body to its explicit return type or a
subset. § Simple Literals delays semantic construction until contextual typing,
and `IR_DESIGN.md` says a uniquely determined concrete consumer provides a
constraint. These rules support, but do not explicitly specify, propagating a
concrete declared function-result type into the normally completing result
branches of a tail-position conditional.

Proposal for confirmation: for `choose = fn(flag: Bool) Int32 { if flag { 1 }
else { 2 } }`, check each normally completing literal branch against `Int32`
using ordinary `Int32.new` overload resolution and literal applicability; if
both succeed, the conditional's result is `Int32`. A literal that cannot be
constructed as `Int32` fails the constraint; do not silently widen the function's
declared result. Branches that return from the function are analyzed as function
returns, not as values of the conditional. This proposal does not decide inferred
function returns, union result annotations, sibling-directed inference, overloaded
call contexts, or casts of values whose types are already fixed.

The complete example was accepted by `parse.FunctionDeclaration` through the
real tokenizer with only EOF remaining. This is parser-only evidence, not
semantic lowering or execution; add a parser-backed semantic regression when
implementing the rule.

### Questions and discrepancies to resolve

1. How does contextual typing affect branch values and literals before their
   result sets are combined? What is the expression's typing or representation
   when no path completes normally? Set union for normally completing branches
   is specified; function returns do not contribute to that result.
2. Decide whether unreachable code is diagnosed. Conditional evaluation order,
   condition-expression visibility, branch-local identities, and shadowing are
   specified in § Conditional Tests.
3. Is the required final expression intentional for ordinary blocks ending in
   an unconditional exit, and for blocks used only for effects? The parser and
   grammar reject empty ordinary blocks; loop blocks are explicitly different.
4. What are declaration visibility and shadowing rules within each branch,
   including references before a declaration and same-name declarations in
   sibling branches? Block scope is specified, but these details need review
   against the wider language rules before implementation.
5. How are omitted `else`, exits, and unreachable trailing expressions
   represented for typing and diagnostics without inventing values on paths
   that do not complete normally? Other exits' targets and payloads need their
   own rules; do not assume they behave like `return`.

### Suggested next independently testable slice

Resolve the remaining branch-result rules in the specification before
implementing a conditional result type. Alternatively, a strictly scoped
parser-backed call-collection slice may traverse conditionals only after branch
scope and unsupported-node handling are specified; it must not imply that
conditional execution or result typing is implemented.
