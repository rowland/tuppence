package ir

import (
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/rowland/tuppence/tup/ast"
	"github.com/rowland/tuppence/tup/parse"
	"github.com/rowland/tuppence/tup/source"
)

func compileSelectiveImportFixture(t *testing.T, provider, consumer string, setup ...func(*IndexedProgram)) IndexedProgram {
	t.Helper()
	p, invalid := BuildIndexedProgram([]string{"main.tup", provider + ".tup"}, CompilationTarget{
		OS: "linux", Architecture: "amd64", PrimaryPath: "main",
	}, PrologConfig{})
	if len(invalid) != 0 {
		t.Fatal(invalid)
	}
	parsed := make(map[ModuleID]*ast.Module)
	for _, module := range p.Modules {
		text := consumer
		if module.Name == provider {
			// Parsed declarations do not yet provision new nominal types.
			p.Declarations = append(p.Declarations, Declaration{ID: 100, Scope: ScopeID(module.ID), Name: "Seed", Kind: DeclType, Origin: module.Origin})
			p.Types = append(p.Types, Type{ID: 100, Name: "Seed", Kind: TypeNominal, Declaration: 100, HomeModule: module.ID, Origin: module.Origin})
			text = "Count: Seed\nOther: Seed\nUnused: Seed\nPrivate = Seed\nRows: []Seed\n"
		}
		var err error
		parsed[module.ID], err = parse.Module(source.NewSource([]byte(text), module.Name+".tup"), ast.NewModule(module.Name))
		if err != nil {
			t.Fatal(err)
		}
	}
	for _, configure := range setup {
		configure(&p)
	}
	p.compileParsedModules(parsed)
	return p
}

func TestParsedSelectiveTypeImports(t *testing.T) {
	for _, provider := range []string{"alib", "zlib"} {
		for _, local := range []string{"Count", "LocalCount"} {
			t.Run(provider+"/"+local, func(t *testing.T) {
				label := "Count"
				if local != label {
					label = local + ": " + label
				}
				p := compileSelectiveImportFixture(t, provider, fmt.Sprintf("(%s, Other) = import(%q)\npick = fn(x: %s) Other { x }\n", label, provider, local))
				if len(p.Diagnostics) != 0 || !p.Valid() || len(p.Functions) != 1 || p.Functions[0].Parameters[0].Type != 100 || p.Functions[0].Result != 100 {
					t.Fatalf("expected valid signature using selected aliases:\n%s", p.Dump())
				}
				scope := ScopeID(p.PrimaryModule)
				if len(p.Modules[p.PrimaryModule-1].Imports) != 0 || len(p.ImportAliases) != 2 || len(p.findQualifiedSelectorTypeCandidates(scope, provider, "Count")) != 0 {
					t.Fatalf("selective import must not bind a qualifier:\n%s", p.Dump())
				}
				for _, hidden := range []string{"Unused", "Seed", "Private", "Count"} {
					if hidden != local && len(p.FindTypeCandidates(scope, hidden)) != 0 {
						t.Fatalf("unexpected visibility of %s:\n%s", hidden, p.Dump())
					}
				}
			})
		}
	}
}

func TestBuildParsedModulesReportImportsSourceDeclaredTuple(t *testing.T) {
	sources := map[FileID]*source.Source{
		1: source.NewSource([]byte("Unit: type ()\n"), "alib.tup"),
		2: source.NewSource([]byte("(Local: Unit) = import(\"alib\")\npick = fn(x: Local) Local { x }\n"), "main.tup"),
	}
	parsed := make(map[ModuleID]*ast.Module)
	for i, name := range []string{"alib", "main"} {
		id := ModuleID(i + 1)
		var err error
		parsed[id], err = parse.Module(sources[FileID(id)], ast.NewModule(name))
		if err != nil {
			t.Fatal(err)
		}
	}
	p, report, invalid := BuildIndexedProgramWithParsedModulesReport([]string{"alib.tup", "main.tup"},
		CompilationTarget{OS: "linux", Architecture: "amd64", PrimaryPath: "main"}, PrologConfig{}, parsed, sources)
	if len(invalid) != 0 || len(report.Diagnostics) != 0 || !report.Valid() || !p.Valid() || len(p.ImportAliases) != 1 || len(p.Functions) != 2 {
		t.Fatalf("invalid inputs = %v, report = %+v:\n%s", invalid, report, p.Dump())
	}
	selection := p.ImportAliases[0]
	decl, found := p.Declarations.Find(selection.Declaration)
	root, ok := p.Aliases.Find(decl.ID)
	typ, typed := p.Types.Find(root.Target)
	if !found || !ok || !typed || decl.Name != "Unit" || !decl.Exported || decl.Scope != 1 || decl.Origin.Primary.File != 1 ||
		typ.Kind != TypeTuple || typ.ID != TypeID(decl.ID) || typ.Elements == nil || len(typ.Elements) != 0 ||
		selection.Source != ImportAliasSourceSelective || selection.Module != 1 || selection.LocalName != "Local" || selection.ExportName != "Unit" ||
		selection.ImportPath != "alib" || selection.Origin.Primary != (Span{File: 2, Start: 1, End: 12}) ||
		p.Functions[1].Parameters[0].Type != typ.ID || p.Functions[1].Result != typ.ID || len(p.FindTypeCandidates(ScopeID(p.PrimaryModule), "Unit")) != 0 {
		t.Fatalf("expected the exported tuple root and its identity in the signature:\n%s", p.Dump())
	}
}

func TestParsedSelectiveTypeImportRollback(t *testing.T) {
	for _, row := range []struct{ name, input, code string }{
		{"private", `(Count, Private) = import("alib")`, "SELECTIVE_IMPORT_TYPE_NOT_FOUND"},
		{"missing", `(Count, Missing) = import("alib")`, "SELECTIVE_IMPORT_TYPE_NOT_FOUND"},
		{"array", `(Count, Rows) = import("alib")`, "SELECTIVE_IMPORT_TARGET_UNSUPPORTED"},
		{"mixed", `(Count, take) = import("alib")`, "SELECTIVE_IMPORT_UNSUPPORTED"},
		{"unresolved identifiers", `(thing, take) = import("alib")`, "SELECTIVE_IMPORT_FUNCTION_NOT_FOUND"},
		{"duplicate wording", `(Here: Count, Here: Other) = import("alib")`, "IMPORT_NAME_DUPLICATE"},
		{"duplicate across lists", "(Here: Count) = import(\"alib\")\n(Here: Other, Count) = import(\"alib\")", "IMPORT_NAME_DUPLICATE"},
		{"declared", "(Local: Count, Other) = import(\"alib\")\nLocal = type (x: Count, y: Count)", "IMPORT_NAME_DUPLICATE"},
		{"unknown path", `(Count, Other) = import("missing")`, "IMPORT_NOT_FOUND"},
		{"self", `(Count, Other) = import("main")`, "IMPORT_SELF"},
	} {
		t.Run(row.name, func(t *testing.T) {
			p := compileSelectiveImportFixture(t, "alib", row.input+"\nseparate = fn() _ { 1 }\n")
			if !p.Valid() || len(p.ImportAliases) != 0 || len(p.Functions) != 1 || !slices.ContainsFunc(p.Diagnostics, func(d Diagnostic) bool {
				return d.Code == row.code && d.Origin.Primary.File == p.Modules[p.PrimaryModule-1].Files[0] && d.Origin.Primary.Start < d.Origin.Primary.End
			}) {
				t.Fatalf("expected %s, rollback of entire lists, and an unrelated signature:\n%s", row.code, p.Dump())
			}
		})
	}
}

func TestRenamedSelectiveTypeImportMakesLiteralConstructorVisible(t *testing.T) {
	p := compileSelectiveImportFixture(t, "alib", `lib = import("alib")
(Local: Count) = import("alib")
pick = fn(x: Local) Local { x }
shadow = fn() _ {
    Local = lib.Direct
    inner = fn(x: Local) Local { x }
    1
}
`, func(p *IndexedProgram) {
		provider := p.Modules[0]
		p.Declarations = append(p.Declarations, Declaration{ID: 110, Scope: ScopeID(provider.ID), Name: "Direct", Kind: DeclType, Exported: true, Origin: provider.Origin})
		p.Types = append(p.Types, Type{ID: 110, Name: "Direct", Kind: TypeNominal, Declaration: 110, HomeModule: provider.ID, Origin: provider.Origin})
	})
	if !p.Valid() || len(p.Diagnostics) != 0 || len(p.Functions) != 3 {
		t.Fatal(p.Dump())
	}
	scope := ScopeID(p.PrimaryModule)
	pick := p.Functions[0].ID
	p.Constructors = TypeConstructorTable{{Type: 100, Storage: StorageI32, Origin: p.Modules[0].Origin}}
	if !p.Valid() {
		t.Fatal(p.Dump())
	}
	if len(p.FindTypeCandidates(scope, "Seed")) != 0 || len(p.FindTypeCandidates(scope, "Count")) != 0 {
		t.Fatal("the constructor must not expose either original spelling")
	}
	call := CallExpr{ID: 1, Scope: scope, Name: "pick", Arguments: []CallArgument{{Type: 100}}, Origin: p.Modules[1].Origin}
	if got := p.FindCallCandidates(call); !slices.Equal(got, []FunctionID{pick}) {
		t.Fatalf("typed argument candidates = %v, want %v", got, pick)
	}
	call.Arguments[0] = CallArgument{Literal: LiteralInteger, LiteralApplicability: IntegerLiteralApplicabilityForMagnitude([]byte{1})}
	if got := p.FindCallCandidates(call); !slices.Equal(got, []FunctionID{pick}) {
		t.Fatalf("I32-admissible literal candidates = %v, want %v via Local", got, pick)
	}
	inner, _ := p.Declarations.Find(p.Functions[2].Declaration)
	call.Scope = inner.Scope
	if got := p.FindCallCandidates(call); len(got) != 0 {
		t.Fatalf("shadowed Local must not make a literal constructor visible: %v", got)
	}
	call.Arguments[0] = CallArgument{Type: 100}
	if got := p.FindCallCandidates(call); !slices.Equal(got, []FunctionID{pick}) {
		t.Fatalf("shadowing a type name must not hide an already-typed argument: %v", got)
	}
}

func TestParsedSelectiveTypeImportRHSLimit(t *testing.T) {
	p := compileSelectiveImportFixture(t, "alib", `(Local: Count, Other) = import("alib")
Alias = Local
Rows = []Other
pick = fn(x: Local) Other { x }
`)
	if !p.Valid() || len(p.Functions) != 1 || len(p.ImportAliases) != 2 || len(p.Diagnostics) != 2 {
		t.Fatalf("expected explicitly rejected RHSs but usable signature imports:\n%s", p.Dump())
	}
	for _, d := range p.Diagnostics {
		if d.Code != "SELECTIVE_IMPORT_TYPE_RHS_UNSUPPORTED" {
			t.Fatalf("expected explicit RHS limit:\n%s", p.Dump())
		}
	}
}

func TestRejectedSelectiveImportDoesNotShadowPrologInTypeBatch(t *testing.T) {
	for _, tc := range []struct{ member, code string }{
		{"Missing", "SELECTIVE_IMPORT_TYPE_NOT_FOUND"},
		{"Other", "SELECTIVE_IMPORT_TYPE_RHS_UNSUPPORTED"},
	} {
		t.Run(tc.member, func(t *testing.T) {
			p := compileSelectiveImportFixture(t, "alib", fmt.Sprintf(`lib = import("alib")
(Builtin: Count, %s) = import("alib")
Qualified = lib.Count
Existing = Builtin
pick = fn(x: Qualified) Builtin { x }
`, tc.member), func(p *IndexedProgram) {
				provider, main := p.Modules[0], p.Modules[1]
				p.Declarations = append(p.Declarations, Declaration{ID: 110, Scope: ScopeID(provider.ID), Name: "Builtin", Kind: DeclType, Exported: true, Origin: provider.Origin})
				p.Types = append(p.Types, Type{ID: 110, Name: "Builtin", Kind: TypeNominal, Declaration: 110, HomeModule: provider.ID, Origin: provider.Origin})
				p.Prolog = PrologConfig{Enabled: true, Architecture: "amd64", Modules: []ModuleID{provider.ID}}
				scope, _ := p.Scopes.Find(ScopeID(main.ID))
				if !p.AddPrologAlias(ImportAlias{Scope: scope.Parent, LocalName: "Builtin", Module: provider.ID, Declaration: 110, Origin: main.Origin}) {
					t.Fatal("could not install prolog alias")
				}
			})
			scope := ScopeID(p.PrimaryModule)
			qualified, _ := p.ResolveTypeName(scope, "Qualified")
			existing := p.findSelectorTypeCandidates(scope, "Existing")
			if !p.Valid() || len(p.Diagnostics) != 1 || p.Diagnostics[0].Code != tc.code ||
				len(p.ImportAliases) != 1 || qualified != 100 || !slices.Equal(existing, []TypeID{110}) ||
				len(p.Functions) != 1 || p.Functions[0].Parameters[0].Type != 100 || p.Functions[0].Result != 110 {
				t.Fatal(p.Dump())
			}
		})
	}
}

func TestParsedSelectiveTypeImportLocalAliasAndNamedImport(t *testing.T) {
	p := compileSelectiveImportFixture(t, "zlib", `lib = import("zlib")
(Local: Count, Other) = import("zlib")
Qualified = lib.Unused
pick = fn(x: Local) Qualified {
    Alias = Local
    inner = fn(y: Alias) Other { y }
    x
}
`)
	if !p.Valid() || len(p.Diagnostics) != 0 || len(p.Functions) != 2 || len(p.ImportAliases) != 2 ||
		len(p.Modules[p.PrimaryModule-1].Imports) != 1 || len(p.FindTypeCandidates(ScopeID(p.PrimaryModule), "Unused")) != 0 {
		t.Fatalf("expected selected import and local alias alongside a named import:\n%s", p.Dump())
	}
}

func TestParsedSelectiveTypeImportsShadowProlog(t *testing.T) {
	p := compileSelectiveImportFixture(t, "alib", `(Builtin: Count, Chosen: Direct) = import("alib")
pick = fn(x: Builtin) Chosen { x }
`, func(p *IndexedProgram) {
		provider, main := p.Modules[0], p.Modules[1]
		for i, name := range []string{"Builtin", "Direct"} {
			id := DeclID(110 + i)
			p.Declarations = append(p.Declarations, Declaration{ID: id, Scope: ScopeID(provider.ID), Name: name, Kind: DeclType, Exported: true, Origin: provider.Origin})
			p.Types = append(p.Types, Type{ID: TypeID(id), Name: name, Kind: TypeNominal, Declaration: id, HomeModule: provider.ID, Origin: provider.Origin})
		}
		p.Prolog = PrologConfig{Enabled: true, Architecture: "amd64", Modules: []ModuleID{provider.ID}}
		scope, _ := p.Scopes.Find(ScopeID(main.ID))
		if !p.AddPrologAlias(ImportAlias{Scope: scope.Parent, LocalName: "Builtin", Module: provider.ID, Declaration: 110, Origin: main.Origin}) {
			t.Fatal("could not install prolog alias")
		}
	})
	scope, _ := p.Scopes.Find(ScopeID(p.PrimaryModule))
	base, _ := p.ResolveTypeName(scope.Parent, "Builtin")
	if !p.Valid() || len(p.Diagnostics) != 0 || base != 110 || len(p.Functions) != 1 || p.Functions[0].Parameters[0].Type != 100 || p.Functions[0].Result != 111 ||
		len(p.FindTypeCandidates(scope.ID, "Direct")) != 0 {
		t.Fatalf("expected local spelling to shadow prolog, with no original nominal spelling leaked:\n%s", p.Dump())
	}
}

func TestParsedSelectiveTypeImportProvenance(t *testing.T) {
	const selection = "Local: Count"
	p := compileSelectiveImportFixture(t, "alib", "("+selection+", Other) = import(\"alib\")\n")
	if !p.Valid() || len(p.Diagnostics) != 0 || len(p.ImportAliases) != 2 {
		t.Fatal(p.Dump())
	}
	alias := p.ImportAliases[0]
	if alias.ImportPath != "alib" || alias.ExportName != "Count" || alias.LocalName != "Local" || alias.Source != ImportAliasSourceSelective ||
		alias.Origin.Primary != (Span{File: p.Modules[p.PrimaryModule-1].Files[0], Start: 1, End: 1 + uint32(len(selection))}) ||
		!strings.Contains(p.Dump(), `import_path="alib" export="Count"`) {
		t.Fatalf("expected path, source member and exact rename span:\n%s", p.Dump())
	}
	for _, row := range []struct {
		name string
		edit func(*ImportAlias)
	}{
		{"wrong path", func(a *ImportAlias) { a.ImportPath = "main" }},
		{"wrong module", func(a *ImportAlias) { a.Module = p.PrimaryModule }},
		{"wrong export with same canonical type", func(a *ImportAlias) { a.ExportName = "Other" }},
		{"private export", func(a *ImportAlias) {
			a.ExportName = "Private"
			for _, decl := range p.Declarations {
				if decl.Name == a.ExportName {
					a.Declaration = decl.ID
				}
			}
		}},
		{"wrong source", func(a *ImportAlias) { a.Source = ImportAliasSourceUser }},
		{"wrong origin", func(a *ImportAlias) { a.Origin.Primary.File = p.Modules[0].Files[0] }},
	} {
		t.Run(row.name, func(t *testing.T) {
			forged := p
			forged.ImportAliases = slices.Clone(p.ImportAliases)
			row.edit(&forged.ImportAliases[0])
			if forged.Valid() || len(forged.FindTypeCandidates(alias.Scope, alias.LocalName)) != 0 {
				t.Fatalf("forged import is valid or participates in lookup:\n%s", forged.Dump())
			}
		})
	}
}
