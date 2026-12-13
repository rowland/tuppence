package ir

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestFixtureOriginsRejectInvalidMetadataAndBounds(t *testing.T) {
	dir := t.TempDir()
	metadata := filepath.Join(dir, "expected-origins.json")
	if err := os.WriteFile(filepath.Join(dir, "lib.tup"), []byte("abc"), 0644); err != nil {
		t.Fatal(err)
	}
	p := IndexedProgram{Modules: ModuleTable{{ID: 1, Path: "lib"}}, Scopes: ScopeTable{{ID: 1, Module: 1}}, SourceFiles: SourceFileTable{{ID: 1, Path: "lib.tup"}}, Declarations: DeclarationTable{{ID: 7, Scope: 1, Name: "Thing", Origin: Origin{Primary: Span{File: 1, End: 3}}}}}
	if err := checkFixtureOrigins(dir, p, ""); err != nil {
		t.Fatalf("absent metadata: %v", err)
	}
	for _, text := range []string{"{", "[]", `[{"module":"lib","name":"Thing","path":"lib.tup","text":"abc","unknown":1}]`, `[{"module":"lib"}]`, `null`} {
		if err := os.WriteFile(metadata, []byte(text), 0644); err != nil {
			t.Fatal(err)
		}
		if err := checkFixtureOrigins(dir, p, ""); err == nil {
			t.Errorf("accepted invalid metadata %s", text)
		}
	}
	if err := os.WriteFile(metadata, []byte(`[{"module":"lib","name":"Thing","path":"lib.tup","text":"abc"}]`), 0644); err != nil {
		t.Fatal(err)
	}
	for _, span := range []Span{{File: 1, Start: 4, End: 3}, {File: 1, End: 4}, {File: 1, Start: 1, End: 3}} {
		p.Declarations[0].Origin.Primary = span
		if err := checkFixtureOrigins(dir, p, ""); err == nil || !strings.Contains(err.Error(), "invalid span") {
			t.Errorf("expected invalid span error for %+v, got %v", span, err)
		}
	}
}

func TestFixtureOriginsRejectDuplicateObjectKeys(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "lib.tup"), []byte("abc"), 0644); err != nil {
		t.Fatal(err)
	}
	program := IndexedProgram{Modules: ModuleTable{{ID: 1, Path: "lib"}}, Scopes: ScopeTable{{ID: 1, Module: 1}}, SourceFiles: SourceFileTable{{ID: 1, Path: "lib.tup"}}, Declarations: DeclarationTable{{ID: 7, Scope: 1, Name: "Thing", Origin: Origin{Primary: Span{File: 1, End: 3}}}}}
	dump := "declarations:\n  7 scope=1 declaration_origin_file=1 declaration_origin_path=\"lib.tup\" declaration_origin_start=0 declaration_origin_end=3 declaration_origin_derived_from=[]\nbindings:\n"
	for _, metadata := range []string{
		`[{"module":"wrong","module":"lib","name":"Thing","path":"lib.tup","text":"abc"}]`,
		`[{"module":"lib","name":"Thing","path":"wrong","pa\u0074h":"lib.tup","text":"abc"}]`,
	} {
		if err := os.WriteFile(filepath.Join(dir, "expected-origins.json"), []byte(metadata), 0644); err != nil {
			t.Fatal(err)
		}
		if err := checkFixtureOrigins(dir, program, dump); err == nil || !strings.Contains(err.Error(), "invalid origin metadata") {
			t.Errorf("duplicate keys accepted or wrong error: %s: %v", metadata, err)
		}
	}
}

func TestOriginMustAppearOnAssociatedDeclarationLine(t *testing.T) {
	dir := t.TempDir()
	for name, content := range map[string]string{"expected-origins.json": `[{"module":"lib","name":"Thing","path":"lib.tup","text":"abc"}]`, "lib.tup": "abc"} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(content), 0644); err != nil {
			t.Fatal(err)
		}
	}
	program := IndexedProgram{
		Modules:      ModuleTable{{ID: 1, Path: "lib"}},
		Scopes:       ScopeTable{{ID: 1, Module: 1}},
		SourceFiles:  SourceFileTable{{ID: 1, Path: "lib.tup"}},
		Declarations: DeclarationTable{{ID: 7, Scope: 1, Name: "Thing", Origin: Origin{Primary: Span{File: 1, End: 3}}}},
	}
	origin := `declaration_origin_file=1 declaration_origin_path="lib.tup" declaration_origin_start=0 declaration_origin_end=3`
	good := "declarations:\n  7 scope=1 " + origin + "\n  8 scope=1 other\nbindings:\n"
	if err := checkFixtureOrigins(dir, program, good); err != nil {
		t.Fatal(err)
	}
	prefixCollision := "declarations:\n  7 scope=1 " + origin + "0 declaration_origin_derived_from=[]\nbindings:\n"
	if err := checkFixtureOrigins(dir, program, prefixCollision); err == nil {
		t.Fatal("accepted declaration_origin_end=30 for end=3")
	}
	wrong := "declarations:\n  7 scope=1 wrong\n  8 scope=1 " + origin + "\nbindings:\n"
	if err := checkFixtureOrigins(dir, program, wrong); err == nil {
		t.Fatal("accepted origin attached to another declaration")
	}
}

func TestMultiFixtureDiscoversOriginMetadata(t *testing.T) {
	root := t.TempDir()
	for _, category := range []string{"success", "error"} {
		source := filepath.Join("testdata", "multi", category)
		err := filepath.WalkDir(source, func(path string, entry os.DirEntry, err error) error {
			if err != nil {
				return err
			}
			rel, err := filepath.Rel(source, path)
			if err != nil {
				return err
			}
			// Rename the fixture to demonstrate that discovery is independent of its name.
			rel = strings.Replace(rel, "split_provider", "renamed_provider", 1)
			dest := filepath.Join(root, "testdata", "multi", category, rel)
			if entry.IsDir() {
				return os.MkdirAll(dest, 0755)
			}
			data, err := os.ReadFile(path)
			if err != nil {
				return err
			}
			return os.WriteFile(dest, data, 0644)
		})
		if err != nil {
			t.Fatal(err)
		}
	}
	dir := filepath.Join(root, "testdata", "multi", "success", "renamed_provider")
	if err := os.WriteFile(filepath.Join(dir, "expected-origins.json"), []byte(`[{"module":"lib","name":"Row","path":"lib.extra.tup","text":"wrong source"}]`), 0644); err != nil {
		t.Fatal(err)
	}
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command(exe, "-test.run=^TestIRMultiFixtures$/^success$/^renamed_provider$", "-test.v")
	cmd.Dir = root
	out, err := cmd.CombinedOutput()
	if err == nil || !strings.Contains(string(out), "origin") {
		t.Fatalf("invalid metadata should fail origin assertion, err=%v output=%s", err, out)
	}
}
