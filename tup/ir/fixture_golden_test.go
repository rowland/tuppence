package ir

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/rowland/tuppence/tup/ast"
	"github.com/rowland/tuppence/tup/parse"
	"github.com/rowland/tuppence/tup/source"
)

// UPDATE_IR_GOLDEN=1 go test ./ir -run '^TestIRFixtures$' updates the review files.
func TestIRFixtures(t *testing.T) {
	cases := []struct {
		name       string
		diagnostic bool
	}{
		{"generic_identity", false},
		{"missing_type", true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			input := filepath.Join("testdata", "input", tc.name+".tup")
			data, err := os.ReadFile(input)
			if err != nil {
				t.Fatal(err)
			}
			src := source.NewSource(data, "main.tup")
			module, err := parse.Module(src, ast.NewModule("main"))
			if err != nil {
				t.Fatalf("parse %s: %v", input, err)
			}
			program, report, invalid := BuildIndexedProgramWithParsedModulesReport(
				[]string{"main.tup"}, CompilationTarget{OS: "linux", Architecture: "amd64", PrimaryPath: "main"}, PrologConfig{},
				map[ModuleID]*ast.Module{1: module}, map[FileID]*source.Source{1: src},
			)
			if len(invalid) != 0 {
				t.Fatalf("invalid input files: %v", invalid)
			}
			if !program.Valid() {
				t.Fatalf("invalid indexed program:\n%s", program.Dump())
			}
			if !report.Valid() {
				t.Fatalf("invalid diagnostic report: %+v", report)
			}
			if (len(report.Diagnostics) > 0) != tc.diagnostic {
				t.Fatalf("unexpected diagnostic status: %v\n%s", report.Formatted, program.Dump())
			}
			got := program.Dump() + "\nformatted_diagnostics:\n"
			for _, diagnostic := range report.Formatted {
				got += fmt.Sprintln(diagnostic)
			}
			output := filepath.Join("testdata", "output", tc.name+".txt")
			if os.Getenv("UPDATE_IR_GOLDEN") == "1" {
				if err := os.WriteFile(output, []byte(got), 0644); err != nil {
					t.Fatal(err)
				}
			}
			want, err := os.ReadFile(output)
			if err != nil {
				t.Fatal(err)
			}
			if got != string(want) {
				t.Fatalf("golden mismatch %s (update with UPDATE_IR_GOLDEN=1 go test ./ir -run '^TestIRFixtures$')\n--- got ---\n%s\n--- want ---\n%s", output, got, strings.TrimSuffix(string(want), "\n"))
			}
		})
	}
}
