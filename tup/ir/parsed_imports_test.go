package ir

import (
	"testing"

	"github.com/rowland/tuppence/tup/ast"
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
