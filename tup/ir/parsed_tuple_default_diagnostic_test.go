package ir

import (
	"strings"
	"testing"

	"github.com/rowland/tuppence/tup/ast"
	"github.com/rowland/tuppence/tup/parse"
	"github.com/rowland/tuppence/tup/source"
)

func TestParsedTupleDefaultDiagnosticAndAtomicity(t *testing.T) {
	for _, tc := range []struct{ name, literal, origin, code string }{
		{"ordinary", "(1, 2)", "(1, 2)", "TYPE_DEFAULT_PENDING"},
		{"nested", "((1, 2), 3)", "((1, 2), 3)", "TYPE_DEFAULT_PENDING"},
		{"labeled", "(left: 1, right: 2)", "(left: 1, right: 2)", "TYPE_DEFAULT_PENDING"},
		{"empty", "()", "()", "TYPE_DEFAULT_PENDING"},
		{"numeric", "(0: 1, 1: 2)", "(0: 1, 1: 2)", "TYPE_DEFAULT_PENDING"},
		{"numeric nested trivia", "( 0: (1, 2), 1: 3, )", "( 0: (1, 2), 1: 3, )", "TYPE_DEFAULT_PENDING"},
		{"numeric nested numeric", "(0: (0: 1), 1: 2)", "(0: (0: 1), 1: 2)", "TYPE_DEFAULT_PENDING"},
		{"nested labeled", "(outer: (left: 1, right: 2), other: 3)", "(outer: (left: 1, right: 2), other: 3)", "TYPE_DEFAULT_PENDING"},
		{"boolean", "true", "true", "TYPE_DEFAULT_PENDING"},
		{"array", "[1, 2]", "[1, 2]", "TYPE_DEFAULT_PENDING"},
		{"scalar", "1", "1", "TYPE_DEFAULT_TYPE_NOT_FOUND"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			text := "Good = type()\nFoo = type(value: " + tc.literal + ")\n"
			src := source.NewSource([]byte(text), "main.tup")
			mod, err := parse.Module(src, ast.NewModule("main"))
			if err != nil {
				t.Fatal(err)
			}
			target := CompilationTarget{OS: "linux", Architecture: "amd64", PrimaryPath: "main"}
			before, invalid := BuildIndexedProgram([]string{"main.tup"}, target, PrologConfig{})
			if len(invalid) != 0 {
				t.Fatal(invalid)
			}
			p, _, invalid := BuildIndexedProgramWithParsedModulesReport([]string{"main.tup"}, target, PrologConfig{}, map[ModuleID]*ast.Module{1: mod}, map[FileID]*source.Source{1: src})
			var found []Diagnostic
			var extra []string
			for _, d := range p.Diagnostics {
				if d.Code == tc.code {
					found = append(found, d)
				} else {
					extra = append(extra, d.Code)
				}
			}
			wantExtra := 0
			if strings.HasPrefix(tc.name, "numeric") {
				wantExtra = 1
			}
			if tc.name == "numeric nested numeric" {
				wantExtra = 2
			}
			for _, code := range extra {
				if code != "NUMERIC_TUPLE_UNSUPPORTED" {
					t.Fatalf("unexpected diagnostic: %s", code)
				}
			}
			if len(invalid) != 0 || len(found) != 1 || len(extra) != wantExtra {
				t.Fatalf("invalid=%v diagnostics=%#v", invalid, p.Diagnostics)
			}
			if tc.name == "boolean" || tc.name == "array" {
				if found[0].Message != "field default expression lowering is not yet supported" {
					t.Fatalf("wrong message: %q", found[0].Message)
				}
			} else {
				span := found[0].Origin.Primary
				start := strings.LastIndex(text, tc.origin)
				if span.File != 1 || int(span.Start) != start || int(span.End) != start+len(tc.origin) {
					t.Fatalf("wrong origin: %#v, want %q at %d", span, tc.origin, start)
				}
			}
			p.Diagnostics = nil
			if p.Dump() != before.Dump() {
				t.Fatal("failed batch changed index")
			}
		})
	}
}
