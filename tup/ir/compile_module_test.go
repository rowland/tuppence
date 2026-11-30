package ir

import (
	"testing"

	"github.com/rowland/tuppence/tup/ast"
)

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
