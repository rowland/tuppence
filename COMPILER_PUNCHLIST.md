# Compiler driver punch list

Baseline 480ef2b: main.go parses independent filenames. parse.Module appends
items; the caller must add sources. The grammar permits import expressions
inside bodies and inline types. IR CollectModuleImports alone only sees named
assignments. IR already owns target selection, path precedence, primary identity,
prolog IDs, selective imports, type processing and source-aware reports.
BuildIndexedProgramWithParsedModulesReport needs IDs before it builds its own
index. IndexedProgram.Valid checks consistency, not semantic success. Neither
alias dependency handling nor the parsed import table is a startup graph.

Provisional CLI policy (not language rules): host target, primary directory as
program root, repeatable -I, explicit -prolog module path while bundled core
still fails parsing. Both modes require a loadable DAG. Checking a library
needs no main. No implicit call or entry signature decision at check time.

Work top to bottom. For each item add a failing focused Go test, implement,
gofmt and run it, then make test and test/vet both Go modules before commit.

- [x] A. Share IR candidate generation before IDs exist. Reuse walkParsedSyntax
  for named, selective, nested and inline imports; ignore comments and strings.
- [x] B. In tup/compiler load only reachable module prefixes, sorted matching
  files into one AST, retaining source names. DFS by resolved path; retain edges
  and postorder. Test platform filtering, relative/root/-I fallback, / imports,
  diamonds, self/indirect cycles, missing modules and broken sibling files.
- [x] C. Bridge paths to final IR IDs once the closure is complete. Test a
  non-first-file diagnostic, primary vs imported main, and prolog ordering.
  Do not infer initialization order from sorted ModuleIDs.
- [x] D. Replace main.go with a testable driver. Exercise exclusive stop flags,
  default all stages, usage errors, syntax vs semantic failures, and real binary.
  Document CLI and limitations in README.
- [x] E1. Track semantic omissions against IR_PUNCHLIST.md. A direct function
  body can now reference a private module integer across files by declaration ID.
- [ ] E2. Restore default prolog only after lib/core parses and intended target
  aliases resolve. `tup -syntax-check-only lib/core` fails at @type metadata;
  core-string also fails on []Byte. Decide whether to migrate the library or
  extend the grammar for metadata before changing either. Do not strip metadata
  or fabricate core declarations. Test a real Int signature with and without
  prolog and keep a prolog-free route to bootstrap the library.
- [ ] F. Before emitting startup code settle intra-module initializer ordering,
  effects, forward reads and cycles (SPECIFICATION.md Modules), plus eligible
  main signatures and overloads. Lower module initializers separately from
  export projection. Test a shared dependency executes once, then both clients,
  then primary initialization and only primary main. Requires an execution backend.
