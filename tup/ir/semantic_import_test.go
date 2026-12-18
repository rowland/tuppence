package ir

import "testing"

func TestIndexedProgramRejectsDanglingModuleImports(t *testing.T) {
	program := IndexedProgram{
		Modules: ModuleTable{
			{ID: ModuleID(1), Name: "main", Files: []FileID{FileID(1)}, Imports: []ImportBinding{{LocalName: "io", Path: "io", Target: ModuleID(9), Origin: testOrigin()}}, Origin: testOrigin()},
		},
	}
	if program.Valid() {
		t.Fatal("import referring to an absent module must be invalid")
	}
}

func TestIndexedProgramRejectsImportNameCollision(t *testing.T) {
	second := testOrigin()
	second.Primary.File = 2
	third := testOrigin()
	third.Primary.File = 3
	program := IndexedProgram{
		Modules: ModuleTable{
			{ID: 1, Name: "main", Path: "src/main", Files: []FileID{1}, Imports: []ImportBinding{{LocalName: "lib", Path: "io", Target: 2, Origin: testOrigin()}}, Origin: testOrigin()},
			{ID: 2, Name: "io", Path: "src/io", Files: []FileID{2}, Origin: second},
			{ID: 3, Name: "io", Files: []FileID{3}, Origin: third},
		},
		Declarations: DeclarationTable{{ID: DeclID(1), Scope: ScopeID(1), Name: "io", Kind: DeclValue, Origin: testOrigin()}},
	}
	program.Scopes = BuildInitialScopes(program.Modules)
	program.Scopes[1].Entries = []ScopeEntry{{Name: "io", Declaration: 1}}
	prior := program.Query().program
	if !prior.Valid() {
		t.Fatal("valid import rejected")
	}
	program.Modules[1].Path = "other/io"
	if prior.Valid() {
		t.Fatal("stale import path")
	}
	program.Modules[0].Imports[0].Target = 3
	if !prior.Valid() {
		t.Fatal("fallback path rejected")
	}
	program.Modules[0].Imports[0].LocalName = "io"
	if prior.Valid() {
		t.Fatal("import colliding with a module declaration must be invalid")
	}
}
