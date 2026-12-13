package ir

import (
	"github.com/rowland/tuppence/tup/ast"
	"github.com/rowland/tuppence/tup/parse"
	"github.com/rowland/tuppence/tup/source"
	"slices"
	"testing"
)

func TestDiscovery(t *testing.T) {
	src := source.NewSource([]byte(`# import("ignored")
a = import("one")
(B) = import("two")
C = import("three").Thing
f = fn() _ { import("four") }
text = "import(\"five\")"
`), "app.tup")
	mod, err := parse.Module(src, ast.NewModule("app"))
	if err != nil {
		t.Fatal(err)
	}
	var paths []string
	for _, lit := range ImportPaths(mod) {
		paths = append(paths, lit.StringValue)
	}
	if !slices.Equal(paths, []string{"one", "two", "three", "four"}) {
		t.Fatal(paths)
	}
	roots := ModuleResolutionConfig{ProgramRoot: "/p", SearchPaths: []string{"/lib"}}
	if got := roots.Candidates("/p/sub/app", "x"); !slices.Equal(got, []string{"/p/sub/x", "/p/x", "/lib/x"}) {
		t.Fatal(got)
	}
}
