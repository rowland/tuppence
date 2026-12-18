package ir

import (
	"slices"
	"testing"
)

func checkRoutes(t *testing.T, p IndexedProgram, c CallExpr, want ...functionRoute) {
	t.Helper()
	p.Calls = CallTable{c}
	compareLookup(t, p)
	for _, v := range []IndexedProgram{p, p.Query().program} {
		var got []functionRoute
		for i, d := range v.visibleFunctions(c) {
			got = append(got, functionRoute{i, d})
		}
		if !slices.Equal(got, want) {
			t.Fatalf("indexed=%t routes %v want %v", v.index != nil, got, want)
		}
	}
}

func TestProbeDiscovery(t *testing.T) {
	p := IndexedProgram{Functions: FunctionTable{{ID: 1, Declaration: 1}, {ID: 2, Declaration: 2, Parameters: []FunctionParameter{{Rest: true}}}}, Declarations: DeclarationTable{{ID: 1, Name: "cb", Scope: 1}, {ID: 2, Name: "pack", Scope: 1}}}
	q := p.Query().program
	c := CallExpr{Scope: 1, Name: "pack"}
	if !q.visibleRest(c) || q.callbackFunction(1, "cb", &CallableSignature{}) != 1 {
		t.Fatal("missing candidates")
	}
	clear(q.index.direct)
	if q.visibleRest(c) || q.callbackFunction(1, "cb", &CallableSignature{}) != 0 {
		t.Fatal("probe rescanned functions")
	}
}

func TestOwnedRoutes(t *testing.T) {
	p := IndexedProgram{Scopes: ScopeTable{{ID: 1, Module: 1, Initial: true, Kind: ScopeModule}},
		Types:        TypeTable{{ID: 8, Kind: TypeNominal, Name: "T", Declaration: 5}, {ID: 9, Kind: TypeTuple, Application: &TupleApplication{Base: 8}, DefaultConstructor: 12}, {ID: 6, Kind: TypeTuple, DefaultConstructor: 12}},
		Declarations: DeclarationTable{{ID: 5, Scope: 1, Name: "T", Kind: DeclType}, {ID: 6, Scope: 1, Name: "$tuple", Kind: DeclType}}}
	for i, owner := range []DeclID{5, 7, 6, 0, 5} {
		id := DeclID(10 + i)
		p.Declarations = append(p.Declarations, Declaration{ID: id, Scope: 1, Name: "new", OwnerType: owner, Kind: DeclFunction})
		p.Functions = append(p.Functions, Function{ID: FunctionID(90 - i), Declaration: id})
	}
	c := CallExpr{Scope: 1, Name: "T"}
	checkRoutes(t, p, c, functionRoute{0, 0}, functionRoute{4, 0})
	c.Qualifier, c.Name = "T", "new"
	checkRoutes(t, p, c, functionRoute{0, 0}, functionRoute{4, 0})
	c.Qualifier = "$tuple"
	checkRoutes(t, p, c, functionRoute{2, 0})
	c.Qualifier = ""
	checkRoutes(t, p, c, functionRoute{3, 0})
	c.Name, c.Constructed = "T", 9
	checkRoutes(t, p, c, functionRoute{2, 0})
	q := p.Query().program
	delete(q.index.byDeclaration, 12)
	for range q.visibleFunctions(c) {
		t.Fatal("rescanned constructed default")
	}
}

func TestQualifiedRoutes(t *testing.T) {
	p := IndexedProgram{
		Modules: ModuleTable{{ID: 1, Imports: []ImportBinding{{LocalName: "lib", Target: 2}}}},
		Scopes:  ScopeTable{{ID: 1, Module: 1}, {ID: 2, Module: 2}, {ID: 3, Module: 3}},
	}
	for _, s := range []ScopeID{1, 2, 2, 3, 2} {
		id := DeclID(len(p.Functions) + 1)
		p.Declarations = append(p.Declarations, Declaration{ID: id, Scope: s, Name: "f", Kind: DeclFunction, Exported: id != 3})
		p.Functions = append(p.Functions, Function{ID: 9 - FunctionID(id), Declaration: id})
	}
	c := CallExpr{Scope: 1, Qualifier: "lib", Name: "f"}
	checkRoutes(t, p, c, functionRoute{1, 0}, functionRoute{4, 0})
	q := p.Query().program
	delete(q.index.imports, moduleSpelling{1, "lib"})
	for range q.visibleFunctions(c) {
		t.Fatal("rescanned qualified imports")
	}
	p.Modules[0].Imports = append(p.Modules[0].Imports, ImportBinding{LocalName: "lib", Target: 3})
	checkRoutes(t, p, c)
}

func TestLexicalRoutes(t *testing.T) {
	for _, depth := range []int{1, 4, 32} {
		for _, peers := range []int{1, 8, 64} {
			p := IndexedProgram{Scopes: ScopeTable{{ID: 1, Module: 1}, {ID: 2, Module: 2}}}
			current := ScopeID(1)
			for i := range depth {
				id := ScopeID(3 + i)
				p.Scopes = append(p.Scopes, Scope{ID: id, Parent: current, Module: 1})
				current = id
			}
			add := func(s ScopeID, typ TypeID) {
				id := DeclID(len(p.Functions) + 1)
				p.Declarations = append(p.Declarations, Declaration{ID: id, Scope: s, Name: "f", Kind: DeclFunction})
				p.Functions = append(p.Functions, Function{ID: 1000 - FunctionID(id), Declaration: id, Parameters: []FunctionParameter{{Type: typ}}})
			}
			var want []functionRoute
			for range peers {
				want = append(want, functionRoute{len(p.Functions), depth})
				add(1, 1)
				add(2, 1)
			}
			want = append(want, functionRoute{len(p.Functions), 0})
			add(current, 2)
			c := CallExpr{Scope: current, Name: "f", Arguments: []CallArgument{{Type: 1}}}
			checkRoutes(t, p, c, want...)
			result := p.Query().FindCallCandidatesWithResolution(c)
			if len(result.Functions) != peers || (result.OverloadAmbiguity != nil) != (peers > 1) {
				t.Fatal(result)
			}
			last := len(p.Scopes) - 1
			p.Scopes[last].Function = 1234
			p.Declarations = append(p.Declarations, Declaration{ID: 1234, Scope: p.Scopes[last].Parent, Kind: DeclFunction, Name: "outer"})
			p.Functions = append(p.Functions, Function{ID: 1234, Declaration: 1234, Parameters: []FunctionParameter{{Name: "f"}}})
			checkRoutes(t, p, c, want[len(want)-1])
			p.Scopes[last].Function = 0
			p.Scopes[last].Parent = current
			checkRoutes(t, p, c, want[len(want)-1])
			c.Arguments[0].Type = 2
			checkRoutes(t, p, c, want[len(want)-1])
			c.Arguments[0].Type = 1
			if got := p.Query().FindCallCandidates(c); len(got) != 0 {
				t.Fatal(got)
			}
		}
	}
}
