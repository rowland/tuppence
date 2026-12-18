# tuppence
The Tuppence Programming Language

- [Specification](SPECIFICATION.md)
- [FAQ](FAQ.md)

## Repository Guide

- [SPECIFICATION.md](SPECIFICATION.md) is the human-readable language guide.
- [IR_DESIGN.md](IR_DESIGN.md) is the draft compiler IR proposal; [IR_OWNERSHIP.md](IR_OWNERSHIP.md) explores ownership and storage.
- [tup.ebnf](tup.ebnf) is the formal grammar.
- [tup.ebnf.html](tup.ebnf.html) is the generated HTML view of the grammar.
- [examples](examples) contains valid and intentionally invalid examples; pay attention to the comments.
- [tup](tup) contains the tokenizer, parser, AST, and related tests.

## Compiler driver

```sh
cd tup
go build -o tup .
./tup -s ../examples/fib
./tup -t path/to/app
./tup -c path/to/app
```

Pass one module path **without** `.tup`. Options precede the module. The
compiler combines matching files for the host OS/architecture and follows
imports, including selective, nested and inline type imports. Lookup tries the
importer's directory, the primary module's directory, then `-I` directories in
order. A leading `/` in an import searches only `-I` directories. Missing
modules and cycles fail even in syntax-only mode.

The stop flags are mutually exclusive. `-s` (`-syntax-check-only`) stops after
loading and parsing dependencies; `-t` (`-type-check-only`) stops after current
semantic checks. Neither creates build files. `-c` writes C source to
`.tup/build/<module>/<module>.c` relative to the primary module's directory,
not the working directory. For example, `tup -c src/hello`
writes `src/.tup/build/hello/hello.c` and leaves `src/hello.c` alone.

Reserve `.tup/` for compiler output. Module discovery skips paths containing
that directory component. Build files are disposable, not a cache. The driver
refuses symlinks in the staging path and replaces regular outputs regardless of
contents, without modifying hard-linked copies. Unix hosts publish by atomic
rename; other hosts remove and exclusively recreate the output.

Without a stop flag, `tup` also compiles and links with the host `cc` on
`PATH` (C11, GCC/Clang-style flags). It passes the same generated C on stdin,
so another build replacing the staged file cannot change this build's input.
The compiler **does not run** the program.

```sh
./tup src/hello    # produces ./hello
./hello                                  # runs it
./tup -o bin/greeting src/hello
```

`-o` accepts a filename or an existing directory; parent directories must
already exist. Leading `../` is allowed, but `dir/../file` is rejected to
avoid silently bypassing a missing or linked directory. The default name is
the primary module name (`.exe` added on
Windows). The default directory is the working directory. `-o` cannot be
combined with a stop flag. Use a trusted output directory outside `.tup`.
The driver checks for symlinks and refuses ordinary text files; an existing
native binary at the destination can be replaced. It links a private candidate
beside the destination and publishes it only on success.

Start with a zero-argument `main`. Omit the result when you only need effects:

```tuppence
main = fx() {
    x = 42
    debug(x)
    debug(-17)
    debug(x)
}
```

This prints `42`, `-17`, and `42` on separate lines and exits successfully.
To set the process exit code, return an `Int`:

```tuppence
main = fx() Int {
    debug(42)
    0
}
```

A pure entry point works too: `main = fn() Int { 7 }` exits with status 7
without printing. `_` requests inference rather than discarding the result.
The native driver passes an integer result through C `main`; the status
visible to the parent is platform-dependent. Output failures override the
requested status. The compiler itself only builds the program; run the
resulting executable separately to observe its status.

The native subset includes straight-line integer helpers, immutable bindings,
nested calls and named arguments. Arguments run in written order. The C
emitter uses verified SSA, not source names. Unsupported bodies cannot run
partial prefixes. General module initialization is not yet implemented, and
successful checking does not imply every function can be executed.

The driver embeds the full `lib/core-*.tup` module, so `tup hello` needs no checkout
or library search path. One or more `-prolog path/to/module` flags replace the
embedded default. Repeat `-no-prolog path/to/module` to exclude individual
modules from implicit prolog lookup. Exported prolog types are available in
function signatures, tuple fields and type aliases. Local types shadow them.
For example, `tup -t` accepts `convert = fn(x: Int) Nil { nil }`; this does not
expand the C backend's entry-point subset. The compiler installs prolog values
and functions before lowering direct body references and collecting calls.
For example, `nil` refers to the provider's value, and `debug(x)` can supply
a `Nil` argument to another call when `x` has type `Int`. This does not
imply general local binding or expression support.

Overloads from one prolog module form a single binding. For example, `tup -t`
resolves `eq?(a, b)` for two `Int` parameters or two `UInt8` parameters.
This is semantic support, not general code generation. Exports with the same
name from different prolog modules are rejected.

`lib/core-debug.tup` implements integer output explicitly:

```tuppence
debug: fx(value: Int) Nil { internal.print_i64_line(value.0) }
```

A replacement prolog may rename the exported function and types. The selected
function must wrap this intrinsic, take one I64-backed argument and return a
declared non-error empty tuple with a default constructor. A function named `debug` with a `{ nil }` body no longer
prints anything and is rejected by this entry-point subset.

Rebuild `tup` after editing core. The local `lib` Go module embeds the original
sources directly; there is no generated copy. To check core in isolation, run
`tup -t -no-prolog lib/core lib/core` from the repository root. Exit codes:
0 for success, 1 for compilation failure, 2 for usage errors.

See [compiler punch list](COMPILER_PUNCHLIST.md) for remaining work.

The [core intrinsic checklist](INTRINSICS.md) covers storage overloads,
validated call IR and the experimental C templates. These are not yet a
whole-program backend.

## Common Tasks

Update the generated grammar HTML:

```sh
make grammar
```

Run the Go test suite:

```sh
make test
```

Refresh the curated parser golden outputs:

```sh
make goldens
```

The parser goldens live under:

- [tup/parse/testdata/top_level/input](tup/parse/testdata/top_level/input)
- [tup/parse/testdata/top_level/output](tup/parse/testdata/top_level/output)

Each `.tup` input file contains curated top-level items labeled with `# case name` comments. The
matching output file contains the current AST serialization for the same cases. These fixtures are
intended to be curated, high-value examples of what the parser can currently parse; they are not
meant to be exhaustive.

## Indexed IR fixtures

`tup/ir/testdata/input/success/` and `tup/ir/testdata/input/error/` contain one
complete Tuppence module per `.tup` fixture, expected to produce no diagnostics or
at least one diagnostic, respectively. Fixtures are discovered automatically; each
category must be nonempty. `tup/ir/testdata/output/` mirrors these categories and
contains the corresponding indexed semantic snapshot and formatted diagnostics,
named after the input with a `.txt` extension. The fixtures use a fixed
`main.tup` logical path and target, with the implicit prolog disabled. They exercise
selected semantic indexing, not full compilation or execution. Each error input has
an adjacent `<name>.expected-codes.txt` listing its nonempty expected diagnostic
codes in order, one per line; repeated codes must be listed repeatedly. Diagnostic
status, codes, order, and count are checked before any golden is updated. A
successful snapshot is not proof that all source expressions were indexed; the
structure of type-comparison call
arguments, for example, is not visible in these dumps. These fixtures do not
configure prologs. Exported float templates are retained by the IR but their literal details
are not currently shown in `Dump()`.

Check or refresh the snapshots from `tup/`:

```sh
go test ./ir -run '^TestIRFixtures$'
UPDATE_IR_GOLDEN=1 go test ./ir -run '^TestIRFixtures$'
```

Multi-file fixtures live in `tup/ir/testdata/multi/{success,error}/<case>/`.
Each case is a directory of `.tup` inputs (including optional subdirectories) and
its own `golden.txt`; directories are discovered automatically. Logical file
paths are relative to the case directory, and files with the same module prefix
are parsed together, using the real target index to assign file and module IDs.
Each case must provide a `main` module. The target is linux/amd64, with no
configured prolog; target-filtered inputs are rejected. The category declares
whether diagnostics are expected. Each error case must also have a nonempty
`expected-codes.txt`, listing the expected diagnostic codes in order (one per
line, repeated for repeated diagnostics). The harness compares the full sequence,
including count, before writing a golden, even in update mode. Missing or empty
expectations fail; update mode can create a missing `golden.txt` only after these
checks pass. The golden captures the indexed snapshot and exact source-formatted diagnostics.
A case may include `expected-origins.json` to check declaration origins against
source bytes and their corresponding dump lines; see `split_provider` for the
format. The check currently requires a unique declaration name within a module.
This tests indexing and resolution, not execution.

```sh
go test ./ir -run '^TestIRMultiFixtures$'
UPDATE_IR_GOLDEN=1 go test ./ir -run '^TestIRMultiFixtures$'
```

Review generated output against the source and intended behavior before committing;
updating a golden does not establish that the behavior is correct.