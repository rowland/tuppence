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
- [x] E2. Accept the specified `@type:` namespace in core annotations. See
  TestCoreTypeAnnotations and the type_declarations parser golden.
- [x] E3. Remove literal redefinitions, export the library wrapper over
  internal.BOOL, parse core-bool, and test boolean payloads, storage matching
  and lexical Bool defaulting in call resolution (TestBooleanLiteralBoundary).
- [ ] E3a. Extend immutable literal templates and body references to booleans.
  Test a binding used in both Bool and Int8 contexts and reject an I8-only
  constructor. Check actual source after E4, not only indexed test constructors.
- [x] E3b. Parse negative numeric metadata, including the signed Int64 minimum.
  See TestNegativeAnnotationNumbers and the type_declarations golden.
- [ ] E3c. `tup -syntax-check-only lib/core` stops at core-float16.tup:8.
  The eq? stub has only a comment. Decide how to express unimplemented library
  functions without inventing results. Audit []Byte and contracts separately.
- [ ] E4. Separate from parsing: `Int64 = type(internal.I64)` currently yields
  TYPE_NOT_FOUND. Hook storage lookup to the internal namespace without making
  Int64 a primitive. Test the real core wrapper and its exported Int alias.
- [ ] E5. Choose the target-specific prolog selection. `-prolog` loads the
  graph and configures IDs only. Even `Int: type()` in a test provider does not
  resolve `ident = fn(x: Int) Int { x }`. Install selected AddPrologAliases
  before consumer type resolution, not after Check. Test provider sorting both
  ways, shadowing and disabled mode. No blanket imports. Enable core by default
  only after those gates and a bootstrap escape hatch work.
- [ ] F. Before emitting startup code settle intra-module initializer ordering,
  effects, forward reads and cycles (SPECIFICATION.md Modules), plus eligible
  main signatures and overloads. Lower module initializers separately from
  export projection. Test a shared dependency executes once, then both clients,
  then primary initialization and only primary main. Requires an execution backend.
