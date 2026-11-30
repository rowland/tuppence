package ir

import (
	"testing"

	"github.com/rowland/tuppence/tup/ast"
	"github.com/rowland/tuppence/tup/source"
)

func TestCompileParsedModuleTypeDeclarationsUsesNodeSourceFile(t *testing.T) {
	src := source.NewSource([]byte("Bad"), "second.tup")
	bad := ast.NewTypeDeclaration(ast.NewTypeDeclarationLHS(nil, ast.NewTypeIdentifier("Bad", nil, 0, 3), nil), ast.NewFixedSizeArrayType(nil, nil))
	bad.SetPos(src, 0, 3)
	module := ast.NewModule("main")
	module.AddTopLevelItem(bad)
	files := SourceFileTable{{ID: FileID(7), Path: "second.tup"}}
	sources := map[FileID]*source.Source{FileID(7): src}
	installed, report := CompileParsedModuleTypeDeclarations(&IndexedProgram{}, module, ModuleID(1), ScopeID(1), files, DeclID(0), sources)
	if installed || !report.Valid() || len(report.Diagnostics) != 1 || report.Diagnostics[0].Origin.Primary.File != FileID(7) || report.Formatted[0] != "second.tup:1:1: error[TYPE_BODY_INVALID]: fixed array requires a non-negative integer size" {
		t.Fatalf("parsed module source mapping lost diagnostic provenance: installed=%t report=%#v", installed, report)
	}
}

func TestCompileParsedModuleTypeDeclarationsPreservesNestedDiagnosticFiles(t *testing.T) {
	firstSource := source.NewSource([]byte("BadOne"), "first.tup")
	secondSource := source.NewSource([]byte("BadTwo"), "second.tup")
	first := ast.NewTypeDeclaration(ast.NewTypeDeclarationLHS(nil, ast.NewTypeIdentifier("BadOne", nil, 0, 6), nil), ast.NewFixedSizeArrayType(nil, nil))
	second := ast.NewTypeDeclaration(ast.NewTypeDeclarationLHS(nil, ast.NewTypeIdentifier("BadTwo", nil, 0, 6), nil), ast.NewFixedSizeArrayType(nil, nil))
	first.SetPos(firstSource, 0, 6)
	second.SetPos(secondSource, 0, 6)
	module := ast.NewModule("main")
	module.AddTopLevelItem(first)
	module.AddTopLevelItem(second)
	files := SourceFileTable{{ID: FileID(1), Path: "first.tup"}, {ID: FileID(2), Path: "second.tup"}}
	sources := map[FileID]*source.Source{FileID(1): firstSource, FileID(2): secondSource}
	installed, report := CompileParsedModuleTypeDeclarations(&IndexedProgram{}, module, ModuleID(1), ScopeID(1), files, DeclID(0), sources)
	if installed || !report.Valid() || len(report.Diagnostics) != 2 || report.Diagnostics[0].Origin.Primary.File != FileID(1) || report.Diagnostics[1].Origin.Primary.File != FileID(2) || report.Formatted[0][:len("first.tup:")] != "first.tup:" || report.Formatted[1][:len("second.tup:")] != "second.tup:" {
		t.Fatalf("multi-file nested diagnostics lost source identity: installed=%t report=%#v", installed, report)
	}
}

func TestCompileParsedModuleTypeDeclarationsUsesUnderlyingExportSource(t *testing.T) {
	src := source.NewSource([]byte("Bad"), "exported.tup")
	bad := ast.NewTypeDeclaration(ast.NewTypeDeclarationLHS(nil, ast.NewTypeIdentifier("Bad", nil, 0, 3), nil), ast.NewFixedSizeArrayType(nil, nil))
	bad.SetPos(src, 0, 3)
	exported := ast.NewExportTypeDeclaration(*bad)
	module := ast.NewModule("main")
	module.AddTopLevelItem(exported)
	installed, report := CompileParsedModuleTypeDeclarations(&IndexedProgram{}, module, ModuleID(1), ScopeID(1), SourceFileTable{{ID: FileID(8), Path: "exported.tup"}}, DeclID(0), map[FileID]*source.Source{FileID(8): src})
	if installed || !report.Valid() || len(report.Diagnostics) != 1 || report.Diagnostics[0].Origin.Primary.File != FileID(8) || report.Formatted[0] != "exported.tup:1:1: error[TYPE_BODY_INVALID]: fixed array requires a non-negative integer size" {
		t.Fatalf("export wrapper lost underlying source identity: installed=%t report=%#v", installed, report)
	}
}

func TestCompileParsedModuleTypeDeclarationsAssignsMultiFileIdentity(t *testing.T) {
	sourceOne := source.NewSource([]byte("A = Int"), "one.tup")
	sourceTwo := source.NewSource([]byte("B = Int"), "two.tup")
	first := ast.NewTypeDeclaration(ast.NewTypeDeclarationLHS(nil, ast.NewTypeIdentifier("A", nil, 0, 1), nil), ast.NewTypeReference(nil, ast.NewTypeIdentifier("Int", nil, 4, 3), nil, 4, 3))
	second := ast.NewTypeDeclaration(ast.NewTypeDeclarationLHS(nil, ast.NewTypeIdentifier("B", nil, 0, 1), nil), ast.NewTypeReference(nil, ast.NewTypeIdentifier("Int", nil, 4, 3), nil, 4, 3))
	first.SetPos(sourceOne, 0, 7)
	second.SetPos(sourceTwo, 0, 7)
	module := ast.NewModule("main")
	module.AddSource(sourceOne)
	module.AddSource(sourceTwo)
	module.AddTopLevelItem(first)
	module.AddTopLevelItem(second)
	prolog := ScopeID(0x80000001)
	program := &IndexedProgram{
		Scopes: ScopeTable{
			{ID: prolog, Module: ModuleID(1), Kind: ScopeProlog, Origin: testOrigin()},
			{ID: ScopeID(1), Parent: prolog, Module: ModuleID(1), Kind: ScopeModule, Initial: true, Origin: testOrigin()},
			{ID: ScopeID(2), Module: ModuleID(2), Kind: ScopeModule, Origin: testOrigin()},
		},
		ImportAliases: ImportAliasTable{{Scope: ScopeID(1), LocalName: "Int", Module: ModuleID(2), Declaration: DeclID(20), Origin: testOrigin()}},
		Declarations:  DeclarationTable{{ID: DeclID(20), Scope: ScopeID(2), Name: "Int", Kind: DeclType, Exported: true, Origin: testOrigin()}},
		Types:         TypeTable{{ID: TypeID(20), Name: "Int", Kind: TypeNominal, Declaration: DeclID(20), HomeModule: ModuleID(2), Origin: testOrigin()}},
	}
	files := SourceFileTable{{ID: FileID(1), Path: "one.tup"}, {ID: FileID(2), Path: "two.tup"}}
	installed, report := CompileParsedModuleTypeDeclarations(program, module, ModuleID(1), ScopeID(1), files, DeclID(0), map[FileID]*source.Source{FileID(1): sourceOne, FileID(2): sourceTwo})
	if !installed || !report.Valid() || len(program.Declarations) != 3 || program.Declarations[1].ID != DeclID(1) || program.Declarations[2].ID != DeclID(2) || program.Declarations[1].Origin.Primary.File != FileID(1) || program.Declarations[2].Origin.Primary.File != FileID(2) {
		t.Fatalf("multi-file compilation lost deterministic identity: installed=%t report=%#v declarations=%#v", installed, report, program.Declarations)
	}
}

func TestCollectModuleTypeDeclarationsExtractsExportedAndOrdinaryTypes(t *testing.T) {
	ordinary := ast.NewTypeDeclaration(ast.NewTypeDeclarationLHS(nil, ast.NewTypeIdentifier("Ordinary", nil, 0, 8), nil), ast.NewTypeReference(nil, ast.NewTypeIdentifier("Int", nil, 11, 3), nil, 11, 3))
	exported := ast.NewExportTypeDeclaration(*ast.NewTypeDeclaration(ast.NewTypeDeclarationLHS(nil, ast.NewTypeIdentifier("Exported", nil, 15, 8), nil), ast.NewTypeReference(nil, ast.NewTypeIdentifier("Int", nil, 26, 3), nil, 26, 3)))
	module := ast.NewModule("main")
	module.AddTopLevelItem(ordinary)
	module.AddTopLevelItem(exported)
	declarations := CollectModuleTypeDeclarations(module, ModuleID(1), ScopeID(1), FileID(1), DeclID(0))
	if len(declarations) != 2 || declarations[0] != ordinary || declarations[1].LHS.Name.String() != "Exported" {
		t.Fatalf("module type extraction lost declarations: %#v", declarations)
	}
}
