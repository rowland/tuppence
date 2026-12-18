package ir

import (
	"reflect"
	"testing"
)

func TestIndependentNominalBoundaries(t *testing.T) {
	base, bad := BuildIndexedProgram([]string{"app.tup", "lib-a.tup", "lib-b.tup", "other.tup", "empty.tup"}, CompilationTarget{OS: "linux", Architecture: "amd64", PrimaryPath: "app"}, PrologConfig{})
	if len(bad) != 0 || len(base.Modules) != 4 || !base.Valid() {
		t.Fatal(bad, base.Dump())
	}
	batches := map[ModuleID]CollectedTypeDeclarations{}
	oracle := base
	for _, m := range base.Modules {
		var b CollectedTypeDeclarations
		if m.Name != "empty" {
			id := DeclID(100 + m.ID)
			origin := m.Origin
			origin.Primary.File = m.Files[len(m.Files)-1]
			b.Declarations = DeclarationTable{{ID: id, Scope: ScopeID(m.ID), Name: "Word", Kind: DeclType, Origin: origin, Exported: true}}
			b.Entries = []ScopeEntry{{Name: "Word", Declaration: id}}
			b.Types = TypeTable{{ID: TypeID(id), Declaration: id, Name: "Word", HomeModule: m.ID, Kind: TypeNominal, Origin: origin}}
		}
		batches[m.ID] = b
		fast := base
		if !oracle.installParsedModuleTypes(m.ID, b, nil) || !oracle.Valid() || !fast.installIndependentNominals(batches) || !reflect.DeepEqual(fast, oracle) {
			t.Fatalf("prefix ending at %s differs\n%#v\n%#v", m.Name, fast, oracle)
		}
	}
	// A late foreign origin must fail without touching even spare capacity.
	last := base.Modules[len(base.Modules)-1]
	b := batches[last.ID]
	b.Types[0].Origin = base.Modules[0].Origin
	ds := make(DeclarationTable, 8)
	ts := make(TypeTable, 8)
	es := make([]ScopeEntry, 8)
	base.Declarations = ds[:0]
	base.Types = ts[:0]
	base.Scopes[1].Entries = es[:0]
	if base.installIndependentNominals(batches) || !reflect.DeepEqual(ds, make(DeclarationTable, 8)) || !reflect.DeepEqual(ts, make(TypeTable, 8)) || !reflect.DeepEqual(es, make([]ScopeEntry, 8)) || len(base.Scopes[1].Entries) != 0 {
		t.Fatal("leaked rejected transaction")
	}
	for _, m := range base.Modules {
		if ok := base.installParsedModuleTypes(m.ID, batches[m.ID], nil); ok == (m.ID == last.ID) || !base.Valid() {
			t.Fatal("full validation disagreement", m)
		}
	}
}
