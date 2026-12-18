package ir

import "testing"

func TestArrayDiscoveryBuckets(t *testing.T) {
	p := IndexedProgram{
		Scopes:       ScopeTable{{ID: 1, Module: 1}, {ID: 2, Module: 1, Parent: 1}},
		Declarations: DeclarationTable{{ID: 7, Scope: 1, Name: "take", Kind: DeclFunction}, {ID: 8, Scope: 2, Name: "take", Kind: DeclFunction}},
		Types:        TypeTable{{ID: 11, Kind: TypeGenericParameter, Declaration: 7}, {ID: 12, Kind: TypeArray, Element: 11}, {ID: 13, Kind: TypeArray, Element: 14}, {ID: 15, Kind: TypeArray, Element: 16}},
		Functions:    FunctionTable{{ID: 21, Declaration: 7, Generic: true, Parameters: []FunctionParameter{{Type: 12}}}, {ID: 22, Declaration: 8, Parameters: []FunctionParameter{{Type: 13}}}},
	}
	c := CallExpr{Scope: 2, Name: "take", Arguments: []CallArgument{{Type: 15}}}
	q := p.Query().program
	for _, v := range []IndexedProgram{p, q} {
		if !v.visibleArrayGeneric(c) || v.arrayShapeMismatch(c) == nil {
			t.Fatal("lost outer generic or inner mismatch")
		}
	}
	// A missing element in the identity index must not trigger a table scan.
	withoutElement := p.Query().program
	delete(withoutElement.index.types, 11)
	if withoutElement.visibleArrayGeneric(c) {
		t.Error("binder probe bypassed element identity index")
	}
	delete(q.index.direct, scopedFunctionName{1, "take"})
	if q.visibleArrayGeneric(c) {
		t.Error("generic probe bypassed bucket")
	}
	delete(q.index.direct, scopedFunctionName{2, "take"})
	if q.arrayShapeMismatch(c) != nil {
		t.Error("shape probe bypassed bucket")
	}
}

func TestOperationDiscoveryBuckets(t *testing.T) {
	p := IndexedProgram{
		Scopes:       ScopeTable{{ID: 1, Module: 1, Kind: ScopeModule}, {ID: 2, Module: 1, Parent: 1}},
		Types:        TypeTable{{ID: 100, Name: "Number", Kind: TypeNominal, Declaration: 100, HomeModule: 1, Origin: testOrigin()}},
		Declarations: DeclarationTable{{ID: 7, Scope: 1, Name: "op", Kind: DeclFunction}, {ID: 8, Scope: 2, Name: "op", Kind: DeclFunction}},
		Functions:    FunctionTable{{ID: 31, Declaration: 7, Parameters: []FunctionParameter{{Type: 100}}, Result: 100}, {ID: 32, Declaration: 8, Parameters: []FunctionParameter{{Type: 100}}, Result: 100}},
	}
	check := func(v IndexedProgram, ufcs bool, want FunctionID) {
		t.Helper()
		id, code, _ := v.checkDirectOperation(Function{}, OperationRequirement{Name: "op", Parameters: []TypeID{100}, Result: 100, UFCS: ufcs}, 2, genericArgumentMatch{}, 0)
		if id != want || code != "" {
			t.Fatalf("ufcs=%v: got %d %s want %d", ufcs, id, code, want)
		}
	}
	q := p.Query().program
	for _, v := range []IndexedProgram{p, q} {
		check(v, false, 32)
		check(v, true, 31)
	}
	delete(q.index.direct, scopedFunctionName{2, "op"})
	check(q, false, 31)
}
