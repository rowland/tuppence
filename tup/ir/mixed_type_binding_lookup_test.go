package ir

import "testing"

func TestSnapshotRejectsMixedTypeAndFunctionName(t *testing.T) {
	p := IndexedProgram{
		Modules:      ModuleTable{{ID: 1, Name: "main", Files: []FileID{1}, Origin: testOrigin()}},
		Scopes:       ScopeTable{{ID: 1, Module: 1, Kind: ScopeModule, Origin: testOrigin(), Entries: []ScopeEntry{{Name: "Int", Declaration: 2}, {Name: "Int", Declaration: 3}}}},
		Declarations: DeclarationTable{{ID: 2, Scope: 1, Name: "Int", Kind: DeclFunction, Origin: testOrigin()}, {ID: 3, Scope: 1, Name: "Int", Kind: DeclFunction, Origin: testOrigin()}},
	}
	if !p.Valid() {
		t.Fatal("function overload baseline must be valid")
	}
	p.Declarations[0].Kind = DeclType
	if p.Valid() {
		t.Fatal("mixed type/function name must be invalid")
	}
}

func TestOrdinaryAndDefaultRejectMixedSameScopeBinding(t *testing.T) {
	for _, tc := range []struct {
		name    string
		literal LiteralKind
	}{{"Int", LiteralInteger}, {"Float", LiteralFloat}} {
		t.Run(tc.name, func(t *testing.T) {
			p := IndexedProgram{
				Scopes:       ScopeTable{{ID: 1, Module: 1, Kind: ScopeModule, Initial: true, Entries: []ScopeEntry{{Name: tc.name, Declaration: 2}, {Name: tc.name, Declaration: 3}}, Origin: testOrigin()}},
				Declarations: DeclarationTable{{ID: 2, Scope: 1, Name: tc.name, Kind: DeclType, Origin: testOrigin()}, {ID: 3, Scope: 1, Name: tc.name, Kind: DeclFunction, Origin: testOrigin()}},
				Types:        TypeTable{{ID: 12, Name: tc.name, Kind: TypeNominal, Declaration: 2, HomeModule: 1, Origin: testOrigin()}},
			}
			if id, ok := p.ResolveTypeName(1, tc.name); ok {
				t.Errorf("ordinary lookup resolved malformed mixed binding: %d", id)
			}
			if id, ok := p.defaultLiteralType(1, CallArgument{Literal: tc.literal}); ok {
				t.Errorf("default lookup resolved malformed mixed binding: %d", id)
			}
		})
	}
}
