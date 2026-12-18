package ir

import (
	"reflect"
	"slices"
	"testing"
)

func TestQueryIdentity(t *testing.T) {
	const high = 1<<31 + 1
	p := IndexedProgram{Declarations: DeclarationTable{{ID: high, Name: "first"}, {ID: 3}, {ID: high, Name: "last"}}, Functions: FunctionTable{{ID: high, Declaration: 3}}, Calls: CallTable{{ID: high}}, Types: TypeTable{{ID: high}}, Modules: ModuleTable{{ID: high}}, Scopes: ScopeTable{{ID: high}}}
	q := p.Query().program
	d, ok := q.findDeclaration(high)
	if !ok || d.Name != "first" || p.Valid() {
		t.Fatal(d)
	}
	if _, ok := q.findDeclaration(0); ok {
		t.Fatal("zero")
	}
	if _, ok := q.findDeclaration(2); ok {
		t.Fatal("gap")
	}
	fn, _ := q.functionByDeclaration(3)
	f, _ := q.findFunction(high)
	c, _ := q.findCall(high)
	m, _ := q.findModule(high)
	s, _ := q.findScope(high)
	v, _ := q.findType(high)
	if fn.ID != high || f.ID != high || c.ID != high || m.ID != high || s.ID != high || v.ID != high {
		t.Fatal("lost sparse identity")
	}
}

// Keep the raw slice resolver as a control, including failures and ordering.
func compareLookup(t *testing.T, slow IndexedProgram) {
	t.Helper()
	compareStorage(t, slow)
	slow.Declarations = slices.Clone(slow.Declarations)
	slices.Reverse(slow.Declarations)
	// Export completeness depends on declaration order. Both paths must
	// see the same permutation, even when it invalidates an alias.
	compareStorage(t, slow)
}

func compareStorage(t *testing.T, slow IndexedProgram) {
	t.Helper()
	fast := slow.Query().program
	for _, c := range slow.Calls {
		want, got := slow.FindCallCandidatesWithResolution(c), fast.FindCallCandidatesWithResolution(c)
		ids := slow.FindCallCandidates(c)
		if !reflect.DeepEqual(ids, fast.FindCallCandidates(c)) || !reflect.DeepEqual(want, got) {
			t.Fatalf("call %+v: want %+v got %+v", c, want, got)
		}
		for _, id := range ids {
			a, ok := slow.ResolveCallPlan(want.Call, id)
			b, found := fast.ResolveCallPlan(got.Call, id)
			if ok != found || !reflect.DeepEqual(a, b) {
				t.Fatalf("call %+v candidate %v: %v %+v vs %v %+v", c, id, ok, a, found, b)
			}
		}
	}
}
