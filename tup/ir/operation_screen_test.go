package ir

import "testing"

func TestOperationProviderScreen(t *testing.T) {
	p := IndexedProgram{Scopes: ScopeTable{{ID: 1, Module: 1, Kind: ScopeModule}}}
	for i := 1; i <= 128; i++ {
		name := "other"
		if i == 128 {
			name = "hit"
		}
		p.Declarations = append(p.Declarations, Declaration{ID: DeclID(i), Name: name, Scope: 1, Kind: DeclFunction})
		p.Functions = append(p.Functions, Function{ID: FunctionID(i), Declaration: DeclID(i)})
	}
	call := CallExpr{Scope: 1, Name: "hit"}
	for _, view := range []IndexedProgram{p, p.Query().program} {
		allocs := testing.AllocsPerRun(3, func() {
			count := 0
			for pos, dist := range view.operationProviders(call, 1) {
				if pos != 127 || dist != -1 {
					t.Fatal(pos, dist)
				}
				count++
			}
			if count != 1 {
				t.Fatal(count)
			}
		})
		if allocs > 32 {
			t.Errorf("indexed=%v: %.0f allocations for one home provider; unrelated spellings must not walk visibility", view.index != nil, allocs)
		}
	}
}
