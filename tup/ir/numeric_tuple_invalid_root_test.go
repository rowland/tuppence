package ir

import (
	"reflect"
	"testing"

	"github.com/rowland/tuppence/tup/ast"
	"github.com/rowland/tuppence/tup/parse"
	"github.com/rowland/tuppence/tup/source"
)

func TestCompileParsedFunctionsInvalidRootReportsNumericPreflight(t *testing.T) {
	for _, tc := range []struct {
		name        string
		scopes      []Scope
		text        string
		wantNumeric bool
		typedNil    bool
	}{
		{"missing", nil, "x = (0: 1)\ny = (0: 3)\n", true, false},
		{"wrong module", []Scope{{ID: 999, Module: 2}}, "x = (0: 1)\ny = (0: 3)\n", true, false},
		{"missing typed nil", nil, "x = (0: 1)\ny = (0: 3)\n", true, true},
		{"missing no numeric", nil, "x = 1\n", false, false},
		{"wrong module no numeric", []Scope{{ID: 999, Module: 2}}, "x = 1\n", false, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			module := ast.NewModule("main")
			if _, err := parse.Module(source.NewSource([]byte(tc.text), "main.tup"), module); err != nil {
				t.Fatal(err)
			}
			if tc.typedNil {
				var fn *ast.ExportFunctionDeclaration
				var typ *ast.ExportTypeDeclaration
				module.TopLevelItems = append(module.TopLevelItems, fn, typ)
			}
			program := IndexedProgram{Scopes: tc.scopes, Diagnostics: []Diagnostic{{Code: "EXISTING"}}}
			before := program
			before.Diagnostics = append([]Diagnostic(nil), program.Diagnostics...)
			installed, reported := CompileParsedModuleFunctionDeclarations(&program, module, 1, 999, SourceFileTable{{ID: 1, Path: "main.tup"}}, 1)
			if installed {
				t.Fatal("invalid root installed functions")
			}
			want := 0
			if tc.wantNumeric {
				want = 2
			}
			if len(reported) != want {
				t.Fatalf("reported %d diagnostics, want %d: %+v", len(reported), want, reported)
			}
			for _, d := range reported {
				if d.Code != "NUMERIC_TUPLE_UNSUPPORTED" {
					t.Fatalf("unexpected diagnostic: %+v", d)
				}
			}
			expected := append(append([]Diagnostic(nil), before.Diagnostics...), reported...)
			if !reflect.DeepEqual(program.Diagnostics, expected) {
				t.Fatalf("program diagnostics = %+v, want %+v", program.Diagnostics, expected)
			}
			program.Diagnostics = before.Diagnostics
			if !reflect.DeepEqual(program, before) {
				t.Fatalf("program mutated beyond diagnostics: before=%+v after=%+v", before, program)
			}
		})
	}
}
