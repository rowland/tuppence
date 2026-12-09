package ir

import (
	"github.com/rowland/tuppence/tup/ast"
	"github.com/rowland/tuppence/tup/parse"
	"github.com/rowland/tuppence/tup/source"
	"testing"
)

func TestSameBatchStringDefaultAlias(t *testing.T) {
	src := source.NewSource([]byte("Foo = type(value: \"text\")\nString = Word"), "test.tup")
	module, err := parse.Module(src, ast.NewModule("main"))
	if err != nil {
		t.Fatal(err)
	}
	var declarations []*ast.TypeDeclaration
	for _, item := range module.TopLevelItems {
		if d, ok := item.(*ast.TypeDeclaration); ok {
			declarations = append(declarations, d)
		}
	}
	p := IndexedProgram{
		Modules:      ModuleTable{{ID: 1, Name: "main", Files: []FileID{1}, Origin: testOrigin()}},
		SourceFiles:  SourceFileTable{{ID: 1, Path: "test.tup", Module: ModuleFileName{ModuleName: "main"}}},
		Declarations: DeclarationTable{{ID: 20, Scope: 1, Name: "Word", Kind: DeclType, Origin: testOrigin()}, {ID: 21, Scope: 1, Name: "new", Kind: DeclFunction, OwnerType: 20, Origin: testOrigin()}},
		Types:        TypeTable{{ID: 20, Name: "Word", Kind: TypeNominal, Declaration: 20, HomeModule: 1, Origin: testOrigin()}},
		Functions:    FunctionTable{{ID: 1, Declaration: 21, Parameters: []FunctionParameter{{Storage: StorageBytes}}, Result: 20, Storage: StorageBytes, Effect: EffectPure, Origin: testOrigin()}},
		Scopes:       ScopeTable{{ID: 0x80000001, Module: 1, Kind: ScopeProlog, Origin: testOrigin()}, {ID: 1, Parent: 0x80000001, Module: 1, Kind: ScopeModule, Initial: true, Entries: []ScopeEntry{{Name: "Word", Declaration: 20}}, Origin: testOrigin()}},
	}
	if !p.Valid() {
		t.Fatal("invalid initial snapshot")
	}
	if !p.InstallCollectedTypeDeclarations(1, CollectTypeDeclarations(1, 1, 1, 10, declarations)) {
		t.Fatalf("installation failed: %#v", p.Diagnostics)
	}
	foo, ok := p.Types.Find(11)
	if !ok || len(foo.Elements) != 1 || foo.Elements[0] != 20 || len(foo.ElementDefaults) != 1 {
		t.Fatalf("wrong field: %#v", foo)
	}
	if len(p.Expressions) != 1 || p.Expressions[0].Constructor != 1 || p.Expressions[0].LiteralValue != "text" {
		t.Fatalf("wrong expression: %#v", p.Expressions)
	}
	if !p.Valid() {
		t.Fatal("invalid installed snapshot")
	}
}
