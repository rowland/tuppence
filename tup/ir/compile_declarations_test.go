package ir

import (
	"testing"

	"github.com/rowland/tuppence/tup/ast"
	"github.com/rowland/tuppence/tup/source"
)

func TestCompileTypeDeclarationsInstallsAndReports(t *testing.T) {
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
	declaration := ast.NewTypeDeclaration(
		ast.NewTypeDeclarationLHS(nil, ast.NewTypeIdentifier("Answer", nil, 0, 6), nil),
		ast.NewTypeReference(nil, ast.NewTypeIdentifier("Int", nil, 9, 3), nil, 9, 3),
	)
	installed, report := CompileTypeDeclarations(program, ModuleID(1), ScopeID(1), FileID(1), DeclID(0), []*ast.TypeDeclaration{declaration}, map[FileID]*source.Source{FileID(1): source.NewSource([]byte("Answer = Int"), "main.tup")})
	if !installed || !report.Valid() || len(program.Aliases) != 1 || len(report.Diagnostics) != 0 || len(report.Formatted) != 0 {
		t.Fatalf("type compilation did not install cleanly: installed=%t report=%#v program=%#v", installed, report, program)
	}
}

func TestCompileTypeDeclarationsReportsMalformedInput(t *testing.T) {
	program := &IndexedProgram{}
	malformed := ast.NewTypeDeclaration(
		ast.NewTypeDeclarationLHS(nil, ast.NewTypeIdentifier("Bad", nil, 0, 3), nil),
		ast.NewTypeTuple(ast.NewTupleType([]ast.TupleTypeMemberNode{ast.NewTupleTypeMember(nil, ast.NewUnionType(nil))})),
	)
	installed, report := CompileTypeDeclarations(program, ModuleID(1), ScopeID(1), FileID(1), DeclID(0), []*ast.TypeDeclaration{malformed}, nil)
	if installed || !report.Valid() || len(report.Diagnostics) != 1 || report.Diagnostics[0].Code != "TYPE_BODY_INVALID" {
		t.Fatalf("malformed type compilation lost diagnostics: installed=%t report=%#v", installed, report)
	}
}
