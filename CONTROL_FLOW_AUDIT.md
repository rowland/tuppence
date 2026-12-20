# Control-flow audit

This is a source audit, not a new language specification. Distinguish specified
rules, examples suggesting intent, parser behavior, and unimplemented semantics.
Open questions require a decision before the corresponding lowering relies on
an answer. Track implementation in `IR_PUNCHLIST.md`.

## For loops

### Executable subset: initialized conditional helpers

`TestInitializedLoopNative` exercises ordinary pure `Int` helpers. Scalar
results and one projected ordinal slot use the same SSA header. The first
edge supplies the initial values. Each successful test reaches a step whose
operands all read the previous state. The backedge transfers those values
simultaneously; a false test returns the current slot without another step.
`TestCheckedLoopZeroAndShadow` covers a header step and lexical shadowing.

Only jumps to an earlier, dominating, parameterized non-entry block are
accepted as backedges. The verifier still intersects definitions on forward
paths. C emission saves the backedge sources before updating destinations,
so `(b, a, n - 1)` swaps rather than duplicating `b`.

`TestInitializedLoopStepLocalsNative` computes `i = remaining - 1` once
per iteration and uses it in both slots of `(acc + i, i)`. A trailing step
can read preceding immutable computed `Int` bindings; shadowing does not
change the header. The body cannot replace an immutable local. See
`TestCheckedLoopLocalDeniedWrites` for rejected updates and RHS diagnostics.

For `n != 0`, the checker selects the lexical `eq?` and marks the result
for negation. The executable subset requires an identity truth predicate
for `Bool`. `TestIntInequalityProvider` changes the local equality function
to distinguish this from a built-in integer comparison. `TestIntInequalityDigits`
counts division steps, including for the minimum signed integer, without
negating the input. The same comparison works in guards, choices and saved
bindings (`TestIntInequality`).

`TestChainedCarriedReceiver` uses the core remainder, generic absolute
value and conversion functions on each entered step. A method receiver
occupies slot zero. For `n.mod(base)`, the slot reads the current `n`;
for `.abs()` and `.int()` it reads the preceding call result once. A
grouped receiver keeps its own span inside the enclosing call. Home
overloads precede lexical lookup; a same-named local can block lexical
fallback but not an applicable home function (`TestCarriedReceiverHomePrecedence`).
The test sums digits rather than appending bytes. It does not execute
the generic `format_int` loop or construct a string.

`digits(Int(-123),10)` prints `3` (`TestGenericCountLiteralBase`). The
typed argument binds the generic parameter. Signature matching still defers
the literal, but the ordinary argument plan selects an I64 constructor for
the fixed `Int` slot. With `digits(-123,Int(10))` or `digits(-123,10)` the
binder remains open; a literal constructor alone cannot specialize the loop.

The scalar subset above excludes mutable or untyped step locals, explicit
transfers and mixed array/integer state. The byte-array examples below
extend that subset to the two loops in `format_int`.

### A fallible byte read with an early return

`tup/compiler/testdata/prolog/indexproof.tup` binds an immutable string,
then checks `b = digits[i] || { return -1 }` before `int(b)`. For this
concrete helper the native program prints `65` at index 10 and `-1` at
index 16. A successful zero byte is not a failed read. The signed index
must be in range before the load, and the byte is available only on the
success edge. The selected index and conversion providers must prove the
underlying index and widening operations; a matching signature alone is
insufficient. This does not lower arbitrary fallback blocks or computed
strings.

Inside an initialized integer loop, the literal can also be bound before
the loop and indexed using the immediately preceding computed step local.
The success edge supplies a byte to a unary conversion in the step tuple.
Failure exits the helper, not just the loop. `TestLoopIndexLateFailureNative`
checks the distinction after four successful reads, including a zero byte:
four iterations return the sum `429`, but a fifth read returns `-7`.

An initialized loop can also carry a local dynamic byte array alongside
an integer. `TestMixedLoopGuardedCountNative` starts with capacity one
and length zero. Reading `"AB"` and stepping with `(j + 1, out << b)`
returns `0` for no iterations, `2` after growth and `-7` on a third read.
Only a successful read reaches the append. `TestMixedLoopSwapNative`
steps two arrays with `(bb << item, aa, pos)` and also tests failure
before the first append. These programs project the integer, not the array.
`TestEmitSSAArray` checks the emitted array contents, aliases, simultaneous
edge transfers and cleanup on failure. The backing may grow while earlier
views retain their original length; extending a shorter prefix forks it.
Arrays remain local to one invocation. On normal exit, `String(result)`
can now use the generated constructor on the projected byte array. Packing
copies its live prefix into independent immutable storage before local
cleanup. An out-of-range read instead returns the checked string literal
directly. Neither path exposes the array to the caller.

`TestStringLoopForwardNative` reads back `65, 66` after growth and `33`
from the early return `"!"`. `TestStringLoopReverseNative` reads back
`66, 65` from a reversed **literal** source. `TestStringLoopReceiverNative`
uses `collect(3).read(0)` to distinguish a successful zero byte from a
failed read. These cases use literal capacities and one loop per producer;
they do not yet exercise the two dependent loops in `format_int`.

`TestStringLoopComputedCapacityNative` computes `cap = initial + 0`
before the loop. The reservation uses that value once, before the first
condition check. The caller reads back NUL and UTF-8 bytes after growth
and the fallback byte after a late failure. The capacity is not a length.

`TestStringLoopParameterNative` reverses a supplied string, then feeds an
owned result into another invocation. `TestDependentStringLoopsSSA` and
`TestDependentStringLoopsNative` instead exercise two loops in **one**
function. The first normal exit binds its array and count, packs the array,
and passes that string and count into the second loop. Its reservation uses
the same computed capacity but starts empty. For `"A\0é"`, native readback
is `169, 195, 0, 65` (bytes, not characters). Empty input reads as `-1`;
first- and second-loop failures yield `33` and `63` respectively. This
concrete path does not establish generic digit extraction, conditional sign
handling or execution of `format_int`.

`TestPublicFormatIntNative` calls the embedded public `string(x, base)`
overload from a helper with two `Int` inputs and an `Int` byte index.
Its private `format_int` specialization uses `a(0)`, checks the
base before zero, shares the saved comparison between the capacity choice
and the final sign branch, and reverses only the digits. The test checks
each byte and both out-of-range positions for signed extrema, negative,
zero and positive inputs in bases 2, 10 and 16 and invalid bases -1, 0,
1 and 17. The decimal cases also check `string(x)` against the same bytes
and bounds. Concrete calls materialize omitted `Int` literals from their
formal declarations after explicit operands, then use the same SSA call.
Generic integer switches and loops use that same rule for fixed `Int`
slots after binding the type and checking the required operations.
`max_digits(Int(7))` returns the decimal capacity 20; the reduced digit
loop counts three digits for -123 with the base omitted. Defaults do not
bind generic parameters. Other widths and general default expressions
remain outside this execution proof.

`Int(42).max_digits()`, `Int.new(42).max_digits()` and `x.max_digits()`
after `x = Int(42)` return 20, just like `max_digits(x)`. An inline
constructor supplies a nested call result. An immutable straight-line
local reads its existing initializer result, so repeated calls can reuse
it. The receiver occupies slot zero; `x.max_digits(1: 16)` returns 17.
This does not cover mutable receivers or untyped literal templates.

For immutable String operands, `add(a, b)`, `a + b` and `a.add(b)`
execute with the core concatenation provider. Only UFCS gives the receiver’s
home module priority. Straight-line locals may hold packed call results or
literal templates. The latter retain use-site constructor selection; the
checked byte constants are emitted once and reused. This does not establish
mutable String bindings or arbitrary byte-backed wrapper support.

### Intended forms and values

- `SPECIFICATION.md` § For Loops describes conditional loops carrying values
  from an initializer through a header or trailing-body step, infinite loops
  terminated by `break`, and iterable loops. Conditional loops return the
  initializer when initially false. In all three forms with an initializer,
  the step, `break` result and `continue` value must match its shape. Bare
  transfers supply `nil` and must pass the same check. Only valid exits
  contribute to result typing. Infinite loops have no normal result; without
  an initializer they may break with any value (`nil` when bare).
- The iterable section illustrates destructuring, optional accumulation and a
  header step. A loop without an initializer normally returns `nil`; breaks
  supply their own values and contribute their types to its result union.
  `examples/for.tup` additionally describes loop-carried values, breaks
  contributing to conditional-loop results, and zipped iteration. Those examples
  are evidence of intent, not proof that all behaviors are specified or implemented.
- § Inline `for` Loops specifies compile-time unrolling for fixed-size structures
  including tuples and declaration-order iteration. Its transfer and result
  interactions need separate analysis; do not treat it as ordinary runtime `for`.

### Grammar and parser

- `tup.ebnf` defines a bare `for`, an initializer-led header optionally followed
  by condition and header step, and `for`-`in` with or without an initializer.
  A header step on `for`-`in` is only in the initialized alternative. The loop
  block admits zero statements and no final expression, unlike ordinary blocks.
- `tup/parse/for_expression.go` constructs `ForHeader`, `ForInHeader`, and
  `ForBlock`; `tup/ast/loops.go` retains their initializer, condition, iteration
  binding, iterable, step and body separately. The parser's structural acceptance
  does not prove semantic validity, step-shape checking, or loop execution.
- Focused parser tests for blocks, headers, loop forms, inline loops and break/
  continue passed. An additional real-tokenizer/`ForExpression` probe checked
  complete input: bare `for {}`, initialized conditional and infinite forms,
  labeled iterable destructuring, and initialized iterable/header-step form
  parsed; `for ; ready { work() }` and `for ready { work() }` did not match.
  This is parser-only evidence; it does not prove semantic or runtime behavior.
- `break` and `continue` each accept an optional expression in `tup.ebnf` and
  their dedicated parser functions. AST acceptance alone does not specify how
  those values interact with loop state or exit results.
- The corrected tuple example in the spec and `examples/for.tup` parses
  through EOF as both an assignment and a `ForExpression` on its right.
  The `expressions.tup` parser golden uses scalar `break i` and `continue i + 1`
  with scalar initializers; neither illustrates a shape mismatch.

### Boundaries and open decisions

1. The traditional initializer is required; the former spec parenthetical saying
   otherwise was stale. Grammar and parser require it, and `for {}` is a separate
   headerless infinite form. The requirement applies to traditional loops, not
   `for`-`in`: the iterable grammar and examples correctly permit omitting the
   initializer.
2. Reject mismatched transfers before joining exit types. For example,
   `examples/for.tup` now breaks with `(acc, i)` and discards the counter
   outside the loop. Neither `break acc` nor `continue acc` matches that pair.
   Without an initializer, `for`-`in` still joins `Nil` on exhaustion with
   the types of its breaks.
3. Clarify body versus header step, including `continue` with and without a
   value, nested-loop targets, effect order and the behavior when an exit occurs
   before the step. A `for` block's optional expression is a syntax rule, not
   proof that every semantically meaningful loop may omit its step.
   Where a loop carries a value, bare `continue` means `continue nil`, not
   preservation of that value, and fails if `nil` is incompatible. Without a
   carried value, bare `continue` is allowed but every explicit operand,
   including `nil`, is rejected. A continuation bypasses header and body steps
   while still obtaining the next iterable value.
4. For iterable loops specify evaluation and protocol, destructuring and scope,
   empty iteration and loop-carried values. Zipping in the example also needs explicit
   protocol semantics rather than an assumed general rule.
5. Loop AST constructors do not themselves attach source spans. Preserve
   source-backed origins when bridging parsed loops to IR and verify actual
   parser paths before requiring individual node spans.

### IR boundary

`tup/ir/scopes.go` has `ScopeLoop`, but this is not a parsed loop or loop
lowering implementation. No `ast.ForExpression`, `BreakExpression`, or
`ContinueExpression` references were found in `tup/ir`; the selected-expression
call walker in `tup/ir/parsed_call_sites.go` does not descend into loop headers
or bodies. Prevent silent omission before claiming source-to-IR support. Loop
result typing, transfer targets, SSA backedges, and runtime execution remain
separate unchecked punch-list work.

### Initialized iterable result audit

The initialized `for`-`in` example in `SPECIFICATION.md` § Step Expressions in
for...in Loops starts with the initializer and returns the final accumulator.
`examples/for.tup` illustrates both single-value and tuple accumulators.
On exhaustion the result is the final carried value (the initializer for an
empty iterable). Check `break` and `continue` against the accumulator, not the
item being iterated. Only compatible breaks join the normal result; a
continuation supplies state, not a result.

`tup/parse/for_expression_test.go` covers initialized iterable headers with and
without a header step; parser tests establish syntax only. The current IR has no
parsed iterable-loop lowering, so neither result inference nor runtime execution
is established by those tests.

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
  Tests. The specification now also defines the union join of normally completing
  branch results; representation when no path completes normally remains open.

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
  The terminal integer helper path implements pairs of checked Bool comparisons
  only: the entry branches to a shared return or to a second test block. The
  RHS literal, comparison and truth call occur only in that block (see
  `TestShortCircuitSSA`). This does not establish general effectful execution.
  Calls in a condition can matter even if its result type has statically known
  truth; the conditional evaluation rule explicitly preserves those effects.
- `tup/ir/checked_conditional.go` handles a terminal `ast.IfExpression` with
  one condition and an explicit `else`, not general chains or nested exits.
  Compile-time diagnostics for unreachable branches are also unspecified.

These evaluation rules do not settle reachability diagnostics or the details of
legal optimizations. Runtime tests for general chains remain outstanding.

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
- § Call Matching Priority specifies candidate-based literal matching and
  existing cast-function insertion for already-typed arguments. § Conditional
  Tests now explicitly defaults numeric branch results of a runtime-valued
  conditional before joining them; an enclosing consumer does not reinterpret
  those literals. Function-result and call constraints still apply to the typed
  conditional result under the ordinary rules.
- `examples/if.tup` gives an unconstrained mixed literal example (`String | Int`),
  not an example proving propagation of a declared result type into both branches.
  `tup.ebnf` admits `if` in expression position, and parser tests cover syntax;
  the current parsed-call walker does not traverse `ast.IfExpression` and no
  conditional literal elaboration was found under `tup/ir`.
- Preserve branch-local lexical lookup; do not treat a runtime-valued conditional
  as a reusable direct-literal template. Constant folding and reuse of untyped
  numeric expressions require separate rules, as do typed numeric conversions.

#### Superseded proposal: concrete declared function result

§ Function declaration forms constrains a body to its explicit return type or a
subset. § Simple Literals delays semantic construction until contextual typing,
and `IR_DESIGN.md` says a uniquely determined concrete consumer provides a
constraint. These rules support, but do not explicitly specify, propagating a
concrete declared function-result type into the normally completing result
branches of a tail-position conditional.

The superseded proposal was: for `choose = fn(flag: Bool) Int32 { if flag { 1 }
else { 2 } }`, check each normally completing literal branch against `Int32`
using ordinary `Int32.new` overload resolution and literal applicability; if
both succeed, the conditional's result is `Int32`. A literal that cannot be
constructed as `Int32` fails the constraint; do not silently widen the function's
declared result. Branches that return from the function are analyzed as function
returns, not as values of the conditional. This proposal does not decide inferred
function returns, union result annotations, sibling-directed inference, overloaded
call contexts, or casts of values whose types are already fixed. This proposal
was rejected in favor of the explicit branch-construction rule above; do not
implement it as stated.

The complete example was accepted by `parse.FunctionDeclaration` through the
real tokenizer with only EOF remaining. This is parser-only evidence, not
semantic lowering or execution; add a parser-backed semantic regression when
implementing the rule.

### Questions and discrepancies to resolve

1. What is the expression's typing or representation when no path completes
   normally? Set union and numeric branch defaulting for runtime-valued
   conditionals are specified; function returns do not contribute to that result.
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
