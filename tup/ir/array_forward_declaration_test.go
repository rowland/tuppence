package ir

import (
	"strings"
	"testing"

	"github.com/rowland/tuppence/tup/ast"
	"github.com/rowland/tuppence/tup/parse"
	"github.com/rowland/tuppence/tup/source"
)

func TestArrayForwardDeclarationReplay(t *testing.T) {
	for _, op := range []string{"=", ":"} {
		for _, change := range []struct{ name, from, to string }{
			{"unchanged", "", ""},
			{"effect", "fn", "fx"},
			{"formal", "xs:", "ys:"},
			{"visibility", op, map[string]string{"=": ":", ":": "="}[op]},
		} {
			t.Run(op+"/"+change.name, func(t *testing.T) {
				decl := "push" + op + " fn(xs: []Byte, x: Byte) []Byte { put(xs, x) }"
				text := arrayForwardPrelude + decl
				src := source.NewSource([]byte(text), "main.tup")
				m, err := parse.Module(src, ast.NewModule("main"))
				if err != nil {
					t.Fatal(err)
				}
				if change.from != "" {
					copy(src.Contents[len(arrayForwardPrelude)+strings.Index(decl, change.from):], change.to)
				}
				p, d, invalid := BuildIndexedProgramWithParsedModulesReport([]string{"main.tup"}, CompilationTarget{OS: "linux", Architecture: "amd64", PrimaryPath: "main"}, PrologConfig{}, map[ModuleID]*ast.Module{1: m}, map[FileID]*source.Source{1: src})
				fn, _ := functionByName(p, "push")
				provider, found := functionByName(p, "put")
				if len(invalid) != 0 || len(d.Diagnostics) != 0 || fn.ArrayReturn == nil || !found {
					t.Fatal(d.Formatted, p.Dump())
				}
				var want FunctionID
				if change.from == "" {
					want = provider.ID
				}
				if got, ok := p.ArrayForward(fn.ID); got != want || ok != (want != 0) {
					t.Errorf("ArrayForward = %d, %t; want provider %d", got, ok, want)
				}
			})
		}
	}
}
