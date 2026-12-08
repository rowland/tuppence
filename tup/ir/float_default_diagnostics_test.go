package ir

import (
	"reflect"
	"testing"

	"github.com/rowland/tuppence/tup/ast"
	"github.com/rowland/tuppence/tup/parse"
	"github.com/rowland/tuppence/tup/source"
)

func TestIntegerFieldDefaultMissingTypeIsDiagnosticAndAtomic(t *testing.T) {
	src := source.NewSource([]byte("Foo = type(value: 1)"), "test.tup")
	module, err := parse.Module(src, ast.NewModule("main"))
	if err != nil {
		t.Fatal(err)
	}
	var declarations []*ast.TypeDeclaration
	for _, item := range module.TopLevelItems {
		if declaration, ok := item.(*ast.TypeDeclaration); ok {
			declarations = append(declarations, declaration)
		}
	}
	collected := CollectTypeDeclarations(1, 1, 1, 10, declarations)
	program := IndexedProgram{
		Modules:     ModuleTable{{ID: 1, Name: "main", Files: []FileID{1}, Origin: testOrigin()}},
		SourceFiles: SourceFileTable{{ID: 1, Path: "test.tup", Module: ModuleFileName{ModuleName: "main"}}},
		Scopes:      ScopeTable{{ID: 0x80000001, Module: 1, Kind: ScopeProlog, Origin: testOrigin()}, {ID: 1, Parent: 0x80000001, Module: 1, Kind: ScopeModule, Initial: true, Origin: testOrigin()}},
	}
	before := program.Dump()
	if program.InstallCollectedTypeDeclarations(1, collected) || len(program.Diagnostics) != 1 {
		t.Fatalf("expected missing Int diagnostic: %#v", program.Diagnostics)
	}
	if program.Diagnostics[0].Code != "TYPE_DEFAULT_TYPE_NOT_FOUND" || program.Diagnostics[0].Message != "integer field default requires a visible Int type" {
		t.Fatalf("wrong diagnostic: %#v", program.Diagnostics[0])
	}
	program.Diagnostics = nil
	if program.Dump() != before {
		t.Fatal("failed installation changed program")
	}
}

func TestFloatFieldDefaultInaccessibleTypeIsDiagnosticAndAtomic(t *testing.T) {
	src := source.NewSource([]byte("Foo = type(value: 1.5)"), "test.tup")
	module, err := parse.Module(src, ast.NewModule("main"))
	if err != nil {
		t.Fatal(err)
	}
	var declarations []*ast.TypeDeclaration
	for _, item := range module.TopLevelItems {
		if declaration, ok := item.(*ast.TypeDeclaration); ok {
			declarations = append(declarations, declaration)
		}
	}
	collected := CollectTypeDeclarations(1, 1, 1, 10, declarations)
	if len(collected.PendingDefaults) != 1 {
		t.Fatalf("pending defaults: %#v", collected.PendingDefaults)
	}
	otherOrigin := Origin{Primary: Span{File: 2, Start: 0, End: 1}}
	program := IndexedProgram{
		Modules:         ModuleTable{{ID: 1, Name: "main", Files: []FileID{1}, Origin: testOrigin()}, {ID: 2, Name: "other", Files: []FileID{2}, Origin: otherOrigin}},
		SourceFiles:     SourceFileTable{{ID: 1, Path: "test.tup", Module: ModuleFileName{ModuleName: "main"}}, {ID: 2, Path: "other.tup", Module: ModuleFileName{ModuleName: "other"}}},
		Declarations:    DeclarationTable{{ID: 20, Scope: 2, Name: "Real", Kind: DeclType, Origin: otherOrigin}},
		Types:           TypeTable{{ID: 20, Name: "Real", Kind: TypeNominal, Declaration: 20, HomeModule: 2, Origin: otherOrigin}},
		Scopes:          ScopeTable{{ID: 0x80000001, Module: 1, Kind: ScopeProlog, Origin: testOrigin()}, {ID: 1, Parent: 0x80000001, Module: 1, Kind: ScopeModule, Initial: true, Origin: testOrigin()}, {ID: 0x80000002, Module: 2, Kind: ScopeProlog, Origin: otherOrigin}, {ID: 2, Parent: 0x80000002, Module: 2, Kind: ScopeModule, Initial: true, Entries: []ScopeEntry{{Name: "Real", Declaration: 20}}, Origin: otherOrigin}},
		LiteralDefaults: LiteralDefaults{Float: 20},
	}
	if !program.Valid() {
		t.Fatalf("invalid fixture: %s", program.Dump())
	}
	if program.typeVisible(1, 20) {
		t.Fatal("fixture type must be inaccessible")
	}
	before := program.Dump()
	if program.InstallCollectedTypeDeclarations(1, collected) {
		t.Fatal("inaccessible float type must fail")
	}
	if len(program.Diagnostics) != 1 {
		t.Fatalf("expected one diagnostic, got %#v", program.Diagnostics)
	}
	diagnostic := program.Diagnostics[0]
	if diagnostic.Code != "TYPE_DEFAULT_TYPE_NOT_FOUND" || diagnostic.Message != "float field default requires a visible Float type" || !reflect.DeepEqual(diagnostic.Origin, collected.PendingDefaults[0].Origin) {
		t.Fatalf("wrong diagnostic: %#v", diagnostic)
	}
	program.Diagnostics = nil
	if program.Dump() != before {
		t.Fatalf("failed installation changed program: %s", program.Dump())
	}
}

func TestFloatFieldDefaultMissingConfigurationIsDiagnosticAndAtomic(t *testing.T) {
	src := source.NewSource([]byte("Foo = type(value: 1.5)"), "test.tup")
	module, err := parse.Module(src, ast.NewModule("main"))
	if err != nil {
		t.Fatal(err)
	}
	var declarations []*ast.TypeDeclaration
	for _, item := range module.TopLevelItems {
		if declaration, ok := item.(*ast.TypeDeclaration); ok {
			declarations = append(declarations, declaration)
		}
	}
	collected := CollectTypeDeclarations(1, 1, 1, 10, declarations)
	if len(collected.PendingDefaults) != 1 {
		t.Fatalf("pending defaults: %#v", collected.PendingDefaults)
	}
	program := IndexedProgram{
		Modules:     ModuleTable{{ID: 1, Name: "main", Files: []FileID{1}, Origin: testOrigin()}},
		SourceFiles: SourceFileTable{{ID: 1, Path: "test.tup", Module: ModuleFileName{ModuleName: "main"}}},
		Scopes:      ScopeTable{{ID: 0x80000001, Module: 1, Kind: ScopeProlog, Origin: testOrigin()}, {ID: 1, Parent: 0x80000001, Module: 1, Kind: ScopeModule, Initial: true, Origin: testOrigin()}},
	}
	before := program.Dump()
	if program.InstallCollectedTypeDeclarations(1, collected) {
		t.Fatal("missing float configuration must fail")
	}
	if len(program.Diagnostics) != 1 {
		t.Fatalf("expected one diagnostic, got %#v", program.Diagnostics)
	}
	diagnostic := program.Diagnostics[0]
	if diagnostic.Code != "TYPE_DEFAULT_TYPE_NOT_FOUND" || diagnostic.Message != "float field default requires a visible Float type" || !reflect.DeepEqual(diagnostic.Origin, collected.PendingDefaults[0].Origin) {
		t.Fatalf("wrong diagnostic: %#v", diagnostic)
	}
	program.Diagnostics = nil
	if !reflect.DeepEqual(program.Diagnostics, []Diagnostic(nil)) || program.Dump() != before {
		t.Fatalf("failed installation changed program: %s", program.Dump())
	}
}
