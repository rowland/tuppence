package ir

import "testing"

func TestDefaultConstructorRejectsOwnerFromDifferentScope(t *testing.T) {
	p := IndexedProgram{
		Types:        TypeTable{{ID: 10, Name: "Int", Kind: TypeNominal, Declaration: 10, HomeModule: 1, Origin: testOrigin()}},
		Declarations: DeclarationTable{{ID: 10, Scope: 1, Name: "Int", Kind: DeclType, Origin: testOrigin()}, {ID: 2, Scope: 2, Name: "new", Kind: DeclFunction, OwnerType: 10, Origin: testOrigin()}},
		Functions:    FunctionTable{{ID: 2, Declaration: 2, Parameters: []FunctionParameter{{Storage: StorageI8}}, Result: 10, Storage: StorageI8, Effect: EffectPure, Origin: testOrigin()}},
		Scopes:       ScopeTable{{ID: 1, Module: 1, Kind: ScopeModule, Initial: true, Entries: []ScopeEntry{{Name: "Int", Declaration: 10}}, Origin: testOrigin()}, {ID: 2, Parent: 1, Module: 1, Kind: ScopeFunction, Origin: testOrigin()}},
	}
	arg := CallArgument{Literal: LiteralInteger, LiteralApplicability: IntegerLiteralApplicabilityForMagnitude([]byte{1})}
	if _, ok := p.defaultLiteralConstructor(CallExpr{Scope: 1}, arg, 10); ok {
		t.Fatal("accepted constructor declared outside owner's scope")
	}
}
