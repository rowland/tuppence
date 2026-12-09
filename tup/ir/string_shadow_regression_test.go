package ir

import "testing"

func TestStringDefaultHonorsLexicalShadow(t *testing.T) {
	p := IndexedProgram{
		Types:        TypeTable{{ID: 12, Name: "String", Kind: TypeNominal, Declaration: 2, HomeModule: 1, Origin: testOrigin()}, {ID: 13, Name: "String", Kind: TypeNominal, Declaration: 3, HomeModule: 1, Origin: testOrigin()}},
		Declarations: DeclarationTable{{ID: 2, Scope: 1, Name: "String", Kind: DeclType, Origin: testOrigin()}, {ID: 3, Scope: 2, Name: "String", Kind: DeclType, Origin: testOrigin()}},
		Scopes:       ScopeTable{{ID: 1, Module: 1, Kind: ScopeModule, Initial: true, Entries: []ScopeEntry{{Name: "String", Declaration: 2}}, Origin: testOrigin()}, {ID: 2, Parent: 1, Module: 1, Kind: ScopeBlock, Entries: []ScopeEntry{{Name: "String", Declaration: 3}}, Origin: testOrigin()}},
	}
	argument := CallArgument{Literal: LiteralString}
	if id, ok := p.defaultLiteralType(2, argument); !ok || id != 13 {
		t.Fatalf("nearer String: %d %t", id, ok)
	}
	p.Declarations[1].Kind = DeclFunction
	if id, ok := p.defaultLiteralType(2, argument); ok {
		t.Fatalf("wrong-kind shadow fell back to %d", id)
	}
}
