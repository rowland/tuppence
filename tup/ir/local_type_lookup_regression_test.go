package ir

import "testing"

func TestResolveTypeNameUnresolvedLocalShadowsOuter(t *testing.T) {
	o := Origin{Primary: Span{File: 1, Start: 10, End: 20}}
	p := IndexedProgram{
		Scopes:       ScopeTable{{ID: 1, Module: 1, Kind: ScopeModule, Initial: true, Entries: []ScopeEntry{{Name: "Int", Declaration: 1}}}, {ID: 2, Parent: 1, Module: 1, Kind: ScopeFunction, Entries: []ScopeEntry{{Name: "Int", Declaration: 2}}}},
		Declarations: DeclarationTable{{ID: 1, Scope: 1, Name: "Int", Kind: DeclType, Origin: o}, {ID: 2, Scope: 2, Name: "Int", Kind: DeclType, Origin: o}},
		Types:        TypeTable{{ID: 1, Name: "Int", Kind: TypeNominal, Declaration: 1, HomeModule: 1, Origin: o}},
	}
	if id, ok := p.ResolveTypeName(2, "Int"); ok {
		t.Fatalf("unresolved local shadow resolved outer type %d", id)
	}
	if id, ok := p.defaultLiteralType(2, CallArgument{Literal: LiteralInteger}); ok {
		t.Fatalf("default resolved outer type %d", id)
	}
}

func TestResolveTypeNameRejectsForgedLocalAliasRHS(t *testing.T) {
	o := Origin{Primary: Span{File: 1, Start: 10, End: 20}}
	local := Origin{Primary: Span{File: 1, Start: 30, End: 40}}
	rhs := Origin{Primary: Span{File: 1, Start: 35, End: 40}}
	p := IndexedProgram{
		Scopes:         ScopeTable{{ID: 1, Module: 1, Kind: ScopeModule, Initial: true, Entries: []ScopeEntry{{Name: "Word", Declaration: 1}}}, {ID: 2, Parent: 1, Module: 1, Kind: ScopeFunction, Entries: []ScopeEntry{{Name: "Int", Declaration: 2}}}},
		Declarations:   DeclarationTable{{ID: 1, Scope: 1, Name: "Word", Kind: DeclType, Origin: o}, {ID: 2, Scope: 2, Name: "Int", Kind: DeclType, Origin: local}},
		Types:          TypeTable{{ID: 1, Name: "Word", Kind: TypeNominal, Declaration: 1, HomeModule: 1, Origin: o}},
		Aliases:        TypeAliasTable{{Declaration: 2, Target: 1, Origin: rhs}},
		TypeReferences: []ResolvedTypeReference{{Reference: TypeReference{ID: 2, Scope: 2, Name: "Word", Origin: rhs}, Type: 1}},
	}
	if id, ok := p.ResolveTypeName(2, "Int"); !ok || id != 1 {
		t.Fatalf("valid alias: %d %t", id, ok)
	}
	p.TypeReferences[0].Reference.Name = "Missing"
	if id, ok := p.defaultLiteralType(2, CallArgument{Literal: LiteralInteger}); ok {
		t.Fatalf("default accepted forged RHS: %d", id)
	}
	if id, ok := p.ResolveTypeName(2, "Int"); ok {
		t.Fatalf("ordinary lookup accepted forged RHS: %d", id)
	}
}
