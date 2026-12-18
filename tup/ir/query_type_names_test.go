package ir

import (
	"reflect"
	"testing"
)

func TestQueryTypeNameBuckets(t *testing.T) {
	p := IndexedProgram{
		Scopes:        ScopeTable{{ID: 7, Module: 4, Kind: ScopeModule, Initial: true, Entries: []ScopeEntry{{Name: "T", Declaration: 8}, {Name: "U"}, {Name: "T", Declaration: 2}}}, {ID: 7, Entries: []ScopeEntry{{Name: "T"}}}},
		Modules:       ModuleTable{{ID: 4, Imports: []ImportBinding{{LocalName: "T", ID: 8}, {LocalName: "U"}, {LocalName: "T", ID: 2}}}, {ID: 4, Imports: []ImportBinding{{LocalName: "T"}}}},
		ImportAliases: []ImportAlias{{Scope: 7, LocalName: "T", Declaration: 9}, {Scope: 8, LocalName: "T"}, {Scope: 7, LocalName: "U"}, {Scope: 7, LocalName: "T", Declaration: 3}},
	}
	s, m := p.Scopes[0], p.Modules[0]
	for _, b := range []IndexedProgram{p, p.Query().program} {
		entries, aliases, imports := []ScopeEntry(s.Entries), []ImportAlias(p.ImportAliases), []ImportBinding(m.Imports)
		if b.index != nil {
			entries = []ScopeEntry{entries[0], entries[2]}
			aliases = []ImportAlias{aliases[0], aliases[3]}
			imports = []ImportBinding{imports[0], imports[2]}
			if len(b.namedEntries(s, "miss"))+len(b.namedAliases(s.ID, "miss"))+len(b.namedImports(m, "miss")) != 0 {
				t.Fatal("miss scanned unrelated bindings")
			}
		}
		if !reflect.DeepEqual(b.namedEntries(s, "T"), entries) || !reflect.DeepEqual(b.namedAliases(s.ID, "T"), aliases) || !reflect.DeepEqual(b.namedImports(m, "T"), imports) {
			t.Fatal("lost binding order or scope isolation")
		}
		if n, e, a := b.lexicalNameBindings(s, "T"); n != 6 || e.Declaration != 2 || a.Declaration != 3 {
			t.Fatalf("bindings: %d %v %v", n, e, a)
		}
	}
}

func TestQueryTypeNameDiscovery(t *testing.T) {
	p := IndexedProgram{
		Scopes: ScopeTable{{ID: 4, Module: 1, Kind: ScopeBlock, Parent: 2}, {ID: 2, Module: 1, Initial: true, Kind: ScopeModule}, {ID: 9, Module: 3, Kind: ScopeModule, Initial: true}},
		Declarations: DeclarationTable{
			{ID: 5, Scope: 9, Kind: DeclType, Name: "T"}, {ID: 6, Scope: 2, Kind: DeclType, Name: "T"},
			{ID: 7, Scope: 9, Kind: DeclType, Name: "T"}, {ID: 8, Scope: 2, Kind: DeclType, Name: "$tuple"},
		},
		Types: TypeTable{
			{ID: 93, Declaration: 5, Kind: TypeNominal, Name: "T"}, {ID: 4, Declaration: 7, Kind: TypeNominal, Name: "T"},
			{ID: 10, Declaration: 6, Kind: TypeNominal, Name: "T"}, {ID: 8, Kind: TypeTuple},
		},
		ImportAliases: []ImportAlias{{Scope: 2, LocalName: "Other", Declaration: 5}, {Scope: 2, LocalName: "Again", Declaration: 5}},
	}
	check := func(scope ScopeID, name string, want ...TypeID) {
		t.Helper()
		for _, v := range []IndexedProgram{p, p.Query().program} {
			if got := v.FindTypeCandidates(scope, name); !reflect.DeepEqual(got, want) {
				t.Fatalf("indexed=%v %s: %v, want %v", v.index != nil, name, got, want)
			}
		}
	}
	check(4, "missing")
	check(4, "T", 93, 10)
	check(4, "$tuple", 8)
	p.Scopes[0].Function = 1
	p.Declarations = append(p.Declarations, Declaration{ID: 12, Scope: 2, Kind: DeclFunction})
	p.Functions = FunctionTable{{ID: 1, Declaration: 12, Parameters: []FunctionParameter{{Name: "T"}}}}
	check(4, "T", 93) // Parameter blocks the same-module type only.
	p.Scopes[0].Function = 0
	p.ImportAliases[0].Scope = 4
	check(4, "T", 93)
	p.Scopes[0].Entries = []ScopeEntry{{Name: "T", Declaration: 100}}
	check(4, "T")
	p.Scopes[1].Parent = 4
	check(4, "$tuple")
	p.Scopes = nil
	check(2, "T", 10)
}

func TestQueryLocalTypeAlias(t *testing.T) {
	p := IndexedProgram{
		Scopes:       ScopeTable{{ID: 1, Kind: ScopeBlock, Parent: 2}, {ID: 2, Kind: ScopeFunction, Entries: []ScopeEntry{{Name: "T", Declaration: 4}, {Name: "T", Declaration: 9}}}},
		Declarations: DeclarationTable{{ID: 4, Kind: DeclFunction}, {ID: 9, Kind: DeclType}},
		Aliases:      TypeAliasTable{{Declaration: 9, Target: 7}, {Declaration: 9, Target: 3}},
	}
	for _, v := range []IndexedProgram{p, p.Query().program} {
		if a, ok := v.findFunctionScopedTypeAlias(1, "T"); !ok || a.Target != 7 {
			t.Fatalf("local alias: %+v, %v", a, ok)
		}
		if got := v.FindTypeCandidates(1, "T"); got != nil {
			t.Fatalf("mixed bindings: %v", got)
		}
	}
}
