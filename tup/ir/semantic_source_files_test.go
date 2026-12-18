package ir

import "testing"

func TestFreshFileOwnership(t *testing.T) {
	a, b := testOrigin(), testOrigin()
	b.Primary.File = 77
	p := IndexedProgram{Modules: ModuleTable{{ID: 20, Name: "a", Files: []FileID{1}, Origin: a}, {ID: 7, Name: "b", Files: []FileID{77}, Origin: b}}, SourceFiles: SourceFileTable{{ID: 77, Path: "b.tup", Module: ModuleFileName{ModuleName: "b"}}, {ID: 1, Path: "a.tup", Module: ModuleFileName{ModuleName: "a"}}}, Scopes: ScopeTable{{ID: 4, Kind: ScopeModule, Module: 7, Origin: b}}}
	if !p.Valid() {
		t.Fatal("sparse reordered files")
	}
	prior := p.Query().program
	for _, id := range []FileID{1, 99} {
		p.SourceFiles[0].ID = id
		if prior.Valid() {
			t.Fatal("stale source membership", id)
		}
	}
	p.SourceFiles[0].ID = 77
	p.Scopes[0].Origin = a
	if prior.Valid() {
		t.Fatal("foreign scope origin")
	}
	p.Scopes[0].Origin = b
	p.SourceFiles = nil
	if !p.Valid() {
		t.Fatal("legacy module-only inventory")
	}
	p.Modules[0].Files = append(p.Modules[0].Files, 77)
	if p.Valid() {
		t.Fatal("shared file")
	}
}

func TestIndexedProgramValidatesModuleSourceFileMembership(t *testing.T) {
	program := IndexedProgram{
		Modules:     ModuleTable{{ID: ModuleID(1), Name: "math", Files: []FileID{FileID(1)}, Origin: testOrigin()}},
		SourceFiles: SourceFileTable{{ID: FileID(1), Path: "math.tup", Module: ModuleFileName{ModuleName: "math"}}},
	}
	if !program.Valid() {
		t.Fatal("module owning a matching indexed source file must be valid")
	}
	program.SourceFiles[0].Module.ModuleName = "other"
	if program.Valid() {
		t.Fatal("module owning a source file from another module must be invalid")
	}
}
