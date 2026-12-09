package ir

import (
	"github.com/rowland/tuppence/tup/ast"
	"github.com/rowland/tuppence/tup/parse"
	"github.com/rowland/tuppence/tup/source"
	"testing"
)

func TestLiteralConstructorIgnoresUnrelatedFunctionsInAnyOrder(t *testing.T) {
	for _, reverse := range []bool{false, true} {
		p := IndexedProgram{
			Modules:      ModuleTable{{ID: 1, Name: "main", Files: []FileID{1}, Origin: testOrigin()}},
			SourceFiles:  SourceFileTable{{ID: 1, Path: "test.tup", Module: ModuleFileName{ModuleName: "main"}}},
			Declarations: DeclarationTable{{ID: 20, Scope: 1, Name: "Word", Kind: DeclType, Origin: testOrigin()}, {ID: 21, Scope: 1, Name: "new", Kind: DeclFunction, OwnerType: 20, Origin: testOrigin()}, {ID: 22, Scope: 1, Name: "makeWord", Kind: DeclFunction, Origin: testOrigin()}},
			Types:        TypeTable{{ID: 20, Name: "Word", Kind: TypeNominal, Declaration: 20, HomeModule: 1, Origin: testOrigin()}},
			Functions:    FunctionTable{{ID: 1, Declaration: 21, Parameters: []FunctionParameter{{Storage: StorageI8}}, Result: 20, Storage: StorageI8, Effect: EffectPure, Origin: testOrigin()}, {ID: 2, Declaration: 22, Parameters: []FunctionParameter{{Type: 20}}, Result: 20, Storage: StorageI8, Effect: EffectPure, Origin: testOrigin()}},
			Scopes:       ScopeTable{{ID: 0x80000001, Module: 1, Kind: ScopeProlog, Origin: testOrigin()}, {ID: 1, Parent: 0x80000001, Module: 1, Kind: ScopeModule, Initial: true, Entries: []ScopeEntry{{Name: "Word", Declaration: 20}, {Name: "new", Declaration: 21}, {Name: "makeWord", Declaration: 22}}, Origin: testOrigin()}},
		}
		if reverse {
			p.Functions[0], p.Functions[1] = p.Functions[1], p.Functions[0]
		}
		if !p.Valid() {
			t.Fatal("fixture invalid")
		}
		argument := CallArgument{Literal: LiteralInteger, LiteralApplicability: IntegerLiteralApplicabilityForMagnitude([]byte{1})}
		if got, _, ok := p.literalConstructor(1, 20, argument); !ok || got != 1 {
			t.Errorf("reverse=%t: constructor=%d ok=%t; want Word.new", reverse, got, ok)
		}
		if got := p.FindCallCandidates(CallExpr{ID: 1, Scope: 1, Name: "makeWord", Arguments: []CallArgument{{Type: 20}}, Origin: testOrigin()}); len(got) != 1 || got[0] != 2 {
			t.Errorf("ordinary function lookup changed: %v", got)
		}
		p.Functions = FunctionTable{{ID: 2, Declaration: 22, Parameters: []FunctionParameter{{Type: 20}}, Result: 20, Storage: StorageI8, Effect: EffectPure, Origin: testOrigin()}}
		if got, _, ok := p.literalConstructor(1, 20, argument); ok {
			t.Errorf("unrelated function selected without Word.new: %d", got)
		}
	}
}

func TestTypeOwnedNewIsNotLexicallyVisible(t *testing.T) {
	p := IndexedProgram{Scopes: ScopeTable{{ID: 1, Module: 1, Kind: ScopeModule, Initial: true, Origin: testOrigin()}}}
	declaration := Declaration{ID: 21, Scope: 1, Name: "new", Kind: DeclFunction, OwnerType: 20, Origin: testOrigin()}
	if _, visible := p.functionVisibilityDistance(1, "new", declaration); visible {
		t.Fatal("type-owned new leaked into lexical function lookup")
	}
}

func TestTypeOwnedNewDuplicateSignaturesAreOwnerScoped(t *testing.T) {
	p := IndexedProgram{
		Modules:     ModuleTable{{ID: 1, Name: "main", Files: []FileID{1}, Origin: testOrigin()}},
		SourceFiles: SourceFileTable{{ID: 1, Path: "test.tup", Module: ModuleFileName{ModuleName: "main"}}},
		Declarations: DeclarationTable{
			{ID: 20, Scope: 1, Name: "Int", Kind: DeclType, Origin: testOrigin()},
			{ID: 21, Scope: 1, Name: "Float", Kind: DeclType, Origin: testOrigin()},
			{ID: 22, Scope: 1, Name: "new", Kind: DeclFunction, OwnerType: 20, Origin: testOrigin()},
			{ID: 23, Scope: 1, Name: "new", Kind: DeclFunction, OwnerType: 21, Origin: testOrigin()},
		},
		Types:     TypeTable{{ID: 20, Name: "Int", Kind: TypeNominal, Declaration: 20, HomeModule: 1, Origin: testOrigin()}, {ID: 21, Name: "Float", Kind: TypeNominal, Declaration: 21, HomeModule: 1, Origin: testOrigin()}},
		Functions: FunctionTable{{ID: 1, Declaration: 22, Parameters: []FunctionParameter{{Storage: StorageI8}}, Result: 20, Storage: StorageI8, Effect: EffectPure, Origin: testOrigin()}, {ID: 2, Declaration: 23, Parameters: []FunctionParameter{{Storage: StorageI8}}, Result: 21, Storage: StorageI8, Effect: EffectPure, Origin: testOrigin()}},
		Scopes:    ScopeTable{{ID: 0x80000001, Module: 1, Kind: ScopeProlog, Origin: testOrigin()}, {ID: 1, Parent: 0x80000001, Module: 1, Kind: ScopeModule, Initial: true, Entries: []ScopeEntry{{Name: "Int", Declaration: 20}, {Name: "Float", Declaration: 21}, {Name: "new", Declaration: 22}, {Name: "new", Declaration: 23}}, Origin: testOrigin()}},
	}
	if !p.Valid() {
		t.Fatal("equal signatures belonging to different types must be valid")
	}
	p.Declarations[3].OwnerType = 20
	p.Functions[1].Result = 20
	if p.Valid() {
		t.Fatal("equal signatures belonging to the same type must be invalid")
	}
}

func TestNumericFieldDefaultDiscoversTypeNew(t *testing.T) {
	src := source.NewSource([]byte("Foo = type(value: 0)"), "test.tup")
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
	collected := CollectTypeDeclarations(1, 1, 1, 10, declarations)
	p := IndexedProgram{
		Modules:      ModuleTable{{ID: 1, Name: "main", Files: []FileID{1}, Origin: testOrigin()}},
		SourceFiles:  SourceFileTable{{ID: 1, Path: "test.tup", Module: ModuleFileName{ModuleName: "main"}}},
		Declarations: DeclarationTable{{ID: 20, Scope: 1, Name: "Word", Kind: DeclType, Origin: testOrigin()}, {ID: 21, Scope: 1, Name: "new", Kind: DeclFunction, OwnerType: 20, Origin: testOrigin()}},
		Types:        TypeTable{{ID: 20, Name: "Word", Kind: TypeNominal, Declaration: 20, HomeModule: 1, Origin: testOrigin()}},
		Functions:    FunctionTable{{ID: 1, Declaration: 21, Parameters: []FunctionParameter{{Storage: StorageI8}}, Result: 20, Storage: StorageI8, Effect: EffectPure, Origin: testOrigin()}},
		Scopes:       ScopeTable{{ID: 0x80000001, Module: 1, Kind: ScopeProlog, Origin: testOrigin()}, {ID: 1, Parent: 0x80000001, Module: 1, Kind: ScopeModule, Initial: true, Entries: []ScopeEntry{{Name: "Word", Declaration: 20}, {Name: "new", Declaration: 21}}, Origin: testOrigin()}},
	}
	addNumericDefaultAlias(&p, "Int", "Word", 30, 20)
	if !p.Valid() {
		t.Fatal("initial fixture invalid")
	}
	argument := CallArgument{Literal: LiteralInteger, LiteralApplicability: IntegerLiteralApplicabilityForMagnitude([]byte{1})}
	if got, _, ok := p.literalConstructor(1, 20, argument); !ok || got != 1 {
		t.Fatalf("contextual selection did not discover Word.new: %d, %t", got, ok)
	}
	if !p.InstallCollectedTypeDeclarations(1, collected) {
		t.Fatalf("ordinary Word.new should be discovered through Int alias: %#v", p.Diagnostics)
	}
	if !p.Valid() {
		t.Fatal("installed snapshot invalid")
	}
	if len(p.Expressions) != 1 || p.Expressions[0].Constructor != 1 {
		t.Fatalf("wrong adaptation: %#v", p.Expressions)
	}
}

func TestInsertedDefaultRejectsNonSelectedConstructor(t *testing.T) {
	src := source.NewSource([]byte("Foo = type(value: 0)"), "test.tup")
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
		Modules: ModuleTable{{ID: 1, Name: "main", Files: []FileID{1}, Origin: testOrigin()}}, SourceFiles: SourceFileTable{{ID: 1, Path: "test.tup", Module: ModuleFileName{ModuleName: "main"}}},
		Declarations: DeclarationTable{{ID: 20, Scope: 1, Name: "Word", Kind: DeclType, Origin: testOrigin()}, {ID: 21, Scope: 1, Name: "new", Kind: DeclFunction, OwnerType: 20, Origin: testOrigin()}, {ID: 22, Scope: 1, Name: "new", Kind: DeclFunction, OwnerType: 20, Origin: testOrigin()}},
		Types:        TypeTable{{ID: 20, Name: "Word", Kind: TypeNominal, Declaration: 20, HomeModule: 1, Origin: testOrigin()}},
		Functions:    FunctionTable{{ID: 1, Declaration: 21, Parameters: []FunctionParameter{{Storage: StorageI8}}, Result: 20, Storage: StorageI8, Effect: EffectPure, Origin: testOrigin()}, {ID: 2, Declaration: 22, Parameters: []FunctionParameter{{Storage: StorageI64}}, Result: 20, Storage: StorageI64, Effect: EffectPure, Origin: testOrigin()}},
		Scopes:       ScopeTable{{ID: 0x80000001, Module: 1, Kind: ScopeProlog, Origin: testOrigin()}, {ID: 1, Parent: 0x80000001, Module: 1, Kind: ScopeModule, Initial: true, Entries: []ScopeEntry{{Name: "Word", Declaration: 20}, {Name: "new", Declaration: 21}, {Name: "new", Declaration: 22}}, Origin: testOrigin()}},
	}
	addNumericDefaultAlias(&p, "Int", "Word", 30, 20)
	if !p.Valid() || !p.InstallCollectedTypeDeclarations(1, CollectTypeDeclarations(1, 1, 1, 10, declarations)) || !p.Valid() {
		t.Fatalf("fixture invalid: %#v", p.Diagnostics)
	}
	if p.Expressions[0].Constructor != 1 {
		t.Fatal("expected I8 selection")
	}
	for _, constructor := range []FunctionID{1, 2} {
		for _, markers := range []struct{ owner, expression bool }{{true, false}, {false, true}, {false, false}} {
			p.Expressions[0].Constructor = constructor
			p.Defaults[0].InsertedDefault = markers.owner
			p.Expressions[0].InsertedDefault = markers.expression
			if p.Valid() {
				t.Errorf("accepted tuple literal default: constructor=%d owner=%t expression=%t", constructor, markers.owner, markers.expression)
			}
		}
	}
	p.Defaults[0].InsertedDefault = true
	p.Expressions[0].InsertedDefault = true
	p.Expressions[0].Constructor = 2
	if p.Valid() {
		t.Fatal("accepted non-selected I64 constructor")
	}
	p.Expressions[0].Constructor = 1
	if !p.Valid() {
		t.Fatal("rejected selected I8 constructor with provenance")
	}
}
