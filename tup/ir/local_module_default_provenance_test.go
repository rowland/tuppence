package ir

import "testing"

func TestLocalDefaultRejectsForgedDownstreamModuleAlias(t *testing.T) {
	o := Origin{Primary: Span{File: 1, Start: 10, End: 20}}
	r := Origin{Primary: Span{File: 1, Start: 15, End: 20}}
	localOrigin := Origin{Primary: Span{File: 1, Start: 30, End: 40}}
	localRHS := Origin{Primary: Span{File: 1, Start: 35, End: 40}}
	p := IndexedProgram{
		Scopes:         ScopeTable{{ID: 1, Module: 1, Kind: ScopeModule, Initial: true, Entries: []ScopeEntry{{Name: "Word", Declaration: 1}, {Name: "Other", Declaration: 3}}}, {ID: 2, Parent: 1, Module: 1, Kind: ScopeFunction, Entries: []ScopeEntry{{Name: "Int", Declaration: 2}}}},
		Declarations:   DeclarationTable{{ID: 1, Scope: 1, Name: "Word", Kind: DeclType, Origin: o}, {ID: 2, Scope: 2, Name: "Int", Kind: DeclType, Origin: localOrigin}, {ID: 3, Scope: 1, Name: "Other", Kind: DeclType, Origin: o}},
		Types:          TypeTable{{ID: 1, Name: "Word", Kind: TypeNominal, Declaration: 1, HomeModule: 1, Origin: o}},
		Aliases:        TypeAliasTable{{Declaration: 2, Target: 1, Origin: localRHS}, {Declaration: 3, Target: 1, Origin: r}},
		TypeReferences: []ResolvedTypeReference{{Reference: TypeReference{ID: 2, Scope: 2, Name: "Other", Origin: localRHS}, Type: 1}, {Reference: TypeReference{ID: 3, Scope: 1, Name: "Word", Origin: r}, Type: 1}},
	}
	if id, ok := p.defaultLiteralType(2, CallArgument{Literal: LiteralInteger}); !ok || id != 1 {
		t.Fatalf("valid chain: %d %t", id, ok)
	}
	p.TypeReferences[1].Reference.Name = "Missing"
	if id, ok := p.defaultLiteralType(2, CallArgument{Literal: LiteralInteger}); ok {
		t.Fatalf("forged downstream alias resolved %d", id)
	}
}
