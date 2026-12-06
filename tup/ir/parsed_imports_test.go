package ir

import (
	"strings"
	"testing"

	"github.com/rowland/tuppence/tup/ast"
	"github.com/rowland/tuppence/tup/parse"
	"github.com/rowland/tuppence/tup/source"
)

func TestCollectModuleImportsResolvesAndDiagnosesParsedImports(t *testing.T) {
	src := source.NewSource([]byte("foo = import(\"lib/foo\")\nmissing = import(\"lib/missing\")"), "main.tup")
	foo := ast.NewIdentifier("foo", src, 0, 3)
	missing := ast.NewIdentifier("missing", src, 31, 7)
	firstPath := ast.NewStringLiteral("lib/foo", "lib/foo", src, 15, 9)
	secondPath := ast.NewStringLiteral("lib/missing", "lib/missing", src, 48, 13)
	first := ast.NewAssignment(ast.NewOrdinalAssignmentLHS([]*ast.Identifier{foo}, nil), ast.Immutable, ast.NewImportExpression(firstPath))
	second := ast.NewAssignment(ast.NewOrdinalAssignmentLHS([]*ast.Identifier{missing}, nil), ast.Immutable, ast.NewImportExpression(secondPath))
	first.SetPos(src, 0, 25)
	second.SetPos(src, 26, 37)
	module := ast.NewModule("main")
	module.AddTopLevelItem(first)
	module.AddTopLevelItem(second)
	modules := ModuleTable{
		{ID: ModuleID(1), Name: "main", Path: "app/main", Files: []FileID{1}, Origin: testOrigin()},
		{ID: ModuleID(2), Name: "foo", Path: "lib/foo", Files: []FileID{2}, Origin: testOrigin()},
	}
	bindings, diagnostics := CollectModuleImports(module, ModuleID(1), modules, ModuleResolutionConfig{}, SourceFileTable{{ID: 1, Path: "main.tup"}})
	if len(bindings) != 2 || bindings[0].LocalName != "foo" || bindings[0].Target != ModuleID(2) || bindings[1].Target != 0 || len(diagnostics) != 1 || diagnostics[0].Code != "IMPORT_NOT_FOUND" || diagnostics[0].Origin.Primary.File != FileID(1) {
		t.Fatalf("parsed imports were not materialized deterministically: bindings=%#v diagnostics=%#v", bindings, diagnostics)
	}
}

func TestParsedDuplicateImportName(t *testing.T) {
	const text = `lib = import("a_lib")
lib = import("b_lib")
other = import("b_lib")
outer = fn() _ {
    Local = lib.RemoteType
    pick = fn(x: Local) Local { x }
    1
}
`
	mod, err := parse.Module(source.NewSource([]byte(text), "main.tup"), ast.NewModule("main"))
	if err != nil {
		t.Fatal(err)
	}
	p, invalid := BuildIndexedProgramWithParsedModules([]string{"a_lib.tup", "b_lib.tup", "main.tup"},
		CompilationTarget{OS: "linux", Architecture: "amd64", PrimaryPath: "main"}, PrologConfig{}, map[ModuleID]*ast.Module{3: mod})
	main, _ := p.Modules.Find(p.PrimaryModule)
	first, _ := p.Scopes.Find(1)
	p.Declarations = DeclarationTable{{ID: 1, Scope: first.ID, Kind: DeclType, Name: "RemoteType", Exported: true, Origin: first.Origin}}
	p.Types = TypeTable{{ID: 1, Kind: TypeNominal, Declaration: 1, HomeModule: first.Module, Name: "RemoteType", Origin: first.Origin}}
	start := uint32(strings.Index(text, "lib = import(\"b_lib\")"))
	want := Span{File: 3, Start: start, End: start + 3}
	if len(invalid) != 0 || len(p.Diagnostics) != 1 || p.Diagnostics[0].Code != "IMPORT_NAME_DUPLICATE" ||
		p.Diagnostics[0].Origin.Primary != want || len(main.Imports) != 1 || main.Imports[0].LocalName != "other" || !p.Valid() {
		t.Errorf("expected a duplicate-name diagnostic and only the unrelated import:\n%s", p.Dump())
	}
	installed, diagnostics := CompileParsedModuleFunctionDeclarations(&p, mod, main.ID, ScopeID(main.ID), p.SourceFiles, 2)
	if installed || len(diagnostics) != 1 || diagnostics[0].Code != "TYPE_NOT_FOUND" ||
		len(p.Functions) != 0 || len(p.Aliases) != 0 || len(p.TypeReferences) != 0 || !p.Valid() {
		t.Errorf("ambiguous import must not publish dependent aliases or functions:\n%s", p.Dump())
	}
}

func TestParsedSelfImport(t *testing.T) {
	const text = `lib = import("main")
identity[t] = fn(x: t) t { x }
`
	mod, err := parse.Module(source.NewSource([]byte(text), "main.tup"), ast.NewModule("main"))
	if err != nil {
		t.Fatal(err)
	}
	p, report, invalid := BuildIndexedProgramWithParsedModulesReport([]string{"main.tup"},
		CompilationTarget{OS: "linux", Architecture: "amd64", PrimaryPath: "main"}, PrologConfig{}, map[ModuleID]*ast.Module{1: mod}, nil)
	if len(invalid) != 0 || !report.Valid() || len(report.Diagnostics) != 1 || report.Diagnostics[0].Code != "IMPORT_SELF" ||
		report.Diagnostics[0].Origin.Primary != (Span{File: 1, End: 3}) || len(p.Modules[0].Imports) != 0 || len(p.Functions) != 1 || !p.Valid() {
		t.Fatalf("expected a self-import diagnostic and a valid snapshot with the unrelated function:\n%s", p.Dump())
	}
}

func TestQualifiedTypeLookupRejectsDuplicateImportName(t *testing.T) {
	p, _ := BuildIndexedProgram([]string{"a_lib.tup", "b_lib.tup", "main.tup"},
		CompilationTarget{OS: "linux", Architecture: "amd64", PrimaryPath: "main"}, PrologConfig{})
	main, _ := p.Modules.Find(p.PrimaryModule)
	first, _ := p.Scopes.Find(1)
	p.Declarations = DeclarationTable{{ID: 1, Scope: first.ID, Kind: DeclType, Name: "RemoteType", Exported: true, Origin: first.Origin}}
	p.Types = TypeTable{{ID: 1, Kind: TypeNominal, Declaration: 1, HomeModule: first.Module, Name: "RemoteType", Origin: first.Origin}}
	p.Modules[2].Imports = []ImportBinding{{LocalName: "lib", Path: "a_lib", Target: 1, Origin: main.Origin}}
	if got := p.findQualifiedSelectorTypeCandidates(ScopeID(main.ID), "lib", "RemoteType"); len(got) != 1 || got[0] != 1 {
		t.Fatalf("unique qualifier did not resolve: %v", got)
	}
	p.Modules[2].Imports = append(p.Modules[2].Imports, ImportBinding{LocalName: "lib", Path: "b_lib", Target: 2, Origin: main.Origin})
	if got := p.findQualifiedSelectorTypeCandidates(ScopeID(main.ID), "lib", "RemoteType"); len(got) != 0 {
		t.Fatalf("qualifier is ambiguous even when only one module exports the member: %v", got)
	}
}
