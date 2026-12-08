package ir

import "testing"

func TestInvalidModuleAliasShadowsPrologType(t *testing.T) {
	o := Origin{Primary: Span{File: 1, Start: 10, End: 20}}
	p := IndexedProgram{
		Modules: ModuleTable{{ID: 1, Name: "main"}, {ID: 2, Name: "core"}},
		Prolog:  PrologConfig{Enabled: true, Modules: []ModuleID{2}, Architecture: "amd64"},
		Scopes: ScopeTable{
			{ID: 3, Module: 1, Kind: ScopeProlog},
			{ID: 1, Parent: 3, Module: 1, Kind: ScopeModule, Initial: true, Entries: []ScopeEntry{{Name: "Int", Declaration: 2}}},
			{ID: 2, Module: 2, Kind: ScopeModule, Initial: true},
		},
		Declarations: DeclarationTable{
			{ID: 1, Scope: 2, Name: "Int", Kind: DeclType, Exported: true, Origin: o},
			{ID: 2, Scope: 1, Name: "Int", Kind: DeclType, Origin: o},
		},
		Types:         TypeTable{{ID: 1, Name: "Int", Kind: TypeNominal, Declaration: 1, HomeModule: 2, Origin: o}},
		Aliases:       TypeAliasTable{{Declaration: 2, Target: 1, Origin: o}},
		ImportAliases: ImportAliasTable{{Scope: 3, LocalName: "Int", Module: 2, Declaration: 1, Source: ImportAliasSourceProlog, Origin: o}},
	}
	for _, tc := range []struct {
		name   string
		mutate func(*IndexedProgram)
	}{
		{"missing RHS", func(*IndexedProgram) {}},
		{"invalid target", func(p *IndexedProgram) { p.Aliases[0].Target = 99 }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			fixture := p
			fixture.Aliases = append(TypeAliasTable(nil), p.Aliases...)
			tc.mutate(&fixture)
			if id, ok := fixture.ResolveTypeName(1, "Int"); ok {
				t.Errorf("ordinary lookup fell through to type %d", id)
			}
			if id, ok := fixture.defaultLiteralType(1, CallArgument{Literal: LiteralInteger}); ok {
				t.Errorf("default lookup fell through to type %d", id)
			}
		})
	}
}
