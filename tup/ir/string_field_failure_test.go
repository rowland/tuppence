package ir

import (
	"github.com/rowland/tuppence/tup/ast"
	"github.com/rowland/tuppence/tup/parse"
	"github.com/rowland/tuppence/tup/source"
	"strings"
	"testing"
)

func TestStringFieldDefaultMissingConstructorIsAtomic(t *testing.T) {
	src := source.NewSource([]byte(`Foo = type(value: "text")`), "test.tup")
	m, err := parse.Module(src, ast.NewModule("main"))
	if err != nil {
		t.Fatal(err)
	}
	var decls []*ast.TypeDeclaration
	for _, item := range m.TopLevelItems {
		if d, ok := item.(*ast.TypeDeclaration); ok {
			decls = append(decls, d)
		}
	}
	p := IndexedProgram{
		Modules:      ModuleTable{{ID: 1, Name: "main", Files: []FileID{1}, Origin: testOrigin()}},
		SourceFiles:  SourceFileTable{{ID: 1, Path: "test.tup", Module: ModuleFileName{ModuleName: "main"}}},
		Declarations: DeclarationTable{{ID: 20, Scope: 1, Name: "String", Kind: DeclType, Origin: testOrigin()}, {ID: 21, Scope: 1, Name: "other", Kind: DeclFunction, OwnerType: 20, Origin: testOrigin()}},
		Types:        TypeTable{{ID: 20, Name: "String", Kind: TypeNominal, Declaration: 20, HomeModule: 1, Origin: testOrigin()}},
		Functions:    FunctionTable{{ID: 1, Declaration: 21, Parameters: []FunctionParameter{{Storage: StorageBytes}}, Result: 20, Storage: StorageBytes, Effect: EffectPure, Origin: testOrigin()}},
		Scopes:       ScopeTable{{ID: 0x80000001, Module: 1, Kind: ScopeProlog, Origin: testOrigin()}, {ID: 1, Parent: 0x80000001, Module: 1, Kind: ScopeModule, Initial: true, Entries: []ScopeEntry{{Name: "String", Declaration: 20}}, Origin: testOrigin()}},
	}
	if !p.Valid() {
		t.Fatal("invalid initial fixture")
	}
	before := p.Dump()
	if p.InstallCollectedTypeDeclarations(1, CollectTypeDeclarations(1, 1, 1, 10, decls)) {
		t.Fatal("accepted unrelated method as constructor")
	}
	if len(p.Diagnostics) == 0 {
		t.Fatal("expected diagnostic")
	}
	p.Diagnostics = nil
	if p.Dump() != before || !p.Valid() {
		t.Fatal("failure changed snapshot")
	}
}

func TestStringFieldDefaultMissingTypeIsAtomic(t *testing.T) {
	src := source.NewSource([]byte(`Foo = type(value: "text")`), "test.tup")
	m, err := parse.Module(src, ast.NewModule("main"))
	if err != nil {
		t.Fatal(err)
	}
	var decls []*ast.TypeDeclaration
	for _, item := range m.TopLevelItems {
		if d, ok := item.(*ast.TypeDeclaration); ok {
			decls = append(decls, d)
		}
	}
	collected := CollectTypeDeclarations(1, 1, 1, 10, decls)
	p := IndexedProgram{Modules: ModuleTable{{ID: 1, Name: "main", Files: []FileID{1}, Origin: testOrigin()}}, SourceFiles: SourceFileTable{{ID: 1, Path: "test.tup", Module: ModuleFileName{ModuleName: "main"}}}, Scopes: ScopeTable{{ID: 0x80000001, Module: 1, Kind: ScopeProlog, Origin: testOrigin()}, {ID: 1, Parent: 0x80000001, Module: 1, Kind: ScopeModule, Initial: true, Origin: testOrigin()}}}
	before := p.Dump()
	if p.InstallCollectedTypeDeclarations(1, collected) {
		t.Fatal("missing String accepted")
	}
	if len(p.Diagnostics) != 1 || p.Diagnostics[0].Code != "TYPE_DEFAULT_TYPE_NOT_FOUND" || !strings.Contains(p.Diagnostics[0].Message, "string") {
		t.Fatalf("wrong diagnostics: %#v", p.Diagnostics)
	}
	p.Diagnostics = nil
	if p.Dump() != before || !p.Valid() {
		t.Fatal("failure changed snapshot")
	}
}
