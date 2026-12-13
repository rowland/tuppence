package ir

import (
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"

	"github.com/rowland/tuppence/tup/ast"
	"github.com/rowland/tuppence/tup/parse"
	"github.com/rowland/tuppence/tup/source"
)

func TestIRMultiFixtures(t *testing.T) {
	for _, category := range []struct {
		name       string
		diagnostic bool
	}{{"success", false}, {"error", true}} {
		root := filepath.Join("testdata", "multi", category.name)
		entries, err := os.ReadDir(root)
		if err != nil {
			t.Fatal(err)
		}
		count := 0
		for _, entry := range entries {
			if !entry.IsDir() {
				continue
			}
			count++
			t.Run(category.name+"/"+entry.Name(), func(t *testing.T) {
				dir := filepath.Join(root, entry.Name())
				var names []string
				err := filepath.WalkDir(dir, func(path string, entry os.DirEntry, err error) error {
					if err != nil {
						return err
					}
					if entry.IsDir() || filepath.Ext(path) != ".tup" {
						return nil
					}
					rel, err := filepath.Rel(dir, path)
					if err != nil {
						return err
					}
					names = append(names, filepath.ToSlash(rel))
					return nil
				})
				if err != nil {
					t.Fatal(err)
				}
				sort.Strings(names)
				if len(names) == 0 {
					t.Fatalf("no .tup files in %s", dir)
				}
				target := CompilationTarget{OS: "linux", Architecture: "amd64", PrimaryPath: "main"}
				files, modules, invalid := BuildModuleIndexForTarget(names, target)
				if len(invalid) != 0 {
					t.Fatalf("invalid input files: %v", invalid)
				}
				if len(files) != len(names) {
					t.Fatalf("target selected %d of %d input files", len(files), len(names))
				}
				sources := make(map[FileID]*source.Source)
				parsed := make(map[ModuleID]*ast.Module)
				for _, module := range modules {
					syntax := ast.NewModule(module.Name)
					for _, id := range module.Files {
						file, ok := files.Find(id)
						if !ok {
							t.Fatalf("unknown file %d", id)
						}
						data, err := os.ReadFile(filepath.Join(dir, filepath.FromSlash(file.Path)))
						if err != nil {
							t.Fatal(err)
						}
						src := source.NewSource(data, file.Path)
						sources[id] = src
						syntax, err = parse.Module(src, syntax)
						if err != nil {
							t.Fatalf("parse %s: %v", file.Path, err)
						}
					}
					parsed[module.ID] = syntax
				}
				program, report, invalid := BuildIndexedProgramWithParsedModulesReport(names, target, PrologConfig{}, parsed, sources)
				if len(invalid) != 0 || !program.Valid() || !report.Valid() {
					t.Fatalf("invalid files %v or snapshot/report\n%s\n%+v", invalid, program.Dump(), report)
				}
				if (len(report.Diagnostics) > 0) != category.diagnostic {
					t.Fatalf("unexpected diagnostic status: %v\n%s", report.Formatted, program.Dump())
				}
				if category.diagnostic {
					path := filepath.Join(dir, "expected-codes.txt")
					data, err := os.ReadFile(path)
					if err != nil {
						t.Fatalf("read expected diagnostic codes %s: %v", path, err)
					}
					expected := strings.Fields(string(data))
					var actual []string
					for _, diagnostic := range report.Diagnostics {
						actual = append(actual, diagnostic.Code)
					}
					if len(expected) == 0 || strings.Join(expected, "\n") != strings.Join(actual, "\n") {
						t.Fatalf("diagnostic codes mismatch: got %v, expected nonempty %v", actual, expected)
					}
				}
				if err := checkFixtureOrigins(dir, program, program.Dump()); err != nil {
					t.Fatal(err)
				}
				got := program.Dump() + "\nformatted_diagnostics:\n"
				for _, diagnostic := range report.Formatted {
					got += fmt.Sprintln(diagnostic)
				}
				output := filepath.Join(dir, "golden.txt")
				if os.Getenv("UPDATE_IR_GOLDEN") == "1" {
					if err := os.WriteFile(output, []byte(got), 0644); err != nil {
						t.Fatal(err)
					}
				}
				want, err := os.ReadFile(output)
				if err != nil {
					t.Fatalf("read golden %s: %v", output, err)
				}
				if got != string(want) {
					t.Fatalf("golden mismatch %s (update with UPDATE_IR_GOLDEN=1 go test ./ir -run '^TestIRMultiFixtures$')\n--- got ---\n%s\n--- want ---\n%s", output, got, strings.TrimSuffix(string(want), "\n"))
				}
			})
		}
		if count == 0 {
			t.Fatalf("no fixture directories in %s", root)
		}
	}
}
