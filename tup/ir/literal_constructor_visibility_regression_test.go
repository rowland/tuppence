package ir

import "testing"

func TestIndexedProgramLiteralConstructorMustBeVisible(t *testing.T) {
	program := IndexedProgram{
		Modules: ModuleTable{{ID: 1, Name: "main", Files: []FileID{1}, Origin: testOrigin()}},
		Scopes: ScopeTable{
			{ID: 1, Module: 1, Kind: ScopeModule, Origin: testOrigin()},
			{ID: 2, Parent: 1, Module: 1, Kind: ScopeBlock, Origin: testOrigin()},
			{ID: 3, Parent: 1, Module: 1, Kind: ScopeBlock, Origin: testOrigin()},
		},
		Declarations: DeclarationTable{
			{ID: 1, Scope: 2, Name: "new", Kind: DeclFunction, OwnerType: 2, Origin: testOrigin()},
			{ID: 2, Scope: 2, Name: "Item", Kind: DeclType, Origin: testOrigin()},
		},
		Types:       TypeTable{{ID: 1, Name: "Item", Kind: TypeNominal, Declaration: 2, HomeModule: 1, Origin: testOrigin()}},
		Functions:   FunctionTable{{ID: 1, Declaration: 1, Parameters: []FunctionParameter{{Storage: StorageF32}}, Result: 1, Storage: StorageF32, Effect: EffectPure, Origin: testOrigin()}},
		Expressions: ExpressionTable{{ID: 1, Scope: 2, Literal: LiteralFloat, LiteralText: "1.5", LiteralTemplate: true, ResolvedType: 1, Constructor: 1, Adaptation: AdaptLiteral, Origin: testOrigin()}},
	}
	if !program.Valid() {
		t.Fatal("literal using a constructor in its own scope must be valid")
	}
	program.Expressions[0].Scope = 3
	if _, visible := program.functionCandidateVisibilityDistance(3, program.Declarations[0]); visible {
		t.Fatal("owner and constructor in sibling block unexpectedly visible")
	}
	if program.Valid() {
		t.Fatal("literal must not select a constructor of an inaccessible sibling-block type")
	}
}
