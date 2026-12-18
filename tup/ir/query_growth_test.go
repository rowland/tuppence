package ir

import (
	"sync"
	"testing"
)

func TestQueryConstructorGrowth(t *testing.T) {
	p := IndexedProgram{Scopes: ScopeTable{{ID: 1, Module: 1, Kind: ScopeModule, Initial: true}}, Declarations: DeclarationTable{{ID: 80, Kind: DeclType, Scope: 1, Name: "A", Origin: testOrigin()}, {ID: 3, Kind: DeclType, Scope: 1, Name: "B", Origin: testOrigin()}}, Types: TypeTable{{ID: 7, Kind: TypeNominal, Declaration: 80, Representation: StorageI8, Name: "A", HomeModule: 1, Origin: testOrigin()}, {ID: 8, Kind: TypeNominal, Declaration: 3, Representation: StorageI16, Name: "B", HomeModule: 1, Origin: testOrigin()}}}
	base := p.Query().program
	left, right := base.constructorProbe(), base.constructorProbe()
	if left.index == nil || &left.Scopes[0] != &base.Scopes[0] {
		t.Fatal("probe discarded index or cloned scopes")
	}
	left.ensureStorageConstructor(7)
	right.ensureStorageConstructor(8)
	for _, tc := range []struct {
		p    IndexedProgram
		name string
		want int
	}{{left, "A", 1}, {left, "B", 0}, {right, "A", 0}, {right, "B", 1}, {base, "A", 0}, {base, "B", 0}} {
		n := 0
		for range tc.p.visibleFunctions(CallExpr{Scope: 1, Name: tc.name}) {
			n++
		}
		if n != tc.want {
			t.Fatalf("%s got %d want %d", tc.name, n, tc.want)
		}
	}
	child := left.constructorProbe()
	child.ensureStorageConstructor(8)
	if len(child.delta.rows) != 2 || len(left.delta.rows) != 1 || len(base.Scopes[0].Entries) != 0 {
		t.Fatal("nested probe leaked")
	}
	left.publishProbe(child)
	base.publishProbe(left)
	base.ensureStorageConstructor(7)
	if len(base.Functions) != 2 || base.Functions[0].Result != 7 || len(base.Scopes[0].Entries) != 2 || base.delta != nil {
		t.Fatal("incorrect publication")
	}
	base.ensureStorageConstructor(8)
	if f, ok := base.functionByDeclaration(82); !ok || f.ID != 2 || f.Result != 8 {
		t.Fatal(f)
	}
	raw := base
	raw.index = nil
	for pos, name := range []string{"A", "B"} {
		c := CallExpr{Scope: 1, Name: name}
		checkRoutes(t, raw, c, functionRoute{pos, 0})
		var got []int
		for i := range base.visibleFunctions(c) {
			got = append(got, i)
		}
		if len(got) != 1 || got[0] != pos {
			t.Fatal(name, got)
		}
	}
}

func TestParallelQuery(t *testing.T) {
	p, a := aliasQueryFixture(t)
	q := p.Query()
	c := CallExpr{Scope: a.Scope, Name: a.LocalName}
	var wg sync.WaitGroup
	for range 8 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for range 50 {
				r := q.FindCallCandidatesWithResolution(c)
				if len(r.Functions) != 1 || r.Functions[0] != p.Functions[0].ID {
					t.Error(r)
					return
				}
			}
		}()
	}
	wg.Wait()
}
