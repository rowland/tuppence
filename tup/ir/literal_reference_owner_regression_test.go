package ir

import "testing"

func TestLiteralReferenceRejectsFreeFunctionConstructor(t *testing.T) {
	p := IndexedProgram{
		Modules:      ModuleTable{{ID: 1, Name: "main", Files: []FileID{1}, Origin: testOrigin()}},
		SourceFiles:  SourceFileTable{{ID: 1, Path: "test.tup", Module: ModuleFileName{ModuleName: "main"}}},
		Declarations: DeclarationTable{{ID: 20, Scope: 1, Name: "Word", Kind: DeclType, Origin: testOrigin()}, {ID: 21, Scope: 1, Name: "new", Kind: DeclFunction, OwnerType: 20, Origin: testOrigin()}, {ID: 22, Scope: 1, Name: "makeWord", Kind: DeclFunction, Origin: testOrigin()}},
		Types:        TypeTable{{ID: 20, Name: "Word", Kind: TypeNominal, Declaration: 20, HomeModule: 1, Origin: testOrigin()}},
		Functions:    FunctionTable{{ID: 1, Declaration: 21, Parameters: []FunctionParameter{{Storage: StorageI8}}, Result: 20, Storage: StorageI8, Effect: EffectPure, Origin: testOrigin()}, {ID: 2, Declaration: 22, Parameters: []FunctionParameter{{Storage: StorageI8}}, Result: 20, Storage: StorageI8, Effect: EffectPure, Origin: testOrigin()}},
		Scopes:       ScopeTable{{ID: 0x80000001, Module: 1, Kind: ScopeProlog, Origin: testOrigin()}, {ID: 1, Parent: 0x80000001, Module: 1, Kind: ScopeModule, Initial: true, Entries: []ScopeEntry{{Name: "Word", Declaration: 20}, {Name: "new", Declaration: 21}, {Name: "makeWord", Declaration: 22}}, Origin: testOrigin()}},
		Expressions:  ExpressionTable{{ID: 1, Scope: 1, Literal: LiteralInteger, LiteralText: "1", LiteralTemplate: true, LiteralApplicability: IntegerLiteralApplicabilityForMagnitude([]byte{1}), ResolvedType: 20, Constructor: 1, Adaptation: AdaptLiteral, Origin: testOrigin()}},
	}
	if !p.Valid() {
		t.Fatal("valid type-owned literal constructor fixture rejected")
	}
	p.Expressions[0].Constructor = 2
	if p.Valid() {
		t.Fatal("literal reference accepted unrelated free function as constructor")
	}
}
