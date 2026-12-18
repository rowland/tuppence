package ir

import "testing"

func TestAnonymousInstallationOrder(t *testing.T) {
	p := IndexedProgram{
		Scopes:       ScopeTable{{ID: 9, Kind: ScopeModule, Initial: true}, {ID: 3, Kind: ScopeModule, Initial: true}},
		Declarations: DeclarationTable{{ID: 1, Scope: 3}, {ID: 2, Scope: 9}},
		Functions:    FunctionTable{{ID: 4, Declaration: 1, Result: 90}, {ID: 7, Declaration: 2, Result: 90, BodyTuple: &TupleBody{Nested: []*TupleBody{{}}}}},
		Types:        TypeTable{{ID: 80, Kind: TypeTuple, Elements: []TypeID{10}, ElementDefaults: []DefaultID{5}}, {ID: 90, Kind: TypeTuple, Elements: []TypeID{80}}},
	}
	p.installAnonymousFunctionResultConstructors(8, map[TypeID]bool{90: true}, map[DeclID]int{})
	if len(p.Functions) != 2 {
		t.Fatal("missing scope installed constructor")
	}
	p.installAnonymousResultConstructorsAndAttachBodies()
	if len(p.Functions) != 4 || len(p.Scopes[0].Entries) != 2 || len(p.Scopes[1].Entries) != 0 ||
		p.Types[0].DefaultConstructor != 3 || p.Types[1].DefaultConstructor != 4 ||
		p.Functions[2].ID != 8 || p.Functions[3].ID != 9 || p.Functions[1].BodyConstructor != 9 ||
		p.Functions[2].Parameters[0].Default != 5 {
		t.Fatalf("unexpected constructor order: %+v", p)
	}
}
