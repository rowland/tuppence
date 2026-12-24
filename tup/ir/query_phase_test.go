package ir

import "testing"

func TestBodyTypeGrowth(t *testing.T) {
	base := IndexedProgram{Scopes: ScopeTable{{ID: 1}}, Types: TypeTable{{ID: 5}}}.Query().program
	trial := base.constructorProbe()
	v := Type{ID: 70000, Kind: TypeTuple, Elements: []TypeID{5}}
	trial.Types = append(trial.Types, v)
	if _, ok := trial.findType(v.ID); !ok {
		t.Fatal("trial type not visible")
	}
	trial.addTupleConstructor(&trial.Types[1], 7, 1, 0, 1, 1)
	if _, ok := base.findType(v.ID); ok || len(base.Scopes[0].Entries) != 0 {
		t.Fatal("trial leaked")
	}
	base.publishProbe(trial)
	if got, ok := base.findType(v.ID); !ok || got.DefaultConstructor != 1 || base.index.types[v.ID] != 1 {
		t.Fatal(got)
	}
	if f, ok := base.functionByDeclaration(1); !ok || f.Result != v.ID {
		t.Fatal(f)
	}
}
