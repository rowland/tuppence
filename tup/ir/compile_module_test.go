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
