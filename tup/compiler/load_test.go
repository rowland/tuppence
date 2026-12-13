package compiler

import (
	"github.com/rowland/tuppence/tup/ir"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func fixture(t *testing.T, files map[string]string) ir.CompilationTarget {
	t.Helper()
	dir := t.TempDir()
	for file, text := range files {
		p := filepath.Join(dir, file)
		if err := os.MkdirAll(filepath.Dir(p), 0755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(text+"\n"), 0644); err != nil {
			t.Fatal(err)
		}
	}
	return ir.CompilationTarget{OS: "linux", Architecture: "amd64", PrimaryPath: dir + "/app", ModuleRoots: ir.ModuleResolutionConfig{ProgramRoot: dir, SearchPaths: []string{dir + "/lib"}}}
}
func TestCoreBoolSyntax(t *testing.T) {
	src, err := os.ReadFile("../../lib/core-bool.tup")
	if err != nil {
		t.Fatal(err)
	}
	g, err := Load(fixture(t, map[string]string{"app.tup": string(src)}))
	if err != nil {
		t.Fatal(err)
	}
	if len(g.Modules[g.target.PrimaryPath].TopLevelItems) != 2 {
		t.Fatal("expected only Bool and true?")
	}
}

func TestLoad(t *testing.T) {
	target := fixture(t, map[string]string{
		"app.tup": `a = import("sub/a")`, "app.more--linux-amd64.tup": `(B) = import("b")`, "app--darwin.tup": "@", "apple.tup": "@",
		"sub/a.tup": `x = import("x")
y = import("common")`, "sub/x.tup": "", "x.tup": "@", "common.tup": "", "lib/common.tup": "@",
		"lib/b.tup": `c = import("/shared")
d = import("../common")`, "shared.tup": "@", "lib/shared.tup": ""})
	g, err := Load(target)
	if err != nil {
		t.Fatal(err)
	}
	d := target.ModuleRoots.ProgramRoot
	if !slices.Equal(g.Order, []string{d + "/lib/shared", d + "/common", d + "/lib/b", d + "/sub/x", d + "/sub/a", d + "/app"}) || len(g.Modules[target.PrimaryPath].Sources) != 2 || !slices.Equal(g.Dependencies[d+"/lib/b"], []string{d + "/lib/shared", d + "/common"}) {
		t.Fatal(g)
	}
}
func TestLoadErrors(t *testing.T) {
	for _, tc := range []struct{ app, b, want string }{{`a = import("app")`, "", "cycle"}, {`a = import("b")`, `x = import("app")`, "cycle"}, {`a = import("missing")`, "", "app.more.tup:1:"}, {`a = import("b")`, "@", "b.tup"}} {
		_, err := Load(fixture(t, map[string]string{"app.tup": "", "app.more.tup": tc.app, "b.tup": tc.b}))
		if err == nil || !strings.Contains(err.Error(), tc.want) {
			t.Errorf("want %s, got %v", tc.want, err)
		}
	}
}
