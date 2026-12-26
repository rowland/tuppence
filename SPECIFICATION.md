# Tuppence Language Specification

## Keywords

|||||||
| --- | --- | --- | --- | --- | --- |
| fn | fx | return |
| type  | error | enum | union | contract |
| if | else | switch |
| for | in | break | continue |
| try |
| mut |
| import | array | cap | len |
| it |
| typeof |
| true | false |

## Operators

| Operator | Function |
| --- | --- |
| = | (assignment) |
| == | eq? |
| =~ | matches? |
| < | lt? |
| > | gt? |
| <= | lte? |
| >= | gte? |
| <=> | compare_to |
| + | add |
| - | sub |
| * | mul |
| / | div |
| ?+ | checked_add |
| ?- | checked_sub |
| ?* | checked_mul |
| ?/ | checked_div |
| ?% | checked_mod |
| \| | or |
| \|\| | (logical) |
| & | and |
| && | (logical) |
| % | mod |
| ^ | pow |
| [] | index |
| []! | safe_index |
| << | shl(a, x) |
| >> | shr(a, x) |
| <<= | (a = shl(a, x) ) |
| >>= | (a = shr(a, x) ) |
| += | (a = a + x ) |
| -= | (a = a - x ) |
| *= | (a = a * x ) |
| /= | (a = a / x ) |
| \|> | (pipe) |
| . | (dereference) |
| ! | not (Bool) |
| ~ | not (Int) |
| - | neg (Int) |

## Internal Types

|||||
| --- | --- | --- | --- |
| I8 | I16 | I32 | I64 |
| U8 | U16 | U32| U64 |
| F16 | F32 | F64 |
| V128 | PTR | BOOL |

## Standard Types

|||||||
| --- | --- | --- | --- | --- | --- |
| Nil |
| Bool |
| Int8 | Int16 | Int32 | Int64 |
| UInt8 | UInt16 | UInt32 | UInt64 |
| Float16 | Float32 | Float64 |
| Byte | Int | Float | Rune |
| String | Range |

`Int` and `Float` are core standard-library aliases introduced by the prolog, not
fixed primitive identities. The current default core definitions map `Int` to
`Int64` and `Float` to `Float64`. `Float64` remains the default `Float` target
unless the selected architecture does not support it; an architecture-specific
core selection may then map `Float` to a supported alternative. Code that requires
a particular width should use `Int8`/`Int16`/`Int32`/`Int64` or
`Float16`/`Float32`/`Float64` explicitly.

The internal storage descriptors are not blanket compiler-global names. They are
provided by the compiler's `internal` namespace. Library code refers to them
as `internal.I8`, `internal.BOOL`, and so on.
The compiler recognizes the storage descriptor behind an ordinary constructor's
resolved signature, not a library type name such as `Int8`. `Int8`, `Int`, and
other standard numeric types remain ordinary library declarations.

An internal storage descriptor receives no automatically generated Tuppence
functions, including constructors. Only operations explicitly provided for
that storage are intrinsic. Knowing its representation does not establish
equality, display or ownership semantics. This does not prohibit physical
storage operations in generated code.

## Core Elements

Tuppence is comprised of functions, tuple types and arrays.

### Functions

Functions may be divided into those that are "pure" and those having side effects.

Pure functions are introduced with the `fn` keyword:

    sqr = fn(i: Int) Int { i * i }

Functions having side effects are introduced with the `fx` keyword:

    log = fx(s: String) { ... }

Function parameters may have default values:

    hello = fn(entity: "World") String { "Hello, " + entity + "!" }
    hello_world = hello() # "Hello, World!"
    hello_john = hello("John") # "Hello, John!"

### Named constants as defaults

A parameter or tuple field may specify a compile-time constant in place of
its type. The constant supplies both the type and the value used on omission.
An explicit argument must be assignable to that type and replaces the default.

    pick = fn(fruit: Fruit.apple) Fruit { fruit }
    Basket = type(fruit: Fruit.apple)
    first = pick()                # Fruit.apple
    second = pick(Fruit.banana)   # Fruit.banana

A literal bound to an immutable module name can also supply a default.
The binding may occur later in the module. A mutable binding or a runtime
function call does not establish a compile-time constant.

    Int.zero = 0
    Options = type(n: Int.zero)
    choose = fn(n: limit) Int { n }
    limit = 7
    first = choose()              # 7
    second = choose(9)            # 9

An immutable name can refer to another constant, including an enum member,
or to an [untyped integer expression](#untyped-numeric-constant-expressions).
The default itself is still a literal or a name. Put the computation in the
initializer, not in the parameter list. A dependency cycle is an error.

    favorite = Fruit.apple
    pick = fn(fruit: favorite) Fruit { fruit }
    base = 4
    limit = base * 2 + 1
    choose[t] = fn(x: t, n: limit) t { x }

Generic type parameters retain their meaning in a signature. In this
example `t` is a type and `limit` supplies the same default, 9, for every
specialization. A nested function can also name a preceding immutable
local constant. Resolve each initializer where it was written; later local
bindings cannot change it. A nearer runtime binding hides an outer constant
of the same name and cannot itself serve as a default.

    outer = fn() Int {
        size = limit + 1
        inner = fn(x: size) Int { x }
        inner()                    # 10
    }

For a qualified reference such as `cfg.limit` or `cfg.Options.limit`, the
module qualifier must denote an import. Both the type, if present, and the
constant must be visible to the declaration that uses the default. Callers
need not import the source of a default themselves.

A scoped value name consists of either ordinary identifiers separated by dots
(`favorite`, `foods.favorite`) or a type reference followed by a dot and one
ordinary identifier (`Fruit.apple`, `foods.Fruit.apple`). Only the penultimate
component may be a type identifier. Thus `foods.Fruit` is a type reference,
not a default, and `foods.Fruit.Kind.apple` is not a scoped value name.

The spelling alone does not establish constancy. Resolve the name in the
lexical environment of the declaration, not the caller. For example, `t` in
`identity[t] = fn(value: t) t { value }` denotes a type parameter, not a
default. A name used as a default must resolve to a visible compile-time
constant. A runtime binding, field access on a runtime value, or function
call cannot supply a named constant default.

### Rest parameters

Functions may also declare a rest parameter:

    process_args = fn(args: ...Int, transform: fn(Int) Int) {
      for acc = 0; v in args {
        acc + transform(v)
      }
    }

A function may have at most one rest parameter. Ordinarily it must be the last parameter, but it may be
followed by a single callable parameter, since that final argument may be supplied either explicitly or
via trailing block syntax:

    times_two = fn(x: Int) { x * 2 }
    process_args(1, 2, 3, 4, times_two)
    process_args(1, 2, 3, 4) { |x| x * 2 }

This is a semantic constraint. The formal grammar may accept more parameter-list shapes than the type
checker ultimately permits.

### Explicit conversions

A value with a known concrete type is not converted merely because another
parameter type would fit. If a suitable cast function is in scope, the compiler
may insert a call to that existing function; it does not synthesize the cast
function itself:

    cast[Int64]: fn(value: Int32) Int64 { ... }
    use_int64(value) # equivalent to use_int64(cast[Int64](value))

No such implicit cast is available unless the corresponding cast function exists.
Lossy cast functions are not part of the supported conversion set. An explicit cast
call remains valid when the source wishes to select the conversion directly.
Structural adaptation explicitly permitted by the type rules is separate from
concrete value conversion.

### Call matching priority

Scope takes precedence over overload priority. For an unqualified call, each
lexical scope is a separate lookup location. Rank applicable overloads only
within the same location, in this order:

1. exact concrete matches;
2. generic matches whose requirements can be satisfied;
3. `any` matches.

For example, suppose an inner scope declares `foo[a: Numeric] = fn(v: a) a { v }`
and an outer scope declares concrete `foo` overloads for `Int` and `String`.
For an argument of type `Int` satisfying `Numeric`, the inner generic wins.
For an argument of type `String` that does not satisfy `Numeric`, the inner
generic is inapplicable and lookup continues to the outer `String` overload.

Fixed-arity and rest overloads may coexist. Within the same lookup location
and priority tier, prefer an applicable fixed-arity overload over one that
packs rest arguments, even if the rest argument list would be empty. This
rule applies equally to ordinary functions and constructors. It does not
promote a lower-priority candidate or break ties among fixed-arity overloads.

For example, given overloads taking `item: Int` and `args: ...Int`, and
`x` of type `Int`, `pick(x)` selects the fixed-arity overload. `pick()` and
`pick(x, x)` select the rest overload. Declaration order does not matter.

For a literal or an immutable direct literal binding, the value initially has the
superset of admissible storage types for its literal category. Integer and float
literals may use the applicable signed, unsigned, or floating storage types, or an
array of bytes, subject to range and representation rules. If one non-generic
function candidate remains applicable, the compiler tries the candidate's
parameter type constructor (for example, `Int32()` for storage type `I8`) in the
specified storage-type priority order. If multiple function candidates remain,
the literal is defaulted as described below, and ordinary cast-function insertion
is then considered. Generic and `any` consumers also require a default when they
do not supply a concrete contextual type.

A variable whose concrete type is already known is an exact match only when its
type equals the parameter type. It may use an existing suitable cast function as
described above, but it does not become an exact match through that cast. A
lower-priority candidate cannot displace an applicable higher-priority candidate
in the same location. Ambiguity among the best candidates there is an error,
not a reason to continue searching. See **Scope Resolution** for bindings that
stop lookup even when a call is invalid.

### Tuple Types

A tuple type is a heterogenous collection of values, addressable by ordinal position and, optionally, by name.

Tuple types may be introduced with the `type` keyword:

    Person = type (name: String, age: Int)

or using the `error` keyword:

    HttpError = error (code: Int, message: String)

Structurally, the two are the same, but they have different defaults and semantics.

A tuple's immediate fields must either all be internal storage descriptors
or all be ordinary Tuppence types. This applies to named, positional and
error tuples. Resolve aliases before classifying fields. Check again after
substitution if a field's category depends on a type parameter. This rule
does not make an internal descriptor a legal generic argument. Empty tuples
satisfy the rule. A declared wrapper counts as an ordinary type regardless
of its own fields.

    PackedColor = type(internal.U32)
    Pixel = type(x: Int32, color: PackedColor)  # ordinary fields
    Mixed = type(x: Int32, color: internal.U32) # invalid: mixed fields

The wrapper receives the usual field-mirroring constructor. Its internal
fields do not confer memberwise semantic operations on it. In particular,
their storage does not determine how to display them.

For a named tuple type, source declaration order defines logical field order:
zero-based ordinal selection, ordinal destructuring, and tuple iteration use that
order, regardless of physical layout. Distinct named types retain distinct identities;
matching fields or layouts alone do not convert one named type to another. Any
conversion remains subject to the existing rules for an available cast function.

Ordinary tuple layout orders fields by decreasing storage size, breaking ties by
field name or logical slot, while respecting alignment. This physical order does
not change logical order. A tuple type annotated `@cstruct` instead follows declared
field order and the target C ABI's alignment and padding rules. This describes the
intended layout, not a guarantee that the complete C ABI is implemented.

A field may have a default value, which it will be created with if the field is not specified:

    Account = type (name: String, balance: Money(0))
    acct1 = Account("Acme") # name == "Acme", balance == 0
    acct2 = Account("Bob", Money(1000)) # name == "Bob", balance == 1000

### Array Types

An array is a homogenoous collection of values addressable by ordinal position.

An array type may be of fixed size:

    IPv4Address = [4]Byte

or of dynamic size:

    Vec = []Float16

A fixed array `[N]T` can be passed to a parameter of type `[]T` as a slice
of all `N` elements. This does not change the original value's type. The
reverse conversion is not implicit, even when the length happens to match.
Within the same lookup location, an otherwise matching concrete overload
that needs no such conversion takes precedence over one that does. This
applies to constructors as well as ordinary functions.

### Values

Tuple types and arrays are instantiated using their constructors:

    person1 = Person(name: "John", age: 18)
    person2 = Person("Jane", age: 25)
    people = Person[person1, person2]

## Identifiers

Types are identified using an uppercase letter followed by any number of letters, decimal digits or underscores.

    Car = type (make: String, model: String)
    HttpError = error (code: Int, message: String)

Functions, values, fields and parameters are identified using a lowercase letter or underscore,
followed by any number of letters, decimal digits or underscores.

    i = 1
    point = (x: 5, y: 10)
    my_first_car = Car(make: "Toyota", model: "Corona)

A single underscore identifier serves as a placeholder and may be assigned to, but never accessed.

    x, _ = point

Function identifiers also allow a "?" or a "!" as the final character.

    empty? = fn(a: []Int) { len(a) == 0 }
    fail! = fx(message: String) { ... }

## Modules

A module is a namespaced unit of code. All source files that belong to the same
module are compiled together as one unit, regardless of how many files they are
spread across.

A module name is derived from the file name up to the first character that is not a valid identifier.
Multiple files with the same identifier prefix are combined for compilation purposes.

    math.tup
    math.complex.tup
    math.vectors.tup
    math.matrices.tup
    math.trig.tup

Source files containing platform-specific and/or architecture-specific code are named with a suffix
starting with `--` and continuing with OS and ARCH:

    math.vectors--amd64.tup
    math.vectors--arm64.tup
    filesystem--darwin.tup
    filesystem--linux.tup
    inference--darwin-arm64.tup

Import and dependency cycles among modules are disallowed. A module may depend on
another only when that dependency does not form a cycle. That rule concerns module
import/dependency graphs only; it does not decide cycles among initializers within
a module, or ownership/reference cycles.

### Namespace, initialization, and the public module value

A module has tuple-like qualities at its public interface, but its internal
namespace and initialization are not themselves a mutable runtime tuple. Model a
module as three related aspects:

1. **Module namespace.** Compile-time declarations and bindings, private and
   public. Types, contracts, and other non-value entities live here; they need
   not have runtime representations that can be fields of a tuple. Import and name
   selection operate on this namespace: selecting a function name binds its exported
   overload set for resolution, which is not the same as projecting each concrete
   callable as a runtime field.
2. **Module initialization.** Top-level assignments establish module-level
   bindings. Private and public initialization may be entwined: when a public
   member needs computation (not merely a binding to a literal), initialization
   establishes a public shadow binding whose value is used when constructing the
   public module value. That shadow is a binding, not necessarily a second physical
   field; physical representation remains open. Top-level bindings, private and
   public, are available to the functions declared in the module.
3. **Public module value.** After initialization, a tuple-like runtime projection
   contains every exported member that has a runtime value-class representation,
   including exported values and each exported concrete callable (including each
   concrete overload that is itself an exported value-class member). Generic
   declarations are compile-time entities and never become runtime generic values
   or module fields. Concrete specializations of a generic are compile-time
   products of the originating module with selector-bearing identity; whether any
   such specialization also appears as a distinct field of the public module value
   remains open. Types, contracts, and other non-value exports remain accessible
   through the module namespace and import selection, but do not become fields of
   this runtime tuple.

Treat module members as bindings rather than memory slots whenever that preserves
behavior. For example, an exported `foo: 1` remains an untyped numeric constant for
compile-time uses, while the public module value materializes a corresponding `Int`
field. That `Int` materialization is specific to an exported untyped numeric
literal; other exported untyped literals keep their own compile-time templates and
materialize as their corresponding runtime value types, not as `Int`. Module
functions may be invoked by direct call or inlined without going through the
public module value; the public module value nevertheless exposes a callable field
for each exported concrete function, including small helpers that were inlined
elsewhere, so each remains individually available by reference from the module.

    five = 5
    fiver = fn() _ { five }
    Quintet = type(a: Int, b: Int, c: Int, d: Int, e: Int)

Exported symbols, like fields of a type or function parameters, are introduced by an identifier
followed by a ":", e.g.

    answer: 1                      # untyped numeric constant at compile time; Int field at runtime
    greeting: "Hello, world!"      # untyped string template at compile time; String field at runtime
    new_quintet: fn(v: Int) _ { Quintet(v, v, v, v, v) }
    Trio: type(a: Int, b: Int, c: Int)   # namespace export; not a runtime tuple field

Only explicitly exported module symbols are accessible outside the module.
Exporting a type also makes all functions scoped to that type available through
the imported type, including `new`, `from_string`, and any other type-qualified
function; they need no separate function export. The type itself must be visible
to the importer. This accessibility-through-type rule is separate from membership
in the public module value: ordinary free functions still require their own
exports, and whether a type-qualified function available through an exported type
also appears as a field of the public module value remains open.

The following remain open rather than implied by this model:

- Order of top-level initialization across and within a module's source files,
  effectful initializers, forward references, reads of uninitialized bindings, and
  intra-module initializer dependency cycles.
- Physical layout, field order, and materialization strategy of the public module
  value, and the representation of initialization-time shadow bindings. Logical
  availability of every runtime-valued public member (including individually
  referenced functions after inlining) must be preserved; whether physical storage
  for a field can be optimized away when that availability is otherwise guaranteed
  remains open.
- Whether concrete specializations of exported generics appear as distinct fields
  of the public module value, and how that relates to import selection of a base
  name that binds an overload or generic set for source-level resolution.

A module is imported using the `import` keyword. The import argument is a module
path resolved relative to the current module. If that lookup fails, the compiler
tries the program's module root and then each configured module search path. A path
beginning with `/` goes directly to the configured absolute module-path roots
instead of applying current-module or program-root-relative lookup. This permits a
program to intercept a standard-library path with a local module while still
allowing explicit delegation to the direct standard-library path.

The resolved module identity is retained in the semantic IR. Two imports such as
`bar/foo42` and `bar/foo43` remain distinct origin modules even when they are bound
to the same local name in different scopes.


    foo = import("foo")
    value = foo.bar(baz)

Types and cast functions that must participate in unqualified implicit resolution
are instead imported into local names explicitly:

    (Foo, cast) = import("foo")

Selecting a function name binds its exported overloads, not its private ones.
For example, `(local_bar: bar) = import("foo")` binds the exported `bar`
overloads as `local_bar`. This does not also bind `bar` or a `foo` qualifier,
and the functions still resolve their own dependencies where they were defined.

Selecting a value binds a local name for the original exported value, without
copying it. `(answer) = import("foo")` keeps the exported name; `(local_answer:
answer) = import("foo")` binds only `local_answer`.

The compiler normally provides a prolog import for the core standard library. From
source, this behaves like a controlled `include`: the selected core exports and
aliases are available from a synthetic lexical scope immediately outside the
module's initial scope, without a user-written import.
This is an intentional exception for the core environment, not a general blanket
symbol-import feature. Ordinary modules remain explicit: bind the module for
qualified calls, or bind selected members locally when unqualified use is wanted.

The prolog may be disabled by a compile option, including while compiling the
standard library itself, and its set of imported types and functions may vary by
target architecture. The prolog may use local aliases for core type constructors
and cast functions so that literal construction and implicit cast insertion can
find them. Core names are therefore ordinary semantic declarations in a controlled
lexical parent of the initial scope, not unconditional global declarations.

## Expressions

Tuppence expressions are constructs that evaluate to a value and include literals, function calls,
control flow structures, and operations.

    5
    "five"
    f(x)
    1 + 1
    x * y

## Statements

Tuppence statements are the building blocks of program logic, encompassing assignments, declarations,
conditionals, loops, and expressions.

## Blocks

Except for module initialization, all sequential statements are found within blocks delimited by braces:

    {
      a = 5
      b = 3
      c = 8
      x = 4
      a * x^2 + b * x + c
    }

An ordinary binding introduced within a block shadows the same name in enclosing
scopes and goes out of scope at the end of the block. Function overloads follow
the rules in **Scope Resolution**. For example:

    {
      a = 5
      b = {
        a = a * 2
        a + 1
      }
    }

A block evaluates to the value of the final expression.

A `return` exits the current function. Its value contributes to the function's
return-type analysis, not to the evaluated type of an enclosing block or
conditional expression. Only paths that complete normally contribute values to
the evaluated type of the block or conditional.

If no reachable path completes normally, the conditional produces no value
and has no result type. Such a conditional cannot initialize a binding or
supply a call argument, even for a generic parameter. It can still stand
alone to return from the function. For example, `f(if b { return x }
else { return y })` is an error. In `f(if b { x } else { return y })` only
`x` contributes to the argument type. A reachable unmatched path in an
`if` without `else` contributes `Nil`, not an absence of a value.

Ordinary lexical blocks, conditionals, and `for` loops do not introduce a
function boundary. A [trailing closure](#trailing-closures) does. The role of
the block, not the use of braces or a parameter list, determines which rules
apply.

## Calls in control headers

A call can be used directly as a condition. The following block belongs
to the `if`, not to the call. If the call itself takes a [trailing
closure](#trailing-closures), put the call **and its closure** inside
parentheses:

    if f(x) { y }                 # test the result of f(x)
    if (f(x) { |v| v }) { y }     # pass a closure to f, then test the result
    if (f(x)) { y }               # same as the first example

Writing `if f(x) { |v| v } { y }` does not pass a closure to `f`.
The first `{` starts the `if` body, where `|v|` is not a parameter list.
Neither a second block nor the signature of `f` changes that interpretation.

**Grammar rule.** At the outer level of a control header, omit the optional
`function_block` in `function_call_tail`, `type_constructor_call`, and
`array_function_call`. This applies to each `if` and `else if` condition,
the subject of a `switch`, and the initializer, condition, iterable and
step expressions present in `for` and `inline for` headers. Operators,
including `try`, do not introduce a new level.

Within parentheses, argument lists, indexes and block bodies, ordinary
call syntax applies again. A nested control expression has its own header
and follows the same rule. For example:

    if ready(f(x) { |v| v }) { y }    # the closure is inside an argument list
    if a || f(x) { y }                # the block belongs to if
    if a || (f(x) { |v| v }) { y }    # the closure belongs to f

This distinction is syntactic. It does not require name lookup, overload
resolution or a truth test during parsing.

## Conditional Tests

Every expression can be tested in a conditional. Logical operations use the same
truth test for each operand they evaluate. Values are true by default;
the built-in type annotations `@false`, `@true`, and `@bool` specify exceptions:

- Values of a type annotated `@false` are false, and values of a type annotated
  `@true` are true, regardless of the payload. When the concrete type is known,
  the answer is constant. Otherwise the runtime can consult the concrete type’s
  metadata.
- A type annotated `@bool` must have a `true?` function overload. Its values are
  tested using that overload, so truth can depend on the value.
- `Nil` is false. An error declaration, such as
  `HttpError = error(Int, String)`, is predeclared with `@false`.

An `if` chain evaluates its conditions in source order, once each. It evaluates
the next condition only when the preceding condition tests false. The first
condition that tests true selects its block; later conditions and all other
blocks are skipped. If no condition tests true, the final `else` block is
evaluated if present. Each evaluated condition's value is used for its truth
test and the corresponding branch-local `it`. Evaluation preserves observable
effects and nonlocal exits, even when a condition's truth is known from its type.

Testing a union partitions its possible members according to their truth. In the
true and false branches, respectively, the implicit identifier `it` denotes
the tested value constrained to the members possible on that branch. If the
subset has one member, `it` has that member's type rather than a union type.
A value-dependent `@bool` member can be possible in both branches.
For example, testing `?Int` separates `Int` from `Nil`; testing `!Int` separates
the regular `Int` value from error values. The same applies with another regular
type in place of `Int`.

Each selected `if` or `else if` branch binds `it` to the value of its own
condition, narrowed for the true branch. A final `else` binds `it` to the value
of the last condition tested, narrowed for the false branch. Within each
condition expression, `it` retains its enclosing lexical binding, if one exists;
the condition's branch-local `it` is not yet in scope. For example:

    if x > 10 {
        it  # true: the result of x > 10
    } else if x > 5 {
        it  # true: the result of x > 5
    } else {
        it  # false: the result of x > 5
    }

The implicit `it` is lexically scoped and participates in shadowing. Other
contexts also introduce `it`, including function parameter tuples, switch
values, and block arguments. An inner binding can shadow an outer one; retain
the outer value under another name before entering the inner scope when it is
needed there. These bindings name values; they do not by themselves imply a
copy or allocation.

This is a rule about the tested value and branch-local `it`, not about the value
or result type of the entire conditional expression.

If an `if` expression has no final `else` and no condition selects a branch,
it evaluates to `nil`; its result type therefore includes `Nil`. Its result may
be ignored, as is common when the selected branch is evaluated for its effects.

A runtime-valued conditional is an expression, not a reusable literal template.
Its untyped numeric branch results use the ordinary default constructions before
their result types are joined; an enclosing function result or call parameter
does not reinterpret those branch literals as a different numeric type. To choose
another type explicitly, construct it in each relevant branch. Subsequent use of
the resulting typed value is subject to ordinary conversion rules; narrowing
conversion behavior is a separate matter.

An implementation may view a union test as dispatch among up to three groups:
statically true types, statically false types, and `@bool` types whose values
require `true?` testing. The last group can flow to either source branch. This
is an implementation model, not a requirement to write a `switch` or introduce
three source-level branches. Branch code may be monomorphized when needed while
preserving the source program's behavior.

## Comments

Tuppence uses `#` to introduce comments, which continue until the end of the line.

    # quadratic is a polynomial function of degree 2.
    quadratic = fn(
      a: Int, # leading coefficient
      b: Int, # linear coefficient
      c: Int, # constant term
      x: Int, # independent variable
    ) Int {
      a * x^2 + b * x + c
    }

## Annotations

Annotations attach metadata to declarations and declaration members.

Tuppence supports two annotation forms:

    @simple
    @name:spaced 123

Simple annotations use an identifier or the special spellings `@true` and `@false`.
Namespaced annotations include a namespace, an identifier, and a value.

Built-in simple annotations include:

    @error
    @false
    @true
    @bool
    @cstruct

Annotation values may be strings, numbers, booleans, or type references:

    @deprecated:reason "Use the newer function instead."
    @tested:version "1.2.3"
    @card:rank 10
    @bool:true true
    @type:implements core.Numeric

Annotations may appear before declarations and before tuple, union, and enum members where
the grammar permits them.

## Assignments

Named types, functions and values are always introduced through assignment.

### Types

    Name = type (String)
    FullName = type (first: Name, last: Name)
    IndexOutOfBounds = error ()

### Functions

    sqr = fn(n: Float64) Float64 { n * n }
    log = fx(s: String) { ... }

### Values

    n = 5
    v = sqr(n)

A local value binding is immutable by default. A second assignment to that
name in the same scope is an error, whether the original or replacement
value is a literal, a computed expression, or a function result. The rule is
the same for integers, arrays, and other values.

Write `mut` on the initial assignment to permit later assignments in that
scope. Each replacement has the same type and its right-hand side sees the
previous binding. An inner scope can shadow the name with its own binding;
it does not inherit permission to reassign the outer one.

### Destructuring

The left side of the `=` may contain multiple identifiers if the expression on the right side
can be destructured into multiple parts:

    a, b = (1, 2)

The placeholder `_` may be used to ignore a single part of the expression:

    c, d, _ = (3, 4, 5)

The "rest" operator `...` may be used to gather zero to many parts of the expression:

    e, f, ...g = (6, 7, 8, 9) # e == 6, f == 7, g == (8, 9)

The "rest" operator without an identifier can be used to ignore zero to many parts of the expression:

    e, f, ... = (6, 7, 8, 9) # e == 6, f == 7

The "rest" operator is only valid in ordinal destructuring. It may appear at most once and must be the
final element on the left side.

Tuples with named fields can be destructured by name, rather than by ordinal position,
by enclosing the identifiers on the left side in parenthesis:

    Person = type (name: String, age: Int)
    p = Person("John", 18)
    (age, name) = p # age == 18, name == "John"

It would be an error if an identifier on the left did not match a named part of the expression.
However, named parts may be bound to new identifiers by specifying both new and old names:

    (a: age, n: name) = p # a == 18, n == "John"

Labeled destructuring does not support the "rest" operator.

Destructuring is shallow. Nested tuple or array patterns are not valid in assignments or block parameter
lists.

## Literals

Literals may be divided into the simple, like booleans, numbers and strings, and the complex,
like tuples and arrays, which are composed of simpler types.

### Simple Literals

Integer, floating, and string literals remain independent of a single precision
or internal representation until contextual construction. An immutable direct
binding to one remains reusable in that way; a value whose concrete type is
already established does not.

When an integer, floating, or string literal needs a semantic type but its context does not determine one, the
compiler inserts a construction using the spelling `Int` for an integer literal,
`Float` for a floating literal, and `String` for a string literal. An integer
outside integer range instead defaults through `Float`, subject to normal
representability and constructor resolution. For example, the untyped field
default in `Foo = type(value: 0)` is contextualized as `Int(0)`; similarly,
`0.0` and `"text"` default as `Float(0.0)` and `String("text")`.

These are ordinary names looked up lexically at the expression's scope, just as
if the construction had been written there. For an immutable literal template,
each use instantiates the literal and resolves its inserted name at that use site,
not at the original binding. A nearer declaration shadows the
prolog binding even if it is not a usable type or constructor; lookup or
construction then fails normally, without bypassing it to reach a core type. An
alias can choose the target type, including a platform-appropriate `Int` or
`Float`. Suppressing the prolog does not grant these names special visibility.
The inserted construction and an explicit `Type(literal)` both resolve the
ordinary `Type.new` overloads and the literal's admissible storage representation;
they do not use a compiler-maintained default-constructor identity. This also
preserves user-defined constructors accepting an admissible storage representation,
including byte arrays. Defaulting does not first force a literal through a
machine-sized value.

The precise integer-range boundary for the `Float` fallback remains to be
specified, including its interaction with a shadowed `Int` and byte-array
constructors.

#### Untyped numeric constant expressions

The compiler evaluates addition, subtraction, and multiplication of untyped
integer constants at compile time using exact integer arithmetic, without first
choosing a fixed-width representation. Grouping and unary `+` and `-` preserve
this untyped constant status. The resulting value remains an untyped integer
constant: its admissible representations are determined from the result, and
it may be constructed in the context of a consumer. An immutable binding to
such a constant expression is reusable at each use like a direct literal binding.

Dividing two untyped integer constants produces an integer result, not a
floating-point result. To request floating-point division, specify at least one
operand as a floating-point value. The rounding direction for integer division
is toward zero. Division or remainder by zero requested in an untyped numeric
constant expression is a compile-time error. Checked operations, including
`?/`, are not supported by untyped numeric constant folding.

This rule applies only while the operands are untyped numeric constants. Once an
operand has a semantic type, overloadable arithmetic uses ordinary lexical
function lookup and resolution. An optimizer may replace a resolved typed call
only when it preserves that call's semantics. Compile-time evaluation of other
operators and floating expressions requires its own rules; it is not specified
by this integer subset.

The rule does not make a runtime-valued conditional a reusable constant, even
when its branches contain untyped constants; see *Conditional Tests*.

#### Integers

Take, for example, the literal `1`:

It could be represented by an 8-, 16-, 32- or 64-bit signed integer,
corresponding to internal types I8, I16, I32 or I64.

Or, it could be represented by an 8-, 16-, 32- or 64-bit unsigned integer,
corresponding to internal types U8, U16, U32 or U64.

Or, it could be represented by a 16-, 32- or 64-bit IEEE float,
corresponding to internal types F16, F32 or F64.

It could even be represented by an array of bytes.

For literal matching, these storage types are considered in the following priority
order, subject to the value's range and representation: `I8`, `I16`, `I32`, `I64`,
`U8`, `U16`, `U32`, `U64`, `F16`, `F32`, `F64`, then an array of bytes.

It is only at the point of use where there is sufficient information to determine
which variant is called for. An immutable direct binding to such a literal has the
same storage-type superset as the literal itself. If one non-generic function
candidate is applicable, the compiler tries the candidate's type constructor for
each admissible storage type in storage-type priority order. For example, a
parameter of `Int32` may be reached through `Int32()` applied to an `I8` literal
representation. If multiple function candidates remain, the literal defaults to
type `Int`, unless it is out of integer range, in which case it defaults to type
`Float`, by inserting and resolving the corresponding construction above.

When constructing a specific type from an untyped integer literal, an
applicable direct storage input takes precedence over first constructing
another nominal value for a conversion overload. Apply storage priority only
among applicable constructors of that owner, after matching selectors and
argument positions. This does not rank unrelated nominal types. The same
rule applies to `T(0)`, `T.new(0)` and construction through a bound type
parameter.

The literal `-1` cannot use unsigned storage. The literal `1000` cannot use
8-bit integer storage. Neither `0` nor `1` is a boolean literal.

The literal `18446744073709551616` (2^64) cannot be represented by even an unsigned
64-bit integer, so possible representations are constrained to 32-bit and larger
floats and, of course, byte arrays.

The option of representing numeric literals as byte arrays means user-defined types,
like `BigInt`, can be defined without being forced to use string literals, which
do not have the correctness guarantees the language otherwise provides.

Integers in the source code may be represented in binary, hexadecimal, octal or decimal format.
Underscores may be included anywhere after any prefix and the first digit to aid in readability.

##### Binary

    binary_literal = "0b" ( "0" | "1" ) { "0" | "1" | "_" } .

    0b01001000_01001001 # HI

##### Hexadecimal

    hexadecimal_literal = "0x" hex_digit { hex_digit | "_" } .
    hex_digit = decimal_digit | "a"-"f" | "A"-"F" .
    decimal_digit = "0"-"9" .

    0xDEADBEEF # debug marker magic number

##### Octal

    octal_literal = "0o" octal_digit { octal_digit } .
    octal_digit = "0"-"7" .

    0o660 # read and write permissions

##### Decimal

    decimal_literal = decimal_digit { decimal_digit | "_" } .
    decimal_digit = "0"-"9" .

    1_234_567_890

#### Floats

The literal `1.0` and an immutable direct binding to that literal begin with the
same superset of admissible floating storage types and byte arrays. If one
non-generic function candidate remains applicable, its parameter type constructor
is tried over those storage types in priority order. If multiple candidates remain,
the literal defaults through `Float` as described above.

Float literals larger than `65504.0` will not coerce to `Float16`. Other limits
will apply at higher precisions.

As with integer literals, byte array representations make it possible to implement
arbitrary-precision libraries.

Floats in the source code are represented by a sequence of one or more decimal digits,
followed by a decimal point and at least one more decimal digit, followed by an optional exponent.
Alternatively, the decimal portion may be omitted if an exponent is present.
Underscores may be included anywhere after the first digit to aid in readability.

    float_literal = decimal_digit { decimal_digit | "_" } "." decimal_digit { decimal_digit | "_" } [ exponent ]
                  | decimal_digit { decimal_digit | "_" } exponent .
    decimal_digit = "0"-"9" .
    exponent = "e" [ "-" | "+" ] decimal_digit { decimal_digit } .

    123_456.789
    6.02214076e23 # one mole
    3e5 # speed of light in km/s

#### Booleans

`true` and `false` are reserved literals, not bindings. Their only literal
storage representation is `internal.BOOL`, with values 1 and 0 respectively.
Those values do not make them integer literals. Annotations consume the literal
itself, without looking up or constructing `Bool`. This permits the library to
use boolean metadata on the declaration of `Bool` itself.

An immutable direct binding preserves the literal until a use requires a
concrete type. A contextual constructor can consume `internal.BOOL` directly.
For example, `Int8(true)` can produce the same value as `Int8(1)` if the library
provides the corresponding overload. An integer-storage overload alone does
not accept `true`.

At the same defaulting boundaries as numeric literals, resolve `Bool` by
spelling in the use-site scope and select its `internal.BOOL` constructor.
`Bool` is an ordinary library type. A missing or shadowed name or an unavailable
constructor is an error at that boundary, not a request for an intrinsic type.

#### Strings

String literals are expected to be a sequence of bytes conforming to UTF-8, but
byte escape sequences are supported, which may result in a binary string which is
not conformant.

A string literal's internal representation is an array of bytes, which may be
used to construct user-defined types other than the standard library `String`, but
`String` is the default.

Again, an identifier may be bound to a string literal without assuming a type
until the point of use. An immutable binding to a direct literal is therefore
used like the literal itself at each use site: `s = "text"` may satisfy a concrete
string parameter without first fixing `s` to one internal representation. This
exception does not apply to mutable bindings, function-call results, or values
whose concrete type has already been established. A known concrete value is never
implicitly converted just because a target parameter has another concrete type.

##### Basic Strings

The most basic syntax for a string is enclosed between double quotes and allows for a range of escape sequences.

    string_literal = '"' { byte_escape_sequence | unicode_escape_sequence | escape_sequence | character - '"' - eol } '"' .
    byte_escape_sequence = "\\" "x" hex_digit hex_digit
    hex_digit = decimal_digit | "a"-"f" | "A"-"F" .
    decimal_digit = "0"-"9" .
    unicode_escape_sequence = "\\" "u" hex_digit hex_digit hex_digit hex_digit
                            | "\\" "U" hex_digit hex_digit hex_digit hex_digit hex_digit hex_digit hex_digit hex_digit .
    escape_sequence = ( "\\n" | "\\t" | "\\\"" | "\\'" | "\\\\" | "\\r" | "\\b" | "\\f" | "\\v" | "\\0" | "\\`" ) .
    eol = ( "\r\n" | "\r" | "\n" ) .

    "Hello, World!"
    "Hello, \"World\"--if that is your real name?"

    "First line\r\nSecond line"
    "First line\rSecond line"
    "First line\nSecond line"

    "Enclosing \xe2\x80\x9cWorld\xe2\x80\x9d in left and right double quotes."

    "Unicode snowman: \u2603"
    "Unicode rocket: \U0001F680"

    "Newline: \\n, Tab: \\t, Double Quote: \\\""
    "Backslash: \\\\, Carriage Return: \\r"
    "Bell: \\b, Form Feed: \\f, Vertical Tab: \\v"
    "Null: \\0, Backtick: \\`"

##### Raw Strings

Raw strings dispense with most escape sequences and allow newlines.

    raw_string_literal = "`" { "``" | character - "`" } "`" .

Backticks must be escaped, but any other valid UTF-8 sequence is permitted.

##### Interpolated Strings

An interpolated string is really an expression allowing substrings to be concatenated with interpolated expressions.

    interpolated_string_literal = '"' { byte_escape_sequence 
                                      | unicode_escape_sequence 
                                      | escape_sequence 
                                      | interpolation 
                                      | character - '"' - eol 
                                      } '"' .

    interpolation = "\\(" expression ")"

There must be a `string` function matched to the type of each interpolated value.

`string` is for human-readable display. Its result need not be unique,
lossless, stable across versions or accepted by `from_string`. The two
functions need not be inverses. This rule does not introduce a fallback
overload or change function lookup or contract satisfaction.

Serialization is a separate operation. Compiler derivation for a format
requires explicit opt-in by annotation for that type and format. Opting in
an enclosing type does not authorize derivation for its field types. This
policy defines no format, annotation spelling or automatic codec.

##### Multi-line Strings

A multi-line string combines features from raw strings and interpolated strings, allowing newlines,
escape sequences and interpolation. Leading whitespace from the first line will be removed and
matching leading whitespace from each successive line will also be removed.

    text = ```
      This is a multi-line string.
      It spans multiple lines
      without needing escape characters.
    ```

If a processor function is specified following the initial "```", it will be invoked on the value:

    foo = ```json
      { "a": "b" }
    ```

If the processor function is basically the identity function, the notation could serve as a hint for syntax highlighters.

Or, the processor function can accept parameters and do real work.

    context = (name: "Alice")
    bar = ```mustache(context)
      Hello, {{name}}
    ```

#### Runes

Tuppence uses rune literals to represent individual Unicode code points, similar to character literals in some languages, but with explicit support for Unicode. A rune is stored as a 32-bit integer (Rune), allowing it to represent any valid Unicode scalar value.

A rune literal is written as a single character enclosed in single quotes ('), optionally including escape sequences:

    'A'          # Unicode code point 65
    'Ω'          # Unicode code point 937
    '𝄞'          # Unicode code point 119070
    '\n'         # Newline character (code point 10)
    '\u03A9'     # Explicit Unicode escape for 'Ω'
    '\U0001D11E' # Explicit Unicode escape for '𝄞'
    '\\'         # Backslash character

##### Properties of Rune Literals

1. Equivalent to an Integer

Since Rune is an alias for a 32-bit integer, rune literals can be used in integer operations:

    b = 'A' + 1
    print(b)  # 66 ('B')

2. Supports Escape Sequences

Rune literals accept the same escape sequences as string literals, including:

    \n (newline)
    \t (tab)
    \r (carriage return)
    \' (single quote)
    \\ (backslash)
    \xXX (byte escapes)
    \uXXXX (Unicode escapes)
    \UXXXXXXXX (Unicode escapes)

Tuppence supports two types of Unicode escape sequences:

  - `\uXXXX` - 4-digit hexadecimal escape for Basic Multilingual Plane (BMP) code points.
  - `\UXXXXXXXX` - 8-digit hexadecimal escape for full Unicode range (outside BMP).

### Complex Literals

#### Tuples

We will consider values constructed with named types to be expressions, rather than literals.

    p1 = Point(5, 10) # expression of type Point
    p2 = (x: 5, y: 10) # tuple literal with named fields
    p3 = (5, 10) # tuple literal with ordinal fields

A tuple literal, whether or not bound to an identifier, may be interpreted in the
expected type at its point of use, or may assume an anonymous type. Its eventual
physical representation need not be determined at the literal's source location.
Anonymous identifier-labeled tuple types unify if and only if their ordered field
names and types match. Their logical order follows the literal's source order,
including for ordinal selection and iteration. Different field order yields a
distinct type even if physical layouts are compatible. An anonymous literal can
be contextually mapped to a compatible named target: identifier-labeled fields map
by name; positional and numeric-labeled fields map by logical slot. Their values
are checked against the target fields. This adaptation does not make distinct
named types identical or introduce conversions between them based on shape alone.

The following literal rules and examples describe intended semantics; syntax or
compiler support may not yet be implemented. Numeric labels identify zero-based
logical slots. A complete literal must cover a dense range from zero without
duplicates or gaps. A positional prefix may be followed by numeric labels, but a
literal cannot mix numeric and identifier labels. Whether a positional prefix may
be followed by identifier labels in a tuple literal is not yet specified. The
semantic evaluation order of expressions is source order, even when numeric labels
are out of order; optimizations must preserve observable behavior:

    a = (1: second(), 0: first()) # second() runs first; slots are (first, second)
    b = (first(), 1: second())    # positional prefix, then numeric label
    # (0: first(), 0: second())  # error: duplicate slot
    # (1: second())              # error: slot 0 missing
    # (0: first(), y: second())  # error: mixed numeric and identifier labels

These literal restrictions do not decide whether calls or updates may mix
numeric and identifier selectors. Updates may be sparse and still reject
duplicate resolved slots.

Consider a drawing API with the following types and functions:

    Point = type (x: Float, y: Float)
    draw_circle = fx(center: Point, radius: Float)

We may, of course, construct a value of type `Point` to be passed to `draw_circle`:

    c1 = Point(5, 10)
    draw_circle(c1, 6)

Or we may construct the value right at the call site:

    draw_circle(Point(5, 10), 6)

But we may also bind an identifier to a literal and, because the shape is compatible,
it will be coerced at the call site:

    c2 = (5, 10)
    draw_circle(c2, 6)

Or inline:

    draw_circle((5, 10), 6)

Note that it is not necessary in this case to write floating point literals:

    c2 = (5.0, 10.0)

because the binding allows that the literal could exist in multiple types and precisions.

Similarly, we may return a value from a function with a named return type without ceremony:

    shift_southeast = fn(p: Point) Point {
      (p.x + 10, p.y - 10)
    }

Only if there is ambiguity, such as in the cases of overloaded and generic functions,
will the tuple type default to the composite of the most natural types for each component.

Furthermore, a given binding may be used at multiple call sites with different parameters:

    Point16 = type (Int16, Int16)
    Point32 = type (Int32, Int32)
    PointF = type (Float, Float)
    circle_16 = fx(p: Point16, r: Int16)
    circle_32 = fx(p: Point32, r: Int32)
    circle_f = fx(p: PointF, r: Float)

    c3 = (100, 200)
    circle_16(c3, 15)
    circle_32(c3, 15)
    circle_f(c3, 15)

#### Arrays

Once again, we will consider values constructed with named types to be expressions, rather than literals.

    a1 = Int[1, 3, 3] # expression of type array of Int
    a2 = [1, 2, 3] # array literal

`a1` is of known type and memory layout, but `a2` could match several possibilities.

    sum_16 = fn(a: []Int16) Int16
    sum_32 = fn(a: []Int32) Int32
    sum_64 = fn(a: []Int64) Int64
    sum_f = fn(a: []Float) Float

All four functions could take `a2` as an argument.

Only if there is ambiguity, such as in the cases of overloaded and generic functions,
will the array type default to the composite of the most natural types for each member.

A concrete expected element type applies independently to every element. Without
such context, a typed sibling is not an expected type. For `x: Int16`, `[x, 1, 2]`
therefore infers an array of `Int16 | Int` when those names denote distinct types,
but in a `[]Int16` result the literals are constructed as `Int16` after range checking.

For an explicit union element type, an already typed member keeps its identity.
For a literal, check applicability for each distinct member. A single applicable
member supplies the context. If several apply, use the ordinary lexical literal
default only if it is one of them; otherwise report ambiguity. If none apply,
report an element type error. Neither declaration order nor element order ranks
members. Storage priority within a constructor does not rank nominal types.
The declared union is never implicitly widened.

A computed array bound to an immutable local has one type across its uses,
including aliases. An unambiguous call can constrain an earlier overloaded
call on that same value. For example, if `pick` accepts either `[2]Int` or
`[]Int`, and `list` accepts only `[]Int`, then `pick(a)` followed by `list(a)`
selects the dynamic overload for `a = [x, 1]` with `x: Int`. This does not
reorder evaluation or construct the array again. An inferred result alone
does not break a tie. Independent instantiations of a reusable literal
template do not constrain one another.

Two calls can also identify a unique type together. If one accepts `Pair` or
`List` and another accepts `List` or `Numbers`, and all three shapes fit the
initializer, the same computed value must be a `List`. With several arguments,
the types must fit a single overload at each call; choices from different
overloads cannot be mixed. If no common type exists, the uses conflict. If
several remain, their order does not break the tie.

`mut` on a local array binding permits subsequent assignments in its declaring
scope. Each assignment binds a new value of the same type. A dynamic array may
change length; a fixed array must keep its declared length. An immutable alias
keeps the value it captured and does not inherit permission to reassign.

    values = mut Int[1, 2]
    saved = values
    values = [3, 4, 5]  # constructed as []Int
    values = saved      # restores the two-element value

A mutable binding is not a reusable literal template. A later call cannot
instantiate an already typed array with another element type.

Assigning another local array to a mutable binding captures the source's
current value, not a reference to its name. Subsequent assignments to either
name leave the other unchanged. The destination supplies context for an
unresolved initializer, but cannot change an established element type or
convert a dynamic array into a fixed array merely because the lengths agree.

`target = mut source` introduces an independently reassignable name for the
current array value. It neither re-evaluates the source initializer nor makes
`source` mutable. When `source` is a reusable literal template, this use
constructs a value and fixes the type of `target` only.

    source = mut Int[1, 2]
    target = mut source
    source = [3]          # target still holds [1, 2]
    target = [4, 5, 6]    # source still holds [3]

## Function Declaration

### Program entry and exit status

Only an `fx` declaration without a result type may return no value. All other
functions must return a value satisfying their result type on every normal exit.
Omission is distinct from `_`, which asks for result inference.

The primary module's entry point is a non-generic `main` with no parameters.
It may omit its result or return `Int`, `Nil`, `!Int` or `!Nil`. An explicit
union is also permitted if it has exactly one non-error alternative, `Int`
or `Nil`. The same rule applies after result inference. Ordinary return,
`try` and effect rules apply, including to a pure `fn` entry point.

The runtime calls `main` once. Normal completion without a result or with
`Nil` gives exit status zero. An `Int` supplies the exit code unchanged.
For a fallible result the runtime matches the success alternative by type,
not truth: `Nil` is a success even though it is false. The `else` case,
covering every returned error, gives exit status `1` without a diagnostic.
An application can handle errors itself to report them or choose a different
status. Discarding a result does not implicitly propagate an error.

    main = fx() { debug(42) }

Alternatively, a program can compute its exit code without performing I/O:

    main = fn() Int { 7 }

For example, this program exits with status `1` without printing anything:

    Problem = error ()
    main = fn() !Int { Problem() }

The program's result is separate from failure of the runtime itself. A
runtime failure takes precedence over the returned exit code. The host may
limit the range of exit codes observable by the parent process.

### Fully-qualified Names

A function is introduced with an identifier, as described above, but consider a function declared
in module `strconv`:

    atoi = fn(s: String) !Int { ... }

It will implicitly have the name `strconv.atoi`, but within the `strconv` model, or when it has been
imported into another module, it is not necessary to use the module-qualified function name.
However, `strconv.atoi` is not the entirety of the fully-qualified name. The full name may also include
selector types used to disambiguate overloads. Selector types are not a restatement of the full function
signature. Include only as many overload selectors as needed to distinguish one overload from another.
If there are overload selectors, the first selects the return type; subsequent selectors correspond
to the formal parameters in declaration order. A rest parameter's selector
`...Int` is distinct from both `Int` and `[]Int`. A bracket list can also declare generic type parameters:
`t` introduces an unconstrained parameter and `t: Addable` introduces a parameter constrained by
`Addable`. Binder declarations do not occupy overload-selector positions.

    atoi[!Int, String] = fn(s: String) !Int { ... }

There are several common declaration forms:

1. `name = fn(...) _`
   The compiler infers the return type from the function body. If different code paths return different
   types, the inferred result may be a union.
2. `name = fn(...) T`
   The function body is constrained to return `T` or a subset thereof.
3. `name[S] = fn(...) _`
   The compiler infers the return type from the function body, but the inferred type must match the
   first selector `S`.
4. `name[S] = fn(...) T`
   The explicit return type `T` must match the first selector `S`, and the function body is constrained
   to return `T` or a subset thereof.

When introducing an identifier into a namespace, such as a module, no two identifiers may be identical.
However, it is only necessary to explicitly include what would otherwise be implicit until the two
identifiers are no longer ambiguous.

A declaring scope may contain at most one generic function declaration for a given base name,
regardless of its arity, signature, or contracts. A second generic declaration with that name is an
error at the declaration. Non-generic overloads may share the name; concrete specializations of the
single generic declaration do not count as additional declarations. Generic functions are
monomorphized at compile time in the module where the generic declaration originates; they do not
exist as runtime generic entities. See *Function References*.

Consider a family of functions with different return types:

    atoi[!Int16] = fn(s: String) !Int16 { ... }
    atoi[!Int32] = fn(s: String) !Int32 { ... }
    atoi[!Int64] = fn(s: String) !Int64 { ... }

The complete identifier for the first function might be `atoi[!Int16, String]`, or the types may also
include the module names where they were declared, but the rules for scope resolution make it
unnecessary to use the most verbose version.

Suppose we only want to convert to type `Int`, but we want for convert from either a `String` or an
array of `Byte`:

    atoi[!Int, String] = fn(s: String) !Int { ... }
    atoi[!Int, []Byte] = fn(b: []Byte) !Int { ... }

When declaring the two functions, they only differ starting with the second type argument, so both
must be included in the function identifier.

Nilable and fallible selector types are especially useful because they are concise and often sufficient
to distinguish overloads. More complex return types should ordinarily be named and then referred to by
name rather than repeated verbosely in a selector list.

Invoking the functions have different ergonomic tradeoffs. In the first scenario, the arguments are
of matching times, so the version of the function with the desired return type must be specified:

    foo = atoi[!Int16]("123")
    bar = atoi[!Int32]("456")

In the second scenario, the type of the argument allows the compiler to resolve which version of
the function to invoke:

    foo = atoi("123")
    bar = atoi([]Byte['4', '5', '6'])

When argument types alone identify the overload, call-site selector brackets on
the function may be omitted, as above. Brackets after a **type** identifier
instead supply type arguments for parameterized types when inference cannot; see
*Parameterized types* under Type Constructors.

Source-level selectors identify overloads and specializations. How those
identities appear as swizzled runtime names is described under *Function
References*.

### Return Types

#### Union Types in Function Return Types

Tuppence supports concise union syntax for function return types, allowing functions to return values of multiple possible types.

##### Basic Union Return Type

A function can return a value of one of multiple types using the | operator:

    foo = fn() String | Int { ... }

This means foo can return either a String or an Int.

##### Error Shorthand

Appending `error` to a return-type union indicates that the function may also fail:

    get_value = fn() Int | String | error { ... }

If the return type has only one non-error member, the shorthand `!T` may be used:

    get_value = fn() !Int { ... }

`!Int` means `Int | error`. Here `error` requests inference of the error
alternatives returned or propagated by this function. Unlike `_`, which requests
inference of the whole result, it leaves the explicitly declared alternatives
in place. For example, if the only possible errors are `ErrOverflow` and
`ErrDivisionByZero`, the resolved result is `Int | ErrOverflow | ErrDivisionByZero`.
If none are possible, the result is a **union with one member, `Int`**, not
`Int`. The inferred error set may be empty without a diagnostic. The result
set may not be empty: a function returning bare `error` must return an error
value. With one inferred error type its result is a union of that one type.
The placeholder is not a value type, a tuple field type or a catch-all runtime
error tag. This use is distinct from declaring an error type.

An empty inferred set requires evidence. If the only evidence for a group
of functions is that each forwards another member's unresolved result in a
cycle, the compiler cannot infer the error set. It reports the cycle once.
Supply a complete result type on a function in the cycle to break that
dependency. Recursion itself is permitted; a caller's expected type does
not determine the producer's errors.

When recursive functions have independently established exits, infer the
smallest error sets consistent with all reachable returns. A direct return
or terminal `try` forwards the callee's escaping errors. A tested operand
of `||` does not forward its errors: they reach the fallback instead.
The fallback can itself return an error. For example, if `left` can return
`Problem` or the result of `right`, and `right` can return `Other` or the
result of `left`, both admit both errors. Replacing the forwarding return
in `left` by `right() || w` for an ordinary success value `w` leaves only
`Problem` escaping `left`; `right` still admits both.

For example, given `fetch = fn() !Int { 42 }` and `consume = fn(n: Int) Int { n }`,
`consume(fetch())` is invalid. `consume(fetch() || 0)` is valid even when the
fallback is currently unnecessary. A switch covering just `Int` is exhaustive
now; if a later change adds an error, the switch must handle it. An `else`
accepts the remaining alternatives even if there are none today.

`?Int` means `Int | Nil`.
These spellings do not introduce distinct types. A union argument may be
passed to a union parameter that accepts every alternative of the argument,
regardless of member order. It cannot be passed directly to a parameter
requiring just one concrete member, even if that is its only member. The
same rule applies to assignment and return. An `Int` can occupy a singleton
union of `Int`; going the other way requires narrowing. A union result carries
the actual member's type tag and value, never a tag for the union itself.
Widening preserves the concrete member and its value, even if the destination
uses a different physical representation. Repacking is not a semantic cast.
Narrowing requires evidence that the remaining possibilities fit the narrower
type; it never reinterprets a value based on its storage alone.

Fallibility is not a separate property of a callable. Different resolved
result unions give different signatures. Widening a returned value to a
covering union does not make the signatures identical.

##### Optional Parentheses for Clarity

Parentheses are allowed around return-type unions for readability:

    bar = fn() (String | Int) { ... }  # parentheses allowed

While parentheses do not change behavior, they can help visually distinguish unions in complex type signatures.

##### Examples With Multiple Types

    baz = fn() []Byte | Ok(Int) | Err(String) | error { ... }  # allowed
    qux = fn() ([]Byte | Ok(Int) | Err(String) | error) { ... }  # parentheses optional
    quux = fn() union(
      []Byte
      Ok(Int)
      Err(String)
      error
    ) { ... }  # equivalent verbose form

All three function signatures above are valid and equivalent.

##### Verbose Union Return Type

The multi-line `union(...)` form may also be used in function return types:

    get_value = fn() union(
      Int
      String
    ) {
      ...
    }

This form is especially useful when the return type has many members or when the members carry
annotations.

## Function References

A function reference is a first-class value that denotes a specific callable.
Every function reference carries a context field. The referenced function decides
whether that context is passed as a hidden parameter on invocation; the presence
of the field on the reference does not by itself require every call to supply a
non-empty context.

Direct named calls and inlining remain allowed. Taking a function as a value,
storing it in a module field, or otherwise forming a reference produces a value
that includes the context field.

    times_two = fn(x: Int) _ { x * 2 }
    apply = fn(f: fn(Int) Int, x: Int) Int { f(x) }
    result = apply(times_two, 21)   # 42; `times_two` as a reference carries context

### Generics and overload identity at runtime

Generic functions do not exist as runtime generic entities. They are specialized
(monomorphized) at compile time in the module where the generic declaration
originates. There are no runtime generic function values.

Source-level call resolution may still select an unambiguous overload or
specialization by inference without writing selectors at the call site. That is
separate from concrete runtime identity: when a specific overload or specialization
must be named as a distinct callable (for example in a swizzled symbol or a
concrete function reference), a base name alone is not sufficient. Overloads and
specializations are distinguished by selectors; runtime identity uses a swizzled
name that incorporates those selectors. Exact encoding of swizzled names is open.
Surface function types such as `fn(Int) Int` describe parameter and result schemas;
the universal context field is packaging on a function reference and is orthogonal
to that spelling.

The following remain open:

- Lifetime and ownership of the context carried by a function reference, empty
  context representation, and calling-convention or ABI details for the hidden
  parameter.
- Exact swizzling or mangling of selectors into runtime names, collision
  handling, and emission or deduplication of specializations.

## Function Invocation

Tuppence supports both standard function-calling syntax:

    foo = bar(baz)

and Uniform Function Call Syntax (UFCS):

    foo = baz.bar()

where the "receiver" becomes the first argument.

Functions may be invoked using ordinal arguments:

    foo = bar(baz, boom)

or using named arguments:

    foo = bar(baz: baz, boom: boom)

or using ordinal arguments followed by named arguments:

    foo = bar(baz, boom: boom)

Using a combination of ordinal and named arguments is convenient when some parameters have default arguments.

A decimal numeric label addresses a zero-based formal parameter slot, whether
or not that parameter has a name. For example, `bar(1: boom, 0: baz)` passes
`baz` to slot 0 and `boom` to slot 1. Unlabeled positional arguments form a
prefix; named and numeric labels follow in any order. A slot may be supplied
only once, including through different aliases or an overlapping positional
argument, and a numeric label outside the candidate's parameter list does not
match that candidate. Arguments are evaluated in source order, not slot order.
These rules apply to constructor calls as well as ordinary calls, and do not
otherwise change overload selection, generic binding, defaults, or currying.

### Trailing closures

In a [control header](#calls-in-control-headers), enclose the call and its
trailing closure together in parentheses: `if (apply(x) { |v| v * 2 }) > 0 { y }`.

A block supplied as the final callable argument of a call is an anonymous
generic closure. This syntax is not specific to rest parameters. If a rest
parameter precedes the callable, the closure is not part of the rest arguments.

For example, given `apply`, the two calls below have the same semantics:

    apply = fn(value: Int, transform: fn(Int) Int) Int { transform(value) }
    double[t] = fn(x: t) _ { x * 2 }
    a = apply(3, double)
    b = apply(3) { |x| x * 2 }

The callable parameter supplies the expected signature. In this example `x`
is `Int`, and the result must be compatible with `Int`. The closure follows
the same rules as a named generic function for inference, operation
requirements, overload resolution, effects, result checking, and compile-time
specialization. The call receives a concrete function reference, not a
runtime generic function.

#### Implicit block argument `it`

Every trailing closure binds `it` to its complete input, whether or not it
declares block parameters. The expected callable signature determines the
shape of that input. With one parameter, `it` is the parameter's value,
including when that value is itself a tuple or array. With multiple parameters,
`it` is the whole parameter tuple in formal order. With no parameters, it is
the empty parameter tuple. Omitting the parameter list does not imply zero
parameters.

    apply(3) { it * 2 }                 # equivalent to { |x| x * 2 }
    combine(3, 4) { it.0 + it.1 }      # equivalent to { |x, y| x + y }
    combine(3, 4) { |x, y| x + it.1 }  # y and it.1 denote the same value

Here `combine` expects a final callable of type `fn(Int, Int) Int`. The
arguments of the closure are the values supplied when it is invoked, not
the arguments passed to `combine` itself. Accessing `it.1` requires a value
with a second member; it does not establish that the closure takes exactly
two arguments. The same expression can work with one tuple-valued parameter.

Explicit block parameters bind names by the ordinary shallow destructuring
rules. They do not replace or narrow `it`. For example, `each` in
`examples/functions.tup` invokes its closure with one `Person`. Even when the
block ignores the third field or renames a field, `it` still denotes the
entire person:

    people.each() { |id, name, _| print(id, name, it.address) }
    people.each() { |(n: name)| print(n, it.id) }

For a single argument of type `Pair = type(a: Int, b: Int)`, `it.a + it.b`
and `it.0 + it.1` access the same fields. For `Pair = [2]Int`, use `it[0]`
and `it[1]` instead. Normal indexing rules still apply: `[]` is fallible;
`[]!` requires a proof that the index is in bounds.

An inner binding of `it` shadows the outer one. Bind an alias before entering
the inner scope to keep access to the outer value:

    people.each() { |id, name, _|
        person = it
        if id > 0 { print(person.address, name) }
    }

Inside the `if` branch, `it` denotes the condition's value, not the person.

When several overloads are possible, check the block against each candidate's
callable signature using ordinary generic inference. A use of `it` can rule
out a candidate but does not introduce a new overload preference.

#### Scope and return

Names in the closure resolve where the block is written, not where the
callee invokes it. Block parameters shadow outer bindings. Captures preserve
the values of outer bindings when the closure is formed; rebinding a name
later does not change the captured value. Forming the closure does not
execute its body.

An explicit `return` exits the innermost function, including a trailing
closure. The returned value contributes to that function's result type.
The final expression supplies the result on paths that complete normally.

    adjust = fn(n: Int) Int {
        value = apply(n) { |x|
            if x < 0 { return 0 }
            x
        }
        value + 1
    }

For `adjust(-3)`, `return 0` returns from the closure to `apply`. Execution
of `adjust` continues after the call, so its result is `1`.

## Scope Resolution

Unqualified names are looked up in the current lexical scope, then in
enclosing scopes. An overloadable operator follows the same
lookup rules as an unqualified call to its corresponding function name.

Only function declarations can introduce overloads. Within a scope, functions
with the same base name must have distinct selectors. A non-function binding
cannot coexist with a function declaration of the same base name in that scope.

For an unqualified call, first determine what the name denotes in the current
scope. If absent, continue in the enclosing scope. If it denotes one or more
function declarations, apply **Call matching priority** in that scope. Continue
outward only if none applies. Argument types and generic substitutions may
need to be determined together to decide applicability.

Any other binding stops the search for that name. A parameter or value alias
does not participate in overloading, even if its value is callable. The call
must be valid for that binding; neither a non-callable value nor an argument
mismatch permits fallback to an outer function. For example, a parameter
`foo: fn(Int) Int` hides all outer `foo` overloads, including one taking
`String`. A parameter `foo: Int` also hides them and cannot be called at all.

By contrast, the following inner declaration supplies an applicable overload:

    foo = fn() String { "foo 1" }
    bar = fn() String {
        foo = fn() String { "foo 2" }
        foo()
    }
    bar() # returns "foo 2"

Shadowing identifiers should be avoided, where possible, but this is the basic scope resolution order.

A module may export a set of independent functions, but frequently a module will export a type and a
set of functions for operating on that type. So, when a function is invoked using
Uniform Function Call Syntax, which is to say, like it were a method of a type, the module takes
precedence before local scopes.

Without UFCS:

    (Int, add, sub, mul, div) = import("int")
    div(mul(3, add(2, 2)), 2) # (2 + 2) * 3 / 2 = 6

With UFCS:

    Int = import("int").Int
    2.add(2).mul(3).div(2) # still 6

The operators in `(2 + 2) * 3 / 2` use the function names `add`, `mul`, and
`div` from the ordinary calls above. For example, `a + b` looks up `add`
exactly as `add(a, b)` does. If both a lexical overload and an overload from
the home module of `a`'s type match, `a + b` and `add(a, b)` use lexical lookup;
`a.add(b)` gives the receiver's home module precedence. Using an operator does
not bring a function into scope just because of an operand's type.

In a UFCS call, if no overload from the receiver's home module applies, lookup
falls back to lexical scopes.

For example, the "string" module may export a type `String` without a `mul` function, but one
could implement:

    mul = fn(s: String, m: Int) String {
        for acc, i = ("", 0); i < m {
            acc + s, i + 1
        }.0
    }

Then, one could invoke:

    "5".mul(5) # "55555"

Or, more naturally,

    "5" * 5 # "55555"

### Type-qualified Declarations

Tuppence allows defining values and functions directly associated with a type using type-qualified declarations. These declarations are always written in the form:

    Type.identifier = expression

or:

    Type.identifier = fn(...) { ... }

This enables encapsulation of constants and functions within a type's namespace.

Type-qualified declarations *must be in the same scope as the type they belong to*.
This ensures consistency and prevents modifying a type from an unrelated context.

If a type is *declared at the module level*, its *type-qualified members* must also be at the module level.

    Foo = type(x: Int, y: Int)

    Foo.default = Foo(x: 0, y: 0) # Allowed: Foo.default is set in the same scope

    Foo.describe = fn(self: Foo) String {
        "Foo(\(self.x), \(self.y))"
    }

If a type is declared inside a function, type-qualified members must also be declared inside the function.

    bar = fn() {
        Baz = type(a: String)

        Baz.example = Baz(a: "Hello") # Allowed: Declared in the same function scope
    }

Declaring type-qualified values outside of the scope where the type is defined is not allowed.

    Foo = type(x: Int, y: Int)

    bar = fn() {
        Foo.default = Foo(x: 0, y: 0)  # Error: Foo was declared at module scope, but this is inside a function.
    }

## Type Constructors

When a tuple type is declared in Tuppence, a default constructor is automatically provided.
`Type(...)` desugars to `Type.new(...)` and resolves ordinary `Type.new`
overloads; both explicit constructions and compiler-inserted literal defaults use
this same resolution path. Any ordinary function may also construct and return a
value of the type. Its return type does not make it type-qualified or make it a
candidate for a type call, and its name does not collide with `Type.new` merely
because it returns that type. For example:

    Foo = type(x: Int)
    make_foo = fn(x: Int) Foo { Foo(x) }
    a = Foo(123)       # Foo.new(123)
    b = make_foo(123)  # ordinary function call

#### Parameterized types

Generic type declarations may introduce type parameters in brackets, as in
`List[a]` or `Cons[a] = type(head: a, tail: List[a])`.

A type declaration may constrain individual parameters, for example
`Pair[a: Numeric, b] = type(first: a, second: b)`. Each parameter is local to
its declaration. A concrete argument for `a` must satisfy the full `Numeric`
contract. Unconstrained parameters impose no such requirement. `Range[a]`
remains unconstrained; operations on ranges may require additional capabilities.

At a use site, brackets immediately after a **type** identifier supply **type
arguments** when the specialized type cannot be inferred from constructor
arguments or surrounding context. When inference fixes the parameters, explicit
brackets may be omitted—for example, when argument types already determine the
generic parameters.

    my_empty = empty[Int]()
    ints_from_array = List.from_array([1, 2, 3])  # may omit [Int] when inferable

Brackets after a type name are **not** function overload selectors. Overload
selectors (return type first, then formal parameter types in declaration order)
apply only to **callable** names: unqualified functions, qualified functions, and
member calls such as `Type.new[Selector](args)`. Reusing overload-selector
semantics on a bare type head (for example, imagining `Type[Return, Formal](args)`
as overload disambiguation) is not part of the language; it would conflate type
instantiation with function overload resolution.

Overload disambiguation on constructors uses the **function** call form on `new`,
not brackets on the type alone: `Type.new[Selector](args)` is a `FunctionCall`,
while `Type[Arg](args)` is type argument application on a type constructor call.

When defining a new tuple type, a default constructor is automatically created with
parameters matching the fields of the type, including default values:

    Complex = type(a: Float, b: Float(0))
    Complex.new = fn(a: Float, b: Float(0)) Complex { it } # compiler supplied default

If Complex is part of a large module containing multiple types, its constructor remains unambiguous
because it is declared within its type's namespace:

    Complex = import("numeric").Complex
    c = Complex(2.2, 4.4)

### Defining Custom Constructors

You can define additional type-qualified functions that construct values of a type.
They are ordinary functions, and a type call specifically selects `Type.new`, not
other functions merely because they return that type.

    ErrorInComplexFormat = error ()
    # parse real and imaginary parts from string with format "a+b"
    Complex.from_string = fn(s: String) !Complex {
        a, b, ... = s.split("+").map { it.float() }
        switch (a, b) {
            (Float, Float) { Complex(a, b) }
            (Float, _) { Complex(a) }
            else { ErrorInComplexFormat() }
        }
    }

The default constructors will always provide a concrete instance of the type.
Additional constructors may elect to return unions with other types, such as `error` or `Nil`.

## Enum Declarations

An `enum` declares a closed set of named integer constants:

    Fruit = enum(
        apple
        banana
        cantaloupe
    )

Member names must be unique within the enum. The first member has value
zero unless it specifies an integer value. Each subsequent member without
an explicit value has the previous member's value plus one. An explicit
value restarts the count. Equal integer values in different enum types do
not make their members interchangeable. Each member is a constant of the declared enum type. For
example, `Fruit.apple` has type `Fruit` and can be used as a
[parameter or field default](#named-constants-as-defaults).

## Union Declarations

A union is a static constraint on a cell, such as a parameter, result, tuple
field or array element. Each value in the cell has one actual member type.
The union describes what may be stored and what is known on a read. For example:

    Result = []Byte | HttpError

The multi-line declaration form may also introduce named members:

    Result[a] = union(
        Ok(a)
        Err(String)
    )

Union members may include existing types, arrays, generic types, and newly introduced named tuple members.

The example above is equivalent to:

    Ok[a] = type(a)
    Err = type(String)
    Result[a] = union(
        Ok[a]
        Err
    )

Union membership follows set arithmetic over semantic type identities: combining
unions flattens their member sets, duplicate members occur only once, and member
order does not change the set. Aliases denote their target identity; distinct
nominal types do not become the same member merely because their shapes match.
This describes semantic membership, not a requirement to discard source order
from diagnostics or metadata.

`any` is the universal union. It admits every value type without enumerating
them. It is a resolved static type, not a request for inference. An array of
type `[]any` can contain an `Int`, a `Float` and a `String`. The array itself
has type `[]any` and can in turn occupy a cell constrained by `any`.

Admitting a member to a union or widening a union to a superset preserves the
actual member's identity. A cell constrained by `Int | Float` holding an `Int`
still supplies an `Int` when copied into a cell constrained by `any`. Neither
an anonymous nor a named union adds another layer of values. In contrast, a
nominal tuple containing a union field is itself a distinct value type.

Assignment, argument passing and return compare the possible members of unions
recursively, including named unions nested inside other unions. For example,
if `Choice = Word | Other` and `Twin = Word | Other`, a `Choice` can occupy
a `Twin` or `?Twin` cell. A `?Choice` cannot occupy a `Twin` cell because
`Nil` is not covered. `Choice` and `Twin` remain distinct types for exact
matching, overload selection and specialization: `Box[Choice]` is not
`Box[Twin]`. Admission does not change the source's static type.

Generic inference uses the static type at the use site, including any proven
narrowing. Given `Box[a] = type(value: a)` and
`makebox[t] = fn(v: t) Box[t] { (value: v) }`, if all that is known about `x`
is `any`, both `Box(x)` and `makebox(x)` produce `Box[any]`. Neither chooses a
specialization by inspecting the actual member at runtime.

A singleton union and its member are distinct generic arguments. For example,
`Box(fetch())` specializes on the union, while `Box(fetch() || 0)` specializes
on `Int`. The ordinary union rules apply after specialization.

Distinguish forming a union from narrowing it or joining equal branch types.
A test that narrows to a single member gives the branch binding that member's
type. If both branches produce `Int`, the conditional produces `Int`; if both
produce the same singleton union, that is their common type. For different
normally completing branch types, combine their member sets without treating
the join itself as a narrowing test. A missing `else` contributes
`Nil`, as described under *Conditional Tests*. Function-return values are
analyzed separately and are not added to the conditional's result set.

## Contract Declarations

A `contract` declares a required interface for types that satisfy it:

    Stringer[a] = contract(
        string = fn(a) String
    )

Contracts may require functions:

    Numeric[a] = contract(
        add = fn(a, a) a
        sub = fn(a, a) a
    )

and fields:

    HasIntID = contract(
        id: Int
    )

### Contract operation selectors

The contract declares its type parameters once. Inside a member signature,
`a` refers to the enclosing parameter; it does not introduce a new generic
function. As in a function declaration, only **introductions** of type
parameters are excluded from selector positions. References count.

    Ordered[a] = contract(
        eq? = fn(a, a) Bool
        lt? = fn(a, a) Bool
    )

Omit brackets when the name suffices. If written, selectors must agree with
the signature, result first, then input positions in order. For example,
`eq?[Bool, a]` is a valid prefix above; `eq?[a]` is not. Within one contract
declaration, give each same-named member enough leading selectors to
distinguish it from its peers. Distinct requirements need not select distinct
implementations.

    Constructible[a] = contract(
        new[a, 0] = fn(0) a
        new[a, 100_000] = fn(100_000) a
    )

An integer literal in a required input position asks whether the operation
can be called with that exact untyped value. It is neither a parameter type
nor a default. Compare integer selectors by value, not spelling: `100_000`,
`100000` and `0x186A0` identify the same requirement in this example. This
notation does not introduce value dispatch at ordinary call sites.

For a type parameter `a`, `a(0)` requires the same type-owned `new` as
construction of the substituted concrete type. A free function named `new`
does not qualify. The relation to the contracted type can be through the
result alone. Apply ordinary overload and literal representation rules at
specialization, without first converting the literal to `Int`. For example,
one constructor taking `internal.I32` can satisfy both requirements above;
a constructor taking only `internal.I8` cannot accept the second literal.

### Contract aliases and composition

Contracts describe capabilities, not membership. An alias such as
`UnsignedInt[a] = Numeric[a]` requires exactly the operations and fields of
`Numeric[a]`. It does not exclude types that provide additional operations.

For contracts, `|` forms the union of the **requirements**. A concrete type
must satisfy every requirement from both sides. For example:

    SignedInt[a] = Numeric[a] | contract(
        neg = fn(a) a
    )

Here `SignedInt` requires `neg` in addition to everything required by `Numeric`.
A type satisfying `SignedInt` therefore also satisfies `UnsignedInt` as defined
above. `@type:implements` asks the compiler to verify conformance; the annotation
is not required for a type to satisfy a contract.

### Contracts on generic calls

A generic function can declare a contract explicitly or imply one by using
operations on a type parameter. For example, `v + v` requires the addition
function for `a`, with a result compatible with the declared return type:

    double[a] = fn(v: a) a {
      v + v
    }

The same requirement can be named and used in the signature:

    Addable[a] = contract(
      add = fn(a, a) a
    )

    double[t: Addable] = fn(v: t) t {
      v + v
    }

In the explicit form, `t: Addable` declares a type parameter and constrains it;
`Addable` is not itself a parameter or result type. All uses of `t` in the
signature share a single concrete type, not merely a common contract. No overload
selector is needed to introduce `t`. Required operations are functions, not methods;
operator syntax and UFCS do not change that distinction.

In `keep[t] = fn(xs: []t) []t { xs }`, passing a value of type `[]Small`
binds `t` to `Small`, not to the array or its storage representation. A
parameter `[2]t` requires a fixed array of length two. The same `t` in other
parameters must agree with the inferred element type. An alias for `Small`
agrees; a distinct type with identical storage does not. A bound on `t` is
checked against the element type.

`keep[Small]([])` constructs an empty `[]Small`. An established argument type
can supply the same context: given `choose[t] = fn(a: []t, b: []t) []t { a }`
and `xs: []Small`, `choose([], b: xs)` also constructs an empty `[]Small`.
Without an element constraint, `keep([1, 2])` uses the ordinary integer
default and `keep([])` has insufficient information. The result of
`keep(Small[1, 2])` is a concrete `[]Small`, not another literal template.

When the function result is inferred, each return path determines its own
array type. For example, `if stop { return [1] }` followed by `Small[2]`
contributes `[]Int` and `[]Small` if `Small` is distinct from `Int`. The
result is a union of those array types, not an array of their element union.
Neither exit supplies literal context to the other. Repeated alternatives
count once; distinct fixed lengths remain distinct alternatives.

A declared union of array types permits a subset of its alternatives on any
path. A single alternative must accept the **whole** initializer. For example,
`fn() ([]Int8 | []Int16) { [1, 128] }` constructs `[]Int16`. If several
alternatives with the same shape apply, prefer the independently inferred
element type when present. Otherwise require an explicit array type. Neither
variant order nor storage width breaks a tie. A value already typed as an
array is not reconstructed, and every possible result of a forwarded call
must be permitted by the declaration.

Each top-level generic type parameter has at most one effective contract.
Without an explicit bound, the effective contract comes from the function
body. With an explicit bound, the declared contract is the effective contract:
every call using the parameter (including an operator lowered to a function
call) and every field access on it must be covered by that contract. Diagnose
an uncovered use at its source location in the generic body, even if the
function is never called. Do not silently add the missing requirement to the
explicit contract. The implicit requirements must be a subset of the declared
requirements; equality is allowed, and the declaration may require more than
the body uses. A field's type may itself be constrained by a contract;
that nested constraint is not another top-level contract on the original
parameter. A parameter with no requirements needs no contract.

After matching the call's arguments to the signature, the compiler checks the
effective contracts for the resulting concrete types before
specializing the generic function. An unsatisfied requirement makes that
candidate inapplicable. If the call cannot resolve, report the failed
requirement at the call site and point to the operation or declaration that
introduced it. For example, an argument of type `T` without a suitable
`add(T, T) -> T` should fail at the call to `double`, not inside its specialized body.

## For Loops

In `for item in items(x) { use(item) }`, the block is the loop body.
See [Calls in control headers](#calls-in-control-headers) for how to supply
a trailing closure to a call in the header.

A `for` body is loop control flow, not a trailing closure. Its iteration
bindings, carried values, steps, and `break` results follow the loop rules
below. A `return` inside the loop exits the function containing it. If that
function is itself a trailing closure, the `return` exits that closure.

A `for` loop may be a little unusual in a functional language, but consider this: In a functional language with tail call optimization, the recursive calls are transformed into a loop under the hood. The functional semantics of immutable values are preserved without creating a dangerous number of stack frames.

Tuppence `for` loops also preserve functional semantics while providing familiar syntax
and, at least in some cases, improved readability.

Tuppence supports several forms of `for` loops:
  1. Traditional `for` loops with an `initializer`, `condition`, and optional `step expression`.
  2. Infinite `for` loops without a condition that use `break` statements to exit.
  3. `for`...`in` loops for iterating over iterable collections, including arrays, ranges, and user-defined iterables.

In every `for` loop with an initializer, the step and the values supplied by
`break` and `continue` must match the initializer's shape. `break` supplies the
loop result; `continue` supplies the next loop-carried value. A bare `break` or
`continue` supplies `nil` in these loops and is valid only if `nil` is compatible
with the initializer. A mismatched `break` is an error, not another alternative
in the result union.

### Traditional for Loops

A conventional `for` loop consists of:
  - An initializer (mandatory)
  - A condition (mandatory)
  - A step expression (optional, placed either in the loop header or at the end of the block)

A condition-only traditional loop without an initializer is not a defined form.
An infinite `for` may instead omit the header entirely.

On normal termination, when the condition becomes false, the loop returns the
final loop-carried value, which has the initializer's shape. If the condition is
false on the first iteration, it returns the initializer value.

A `break` exits immediately with its supplied value. The result type combines
the normal result type with the types of valid `break` values, forming a union
when those types differ.

Example:

    sum = for acc, i = (0, 0); i < 10; (acc + i, i + 1) {}

If the step expression is omitted from the header, it must appear as the last expression inside the block:

    sum = for acc, i = (0, 0); i < 10 {
        (acc + i, i + 1) # step expression
    }

The step expression, whether located in the header or at the end of the block, must be compatible with the initializer.

### Infinite Loops (No Condition)

An infinite loop has no normal exit. Its result type is determined by its
valid `break` values. With an initializer, each `break` must match the
initializer's shape. Without an initializer, `break` may supply any result
value; a bare `break` yields `nil`.

Example with a single initializer:

    result = for i = 0 {
        if i >= 10 { break i }
        i + 1
    }
    # result is Int(10), determined by break i

Example with a tuple initializer:

    sum, _ = for acc, i = (0, 1) {
        if i > 10 { break (acc, i) }
        (acc + i, i + 1)
    }
    # The loop yields (55, 11); sum is 55.

Here `break acc` and `continue acc` would both be errors: each supplies a
single integer instead of the pair.

### Continue Expressions

In a loop with a loop-carried value, `continue` without an expression is
equivalent to `continue nil`; it does not implicitly reuse the current value.
The supplied continuation value must be compatible with the carried value, so
bare `continue` is an error when `nil` is incompatible with it.

In a loop without a loop-carried value, a bare `continue` is allowed, but
`continue` with an expression is an error, including `continue nil`. There is
no next loop-carried value to supply in that case.

`continue` ends the current body and, when the loop carries a value, supplies
the next loop-carried value directly. It bypasses the step expression whether
it appears in the header or at the end of the body. In a `for`...`in` loop,
it does not bypass iteration: the next iteration still obtains its next value
from the iterable.

### for ... in loops

The `for`...`in` loop is designed for iterating over iterable collections and ranges. The syntax mirrors conventional `for` loops but replaces the condition with an iterable expression.

    for i, value in numbers {
        print(i, value)
    }

Tuple destructuring allows named access to structured data:

    for (k: key, v: value) in hash_map {
        print(k, v)
    }

#### Step Expressions in for...in Loops

A `for`...`in` loop may optionally include an initializer and a step expression, just like a traditional for loop.

    sum = for acc = 0; n in numbers; acc + n {}

This behaves as:
  - acc starts at 0.
  - n iterates over numbers.
  - The loop accumulates acc + n at each step.
  - The final value of acc is returned.

With an initializer, normal completion returns the final loop-carried value;
if the iterable produces no elements, it returns the initializer value. A
`break` instead exits immediately with a value matching the initializer's
shape, not the iteration binding. The result type combines the normal result
type with the types of valid `break` values, as in a conditional loop.

Similarly, an index can be managed alongside iteration:

    for i = 0; a, b in collection; i + 1 {
        print(i, a, b)
    }

If no initializer is present, normal completion evaluates to `nil`. A `break`
instead exits immediately with its supplied value, or `nil` when no expression
is supplied. The loop's result type includes `Nil` and the types supplied by
its `break` expressions; distinct types form a union.

## Switch and Pattern Matching

In `switch f(x) { 1 { y } else { z } }`, the braces after `f(x)` enclose
the cases. If `f` takes a trailing closure, write the subject as
`(f(x) { |v| v })`; see [Calls in control headers](#calls-in-control-headers).

`switch` evaluates an expression and compares it against one or more case patterns:

    switch value {
        1 { "one" }
        2, 3, 4 { "small" }
        5..9 { "medium" }
        else { "large" }
    }

Cases may match:

- constants
- type names
- comma-separated lists of match elements, including type names, constants and ranges
- tuple patterns
- labeled tuple patterns
- array patterns

To match several types in one case without naming a union, list the types
separated by commas. For example, with `elem` drawn from `[]any`:

    switch elem {
        Int, Float { |n| print_number(n) }
        String { |s| print(s) }
        else { print("Unexpected type") }
    }

The compiler infers `Int | Float` for `n` and `String` for `s`. The comma
separates alternatives for **one** binding. A named union pattern such as
`IntOrFloat` tests membership in its alternatives, not whether the value
previously occupied a cell declared `IntOrFloat`.

For a case listing types, intersect the types still possible on entry with
the union of the listed member sets. Infer the whole-value block parameter's
type from that intersection, not from uses in the block. If `elem` instead
has static type `Int | String`, the first case above binds `n` as `Int`.
Likewise, after an earlier case handles all `Int` values, an `Int, Float`
case can bind only `Float` if that type remains possible. Matching a particular
integer constant does not eliminate all `Int` values from subsequent cases.

A finite list of individual types cannot exhaust `any`. Use `else` for the
remaining values. A catch-all establishes no additional type restriction.

Patterns may destructure the matched value through block parameters:

    switch value {
        Point(x: 0, y: 0) { "origin" }
        Point { |x, y| "(\(x), \(y))" }
        [head, ...] { |first, ...rest| "\(first): \(rest)" }
    }

### Reachability and diagnostics

Check each type case against the possibilities remaining after earlier cases.
A **whole case** that provably cannot match is an error. A case that can
match is valid even if some of its listed alternatives cannot.

For example, given `elem: Int | String`:

    switch elem {
        Int, Float { |n| print_number(n) }
        String { |s| print(s) }
    }

Here `n` is `Int`. Warn about `Float` without rejecting the program. The same
rule applies if an earlier case already handled every `Float`. A separate
`Float` case in either situation would be an error.

A named union counts as one written alternative. If `IntOrFloat` denotes
`Int | Float`, replacing `Int, Float` above with `IntOrFloat` still binds
`n` as `Int`, with no warning. If no member can match, a case consisting
only of `IntOrFloat` is unreachable.

When the handled cases exhaust a union, `else` is optional. Accept an explicit
`else` silently even when coverage is complete. When exhaustiveness is required
and cases are missing, report an error identifying the uncovered types where
possible.

## Try Expressions

Tuppence provides `try` for propagating error-like return values:

    value = try read_value()

`try expression` evaluates the expression and returns early from the current function when the result is
an `error` member. Propagation preserves that member's identity and value
when the enclosing result admits additional alternatives. On the non-error
path, `try` yields the non-error value. The test is membership, not truth:
a successful `Nil` continues.
If every possible result of the operand is an error, `try` cannot initialize
a binding or supply an argument: it has no non-error value to yield. It may
still propagate the error directly from the function. An arm that only
propagates an error contributes no value to a conditional's result, but
another arm can supply one.

`try` takes a full expression, including when it appears as an operand of a binary
operator. For example, `sum + try read_value() + extra` groups as
`sum + (try (read_value() + extra))`. To apply `try` to just the call, write
`sum + (try read_value()) + extra`.

`try` also distributes through chained expressions such as member access and `|>` pipelines.

## Operator Details

Overloadable operators are syntactic sugar for unqualified function calls,
with the same lexical lookup as the corresponding spelled-out call, not UFCS,
except for the untyped constant operations specified under *Simple Literals*.
Most operators delegate to functions that can be redefined, except for certain core operators that must
be handled by the compiler (e.g., `=`, `.` for dereferencing, and logical short-circuiting operators `&&` and `||`).

### Assignment (=)

Assignment binds a value to an identifier. Unlike other operators, `=` is not overloadable.

    x = 10
    y = x + 5  # y is 15

### Equality (==)

Equality comparison is handled by the function `eq?`.

    eq?(3, 3)   # true
    eq?("abc", "def")  # false

This function can be overridden for custom types.

### Pattern Matching (=~)

The `matches?` function determines if a value matches a pattern.

    matches?("hello", "\w+") # true (regex match)

### Comparison (<, >, <=, >=, <=>)

Comparison operators map to `lt?`, `gt?`, `lte?`, `gte?`, and `compare_to`. The `compare_to` function returns:

    -1 if left-hand side is smaller,
    0 if both are equal,
    1 if left-hand side is larger.

### Arithmetic (+, -, *, /, %)

Arithmetic operators are function calls:

    add(5, 3)   # 8
    sub(10, 4)  # 6
    mul(6, 7)   # 42
    div(8, 2)   # 4
    mod(10, 3)  # 1

The intended core numeric library provides checked arithmetic versions (`?+`,
`?-`, etc.) that can return an error, and unchecked division that returns zero
for a zero divisor. These are library behaviors, not compiler-enforced semantics
for every overload: typed operators resolve to the functions in lexical scope,
and replacement types or functions may define different rules. This does not
override the compile-time error for division by zero in an untyped numeric
constant expression.

    checked_add(Int32.max, 1)  # error

Untyped integer constant division rounds the quotient toward zero. For a nonzero
divisor, its remainder satisfies `a = (a / b) * b + (a % b)` using mathematical
values. For example, `-7 / 3` is `-2` and `-7 % 3` is `-1`. The intended core
integer operations follow the same quotient and remainder convention, but typed
operations use the selected overload's behavior. Core integer remainder by zero returns zero in the unchecked form and an
error in the checked form. Remainder by zero
in an untyped numeric constant expression is a compile-time error.

### Core integer operations with Int

The core library provides explicit overloads between each fixed-width integer
and `Int` in either order. `Int` currently aliases `Int64`; there is no second
set of declarations for that identity. These are ordinary overloads, not
implicit narrowing casts. No general promotion between unrelated widths is
implied.

- Addition, subtraction, multiplication, division, exponentiation, bitwise
  operations and shifts return the left operand's type. In particular, the
  result width of a commutative operation can depend on operand order.
- `mod` and the success value of `checked_mod` retain the dividend's type.
  The remainder has the dividend's sign when nonzero. A wider divisor is
  never truncated to the dividend's width before computing the remainder.
- Comparisons use mathematical values, not unsigned reinterpretation of
  negative numbers. Predicates return `Bool`; `compare_to` returns `Int`.
- Core unchecked integer arithmetic wraps at the result width. Operands are
  not narrowed before division or remainder. Division by zero and negative
  integer exponents yield zero. The minimum signed value divided by -1 wraps
  to itself; its remainder is zero. Zero to the zeroth power is one.
- Checked add, subtract, multiply, divide, remainder and power return an error
  on an unrepresentable result, zero divisor or negative exponent. A representable
  remainder does not require a representable quotient.
- Bitwise results use the low bits of the left operand's width, sign-extending
  negative inputs as needed. Shift counts outside `[0, width)` yield zero.
  Left shifts discard high bits; right shifts of signed values extend the sign.

For example, `Int8(-128) / Int(10)` yields `Int8(-12)`, and the corresponding
remainder is `Int8(-8)`. Likewise, `UInt64(255) % Int(16)` yields `UInt64(15)`.
String byte indexes and integer bit indexes accept signed and unsigned
integers of every core width. Reject negative or out-of-range string indexes
before accessing memory. Out-of-range bit reads return false.

### Lossless numeric constructors

For a typed numeric argument, `Target(x)` accepts the same type or a source
whose entire value range is exactly representable. These explicit constructors
are not implicit casts. Type aliases use the same constructors as their targets.

- Signed and unsigned integers widen within their own families. Signed integers
  also accept strictly narrower unsigned integers.
- `Float32` accepts `Float16`; `Float64` accepts both smaller floats.
- `Float16`, `Float32` and `Float64` accept signed and unsigned integers up
  to 8, 16 and 32 bits respectively. `Float64(UInt64(...))` is not lossless
  for every input, regardless of whether a particular value fits.

A checked operation in `Numeric` returns `!a`, where `a` is the success
value type. For example, `checked_add = fn(a, a) !a` requires a provider
returning `!Int8` when `a` is `Int8`. Even with no inferred errors, the result
is a union. A plain `Int8` result does not satisfy
this requirement, nor does a fallible result satisfy a plain requirement.

### Explicit numeric conversion to Int

`Numeric[a]` requires `int(a) Int`. All core integers and floats provide it.
`x.int()` is an explicit function call, not an implicit cast or a constructor.
It preserves representable integers and truncates floats toward zero, so
`(-3.75).int()` yields `-3`. Numeric constructors remain lossless.

The provisional behavior for values outside the `Int` range is saturation
at the nearest bound (including infinities); NaN yields zero.

### Core numeric formatting

Each core integer type exports a concrete `string` overload accepting a base
from 2 through 16 (default 10). Only the private `format_int` helper is generic.
It takes the magnitude of the remainder with `abs`, never of the entire input.
Its `IntegerFormat` bound requires `div(a, Int) a` and `mod(a, Int) a` in
addition to `Numeric`. The expression `n.mod(base).abs().int()` converts only
an already bounded digit, never the entire dividend. `digits[digit]` therefore
resolves to `index(String, Int) !Byte` without a generic indexing requirement.

`Float16` and `Float32` widen to `Float64` and delegate
to its one-argument `string` overload. Float formatting is decimal, may use an
exponent, and does not accept a radix. The initial implementation distinguishes
negative zero and handles infinities and NaN. Precision controls and exact
rendering conventions are not yet specified.

### Exponentiation (^)

The `^` operator in Tuppence is used for exponentiation (raising a number to a power).
It corresponds to the `pow` function.

    result = base ^ exponent

this is equivalent to:

    result = pow(base, exponent)

Examples:

    x = 2 ^ 3   # x = 8
    y = 5 ^ 0   # y = 1
    z = 9 ^ 0.5 # z = 3.0 (square root of 9)

### Bitwise Operators (&, |, ^)

These operators perform bitwise logic:

    and(0b1010, 0b1100)  # 0b1000
    or(0b1010, 0b1100)   # 0b1110

### Bit Shifting (<<, >>)

Bitwise shifting operators shift bits left or right. These call shl(a, x) and shr(a, x), which must be implemented for numeric types.

    shl(0b0001, 2)  # 0b0100 (shift left)
    shr(0b0100, 1)  # 0b0010 (shift right)

Compound assignment variants (<<= and >>=) update in place:

    x = mut 1
    x <<= 3  # x is now 8

### Indexing ([])

Indexing calls `index(array, key)`. This can be overloaded for custom collections.

In `f[t](x)`, a bare identifier `t` may be an index or an overload selector.
If `f` is an array of functions and `t` is an integer index, the expression
invokes the selected element with `x`. If `t` denotes a type, it may select an
overload of `f`. Resolve these alternatives in context, deferring the choice
when it depends on a generic binding. If both interpretations match, the call
is ambiguous. Writing `(f[t])(x)` explicitly requests indexing.

    index(my_array, 2)  # Get 3rd element

### Chaining (|>)

The pipe operator passes results between functions:

    "hello" |> upper() |> print()  # "HELLO"

Equivalent to:

    print(upper("hello"))

### Logical Operators (&&, ||)

Logical AND (`&&`) and OR (`||`) short-circuit, meaning evaluation stops early.

    false && expensive_function()  # `expensive_function` is never called
    true || expensive_function()   # `expensive_function` is never called

### Dereferencing (.)

The dot (`.`) operator accesses tuple fields, module members, and function calls.

    point = (x: 3, y: 5)
    print(point.x)  # 3

An update after the dot replaces fields by name or zero-based decimal index in
declaration order. Each selector must identify a distinct existing field at compile
time. An identifier denotes the literal field name, even if a variable has the same
name. The result preserves field labels and the values of all other fields.

    moved = point.(x: 8)
    print(moved.x)  # 8
    print(point.x)  # 3
    moved = point.(0: 8)  # equivalent to point.(x: 8)
    pair = (3, 5)
    swapped = pair.(0: pair.1, 1: pair.0)  # (5, 3)

### Logical and Bitwise Negation (! and ~)

#### Boolean Negation (!)

The ! operator negates a boolean value and is overloadable via the `not` function.
It is commonly used in logical expressions.

    not(true)   # false
    not(false)  # true

Using the operator:

    !true   # false
    !false  # true

For a value `foo` whose type is annotated with `@bool`, `!foo` means
`not(true?(foo))`.

#### Bitwise Negation (~)

The `~` operator inverts all bits of an integer (bitwise NOT).
This operation is also overloadable via `not`, keeping naming consistent with other bitwise operations.

    not[Int8] = fn(x: Int8) Int8 {
        x.xor(-1)  # Flips all bits
    }

    not[Int16] = fn(x: Int16) Int16 {
        x.xor(-1)
    }

    not[Int32] = fn(x: Int32) Int32 {
        x.xor(-1)
    }

Using the operator:

    ~0b00001111  # 0b11110000
    ~42          # -43 (in two's complement)

For user-defined types, the ~ operator invokes the not function:

    Flags = type (bits: Int8)

    not[Flags] = fn(f: Flags) Flags {
        Flags(~f.bits)
    }

    f = Flags(0b10101010)
    ~f  # Flags(0b01010101)

## Dynamic Array Instantiation

Tuppence allows creating dynamic arrays with a specified capacity. This ensures memory is preallocated, avoiding frequent resizing.

    arr = array(Int, 10)  # Creates a dynamic array of Int with capacity 10
    evens = array(Int, n) { |i| i * 2 }  # Creates [0, 2, 4, ...] up to n elements

  - The first argument is the type of elements.
  - The second argument is the initial capacity (optional, defaults to 0 if omitted).
  - When a block is provided, it is invoked once per index to produce the initial elements.

The built-in function `array` is joined by `cap` and `len`.

    numbers = mut array(Int, 5)   # Allocates space for 5 integers but is empty initially
    numbers <<= 42                # Appends a value
    print(len(numbers))           # 1 (not 5, since length starts at 0)
    print(cap(numbers))           # 5

## Fixed-Size Array Initialization

Fixed-size arrays are preallocated with a specific size and do not grow dynamically.
The initialization block determines how values are assigned.

### Examples

1. Specify a Single Default Value

Use one value to fill the entire array.

    Zeroes = [5]Int
    z = Zeroes[0]     # [0, 0, 0, 0, 0]

All elements are initialized to zero.

2. Specify All Values

Provide explicit values.

    Colors = [3]String
    c = Colors["red", "green", "blue"]  # ["red", "green", "blue"]

Must match exactly the array's size.

3. Index-Based Initialization

Initialize using the index.

    Indices = [8]Int
    idx = Indices { it }  # [0, 1, 2, 3, 4, 5, 6, 7]

Each element gets its index value.

4. Multi-dimensional Arrays

The fixed-size array type is recursive, allowing direct declaration of multi-dimensional arrays:

    Matrix = [3][3]Int  # A 3x3 matrix of integers
    Cube = [2][2][2]Int  # A 2x2x2 cube of integers

These can be initialized with nested array literals:

    m = Matrix[
        [1, 2, 3],
        [4, 5, 6],
        [7, 8, 9]
    ]

    c = Cube[
        [  # First layer
            [1, 2],
            [3, 4],
        ],
        [  # Second layer
            [5, 6],
            [7, 8],
        ],
    ]

The type of inner arrays is inferred from the outer array type, so there's no need
to specify the type of each inner array. For example, in the Matrix initialization above,
each inner array is automatically inferred to be of type [3]Int.

Accessing elements uses chained indexing:

    first = m[0][0]  # 1 (first row, first column)
    middle = m[1][1]  # 5 (middle of matrix)
    last = m[2][2]  # 9 (last row, last column)

    corner = c[0][0][0]  # 1 (first element of cube)
    center = c[1][1][1]  # 8 (last element of cube)

## Tuppence Type System

### Integer Types

Tuppence provides both signed and unsigned integer types of various bit widths. The naming convention follows `IntN` for signed integers and `UIntN` for unsigned integers, where `N` represents the bit width:

| Signed Type | Unsigned Type | Alias |
|------------|--------------|-------|
| `Int8`  | `UInt8`  | `Byte` (alias for `UInt8`) |
| `Int16` | `UInt16` | - |
| `Int32` | `UInt32` | `Rune` (alias for `Int32`) |
| `Int64` | `UInt64` | - |

- **Signed integers** (`Int8`, `Int16`, `Int32`, `Int64`) support both positive and negative values.
- **Unsigned integers** (`UInt8`, `UInt16`, `UInt32`, `UInt64`) only support non-negative values (0 and above).
- **`Byte` is an alias for `UInt8`**, making it clear when working with raw byte-level data.

### Character Representation
- **`Rune` is an alias for `Int32`**, representing a Unicode code point.
- Tuppence does not have a dedicated `char` type; instead, `Rune` provides full Unicode support.
- Character literals use single quotes and are interpreted as their corresponding `Rune` integer values:
  
  ```tuppence
  a = 'A'  # Equivalent to 65
  euro = '€'  # Equivalent to 8364
  ```

### Type System Properties
- Values are immutable. Passing the same value to two parameters gives both the
  original value. Computing an updated value leaves every still-accessible copy
  of the original unchanged. The implementation may share or reuse storage
  whenever it preserves these observations.
- Integer types are fixed-width, except for Int and UInt, which adjust to the architecture's natural word size.

- Type aliases (such as `Byte` and `Rune`) provide better readability but do not introduce new underlying types.

### Operations
- Signed integers support arithmetic and bitwise operations (`+`, `-`, `*`, `/`, `&`, `|`, `^`, `<<`, `>>`).
- Unsigned integers support the same operations but disallow negation (`-x`), ensuring safe unsigned arithmetic.
- `UIntN` to `IntN` conversions must be explicit, and truncation rules apply when converting to a smaller bit width.

### Example Usage
```tuppence
x = Int32(100)
b = Byte(255)
r = Rune('λ')

sum = UInt64(x) + UInt64(b)
print(sum.string())  # "355"
```

## Contract Annotations

In Tuppence, **contracts** define a set of required functions that a type must implement. To formally associate
a type with a contract, we use **annotations**.

Tuppence supports **contract annotations** using the `@type:implements` directive, which allows a type to
explicitly declare that it conforms to a contract. The compiler will enforce this by checking whether all 
required functions are correctly implemented.

### Syntax

```tuppence
@type:implements module.ContractName
TypeName = type(...)
```
- `module.ContractName` must be a **valid contract**.
- `TypeName` must implement all required functions.

### Example: Declaring an Unsigned Integer Type

Tuppence includes `UnsignedInt[a]`, a contract for unsigned integer types.
We can declare a custom `UInt24` type and specify that it conforms to `UnsignedInt`.

```tuppence
@type:implements core.UnsignedInt
UInt24 = type(lo: UInt8, mid: UInt8, hi: UInt8)
```

This means:
- `UInt24` must implement all functions required by `core.UnsignedInt`.
- If it fails to do so, the compiler will repport an error.

### Example: Declaring a Numeric Type

A `BigDecimal` type can declare that it satisfies the `math.Numeric` contract.

```tuppence
@type:implements math.Numeric
BigDecimal = type(value: []Byte)
```

`BigDecimal` must implement functions like `add`, `sub`, `mul`, and `div`.  
If it does not provide these functions, compilation will fail.

### Compiler Behavior

When encountering `@type:implements`, the compiler will:

1. Resolve the referenced contract (`core.UnsignedInt`, `math.Numeric`, etc.).
2. Verify that all required functions are implemented for `TypeName`.
3. Report an error if:
   - The referenced contract does not exist.
   - `TypeName` does not provide all required functions.

## Type Introspection with typeof

`typeof` retrieves a uniform type descriptor for any value or type.

    typeof(expression)

Returns a type descriptor, which can be used for type comparisons and introspection.

If `typeof` is applied to a literal, the result is resolved at compile-time.

To check if a value is an instance of a type:

    if typeof(x) == typeof(Int) {
        print("x is an integer")
    }

## Inline `for` Loops

The same [control header rule](#calls-in-control-headers) applies to
`inline for` as to `for`.

Inline `for` loops in Tuppence allow compile-time iteration over fixed-size structures, such as tuples. These loops are fully unrolled at compile time and enable operations like tuple transformation, filtering, or field-based computations.

### Syntax

An `inline for` loop follows this structure:

```tuppence
new_tuple = inline for acc = (); name, value in some_tuple {
    # Compile-time transformation logic
    (...acc, name: modified_value)
}
```

- The loop iterates over `some_tuple`, producing named tuples `(name: Symbol, value: T)`, where `T` is the type of the corresponding tuple field.
- The `acc` variable accumulates the transformed values as a new tuple.
- Each iteration appends a new field to `acc`, potentially modifying field names and values.
- The loop is unrolled at compile time, ensuring efficient and predictable behavior.

### Example: Transforming Tuple Fields

```tuppence
ABC = type(a: Int, b: String, c: Float)
abc = ABC(1, "Hello", 5.5)

def = inline for acc = (); name, value in abc {
    switch name {
        :a { (...acc, d: value + 1) }
        :b { (...acc, e: value + " World") }
        :c { (...acc, f: value + 4.5) }
    }
}
```

Result:
```tuppence
def == (d: 2, e: "Hello World", f: 10.0)
```

### Compile-Time Constraints

- The tuple fields are iterated in declaration order.
- The `name` must be a known symbol at compile time; dynamic field generation is not permitted.
- The `value` is statically known per iteration, allowing type specialization.

### Use Cases

- Renaming or restructuring tuples
- Compile-time tuple field validation or filtering
- Extracting metadata or generating derived values

## Tuppence Meta Functions and Use Cases

Tuppence introduces `$()` as a compile-time meta-function mechanism, allowing key-value pairs in labeled tuple syntax. The compiler resolves these expressions at compile-time, embedding values or executing safe operations. The parsing phase treats `$()` as a labeled tuple, while the semantic phase determines validity and execution.

### General Syntax

```tuppence
$(key: value, key2: value2)
```

- `key`: Identifies the meta-function (e.g., `file`, `hash`, `env`).
- `value`: Can be a string, expression, or compile-time evaluable function.
- Order of keys does not matter, as names provide disambiguation.

### Use Cases

#### 1. File Embedding

Embed file contents as a string at compile-time:

```tuppence
data = $(file: "config.json")
```

Equivalent to:

```tuppence
data = "{\"key\": \"value\"}"
```

Embed a file as a function that returns the content:

```tuppence
get_config = $(embed: "config.json")
```

Equivalent to:

```tuppence
get_config = fn() String { "{\"key\": \"value\"}" }
```

#### 2. Environment Variables

Retrieve environment variables at compile time:

```tuppence
home_dir = $(env: "HOME")
```

Equivalent to:

```tuppence
home_dir = "/Users/alice"
```

#### 3. Compile-Time Hashing

Compute a hash at compile-time:

```tuppence
hash_value = $(hash: "hello", algorithm: "sha256")
```

Equivalent to:

```tuppence
hash_value = "2cf24dba5fb0a30e..."
```

#### 4. Including Other Tuppence Files

Include another file at compile-time:

```tuppence
$(include: "config.tup")
```

### Error Handling and Validation

- If a required file is missing: **Compiler error**.
- If an expression is not compile-time evaluable: **Compiler error**.
- If an unknown key is used: **Compiler error**.

## sizeof build-in function

Tuppence does not treat `sizeof` as a reserved keyword. Instead, it is a built-in function that follows normal scope resolution:

- Shadowing Allowed: Users can define a local function named `sizeof`.
- Scope Resolution:
  - If `sizeof` exists in a local scope, it takes precedence.
  - If used as `x.sizeof()`, it resolves based on `x`'s module.
- No Special Grammar Rule: `sizeof` behaves like `cap` and `len`, remaining a standard function.

Example:

```tuppence
x = (a: 1, b: 2)
size = sizeof(x)  # Resolves to built-in sizeof function

sizeof[a] = fn(x: a) 0  # Shadowing allowed
size2 = sizeof(x)  # Calls the locally defined sizeof
```

## Indexing in Tuppence

Tuppence provides two forms of indexing for accessing elements within arrays and other collections:

- Standard Indexing
- Safe Indexing

### Standard Indexing ([])

Indexing an array or collection with `[]` calls `index(self, key)`, which should return either an element or an error.

Example:

```tuppence
values = [5]Int[10, 20, 30, 40, 50]

x = values[2]    # Ok: Returns 30
y = values[10]   # ERROR: Returns ErrIndexOutOfBounds
```

The return type is a union of the element type and `ErrIndexOutOfBounds`.

```tuppence
value = values[10]  # Type: Int | ErrIndexOutOfBounds
```

### Custom Overloading

Library authors can define `index()` for their own data structures.

```tuppence
Person = type (
    id: Int
    name: String
    age: Int
)

People = type (
    len: Int
    # other fields organizing Person records
)

index = fn(self: People, key: Int) Person | ErrIndexOutOfBounds {
    if key < 0 || key >= self.len { return ErrIndexOutOfBounds }
    # code returning a Person value
}
```

### Safe Indexing ([]!)

Indexing an array or collection with `[]!` guarantees a valid result by calling `safe_index(array, key)`.

If `safe_index` is not defined, an error is reported.

#### Safe Indexing Rules

Safe indexing is allowed when the compiler can prove the index is within bounds, such as:

1. Compile-time constant indices

```tuppence
values = [5]Int[10, 20, 30, 40, 50]

x = values[2]!   # Ok: Returns 30
y = values[10]!  # Compile-time ERROR: Index out of bounds
```

2. Looping over a known range

```tuppence
for i in 0..4 {
    print(values[i]!)  # Ok: Guaranteed in range
}
```

3. Comparing index to constants

```tuppence
for i = 0; i < 100; i + 1 {
    if i < len(values) && i >= 0 {
        print(values[i]!)
    }
}
```

### Custom Overloading

Until the compiler can ascertain the expected size of a custom data structure, the `[]!` operator cannot be supported.
