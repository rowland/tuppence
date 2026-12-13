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

`tup/ir/testdata/input/` contains one complete Tuppence module per fixture;
`tup/ir/testdata/output/` contains the corresponding indexed semantic snapshot and
formatted diagnostics. The fixtures use a fixed `main.tup` logical path and target,
with the implicit prolog disabled. They exercise selected semantic indexing, not
full compilation or execution. Add each new fixture to the case list in
`tup/ir/fixture_golden_test.go`, including whether diagnostics are expected.

Check or refresh the snapshots from `tup/`:

```sh
go test ./ir -run '^TestIRFixtures$'
UPDATE_IR_GOLDEN=1 go test ./ir -run '^TestIRFixtures$'
```

Review generated output against the source and intended behavior before committing;
updating a golden does not establish that the behavior is correct.
