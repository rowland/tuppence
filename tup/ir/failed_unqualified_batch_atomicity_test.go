package ir

import (
	"github.com/rowland/tuppence/tup/ast"
	"testing"
)

func TestIndependentUnqualifiedBatchRetainsBestEffort(t *testing.T) {
	p := IndexedProgram{
		Scopes:        ScopeTable{{ID: 1, Module: 1, Kind: ScopeModule, Initial: true, Origin: testOrigin()}, {ID: 2, Module: 2, Kind: ScopeModule, Origin: testOrigin()}},
		ImportAliases: ImportAliasTable{{Scope: 1, LocalName: "Int", Module: 2, Declaration: 20, Origin: testOrigin()}},
		Declarations:  DeclarationTable{{ID: 20, Scope: 2, Name: "Int", Kind: DeclType, Exported: true, Origin: testOrigin()}},
		Types:         TypeTable{{ID: 20, Name: "Int", Kind: TypeNominal, Declaration: 20, HomeModule: 2, Origin: testOrigin()}},
	}
	decl := func(name, target string, offset int32) *ast.TypeDeclaration {
		return ast.NewTypeDeclaration(ast.NewTypeDeclarationLHS(nil, ast.NewTypeIdentifier(name, nil, offset, int32(len(name))), nil), ast.NewTypeReference(nil, ast.NewTypeIdentifier(target, nil, offset+4, int32(len(target))), nil, offset+4, int32(len(target))))
	}
	batch := CollectTypeDeclarations(1, 1, 1, 0, []*ast.TypeDeclaration{decl("Good", "Int", 0), decl("Forward", "Good", 10), decl("Bad", "Missing", 30)})
	if !p.InstallCollectedTypeDeclarations(1, batch) {
		t.Fatalf("independent batch rejected: %#v", p.Diagnostics)
	}
	if len(p.Declarations) != 4 || len(p.Scopes[0].Entries) != 3 || len(p.Aliases) != 2 || p.Aliases[0].Target != 20 || p.Aliases[1].Target != 20 || len(p.Diagnostics) != 1 {
		t.Fatalf("best effort changed: %#v", p)
	}
}

func TestFailedUnqualifiedBatchDependencyRollsBack(t *testing.T) {
	p := IndexedProgram{Scopes: ScopeTable{{ID: 1, Module: 1, Kind: ScopeModule, Initial: true, Origin: testOrigin()}}}
	decl := func(name, target string, offset int32) *ast.TypeDeclaration {
		return ast.NewTypeDeclaration(ast.NewTypeDeclarationLHS(nil, ast.NewTypeIdentifier(name, nil, offset, int32(len(name))), nil), ast.NewTypeReference(nil, ast.NewTypeIdentifier(target, nil, offset+4, int32(len(target))), nil, offset+4, int32(len(target))))
	}
	batch := CollectTypeDeclarations(1, 1, 1, 0, []*ast.TypeDeclaration{decl("A", "B", 0), decl("B", "Missing", 10)})
	if p.InstallCollectedTypeDeclarations(1, batch) {
		t.Fatal("failed dependent batch installed")
	}
	if len(p.Declarations) != 0 || len(p.Scopes[0].Entries) != 0 || len(p.Aliases) != 0 || len(p.TypeReferences) != 0 {
		t.Fatalf("failed batch published state: %#v", p)
	}
	if len(p.Diagnostics) != 2 || p.Diagnostics[0].Code != "MODULE_TYPE_ALIAS_DEPENDENCY_UNSUPPORTED" || p.Diagnostics[0].Origin.Primary.Start >= p.Diagnostics[1].Origin.Primary.Start {
		t.Fatalf("diagnostics not in source order: %#v", p.Diagnostics)
	}
}
