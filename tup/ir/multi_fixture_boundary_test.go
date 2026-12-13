package ir

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestMultiFixtureUpdateBoundaries(t *testing.T) {
	const ordered = "TYPE_NOT_FOUND\nSELECTIVE_IMPORT_TYPE_NOT_FOUND\n"
	for _, tc := range []struct {
		name, category, source, codes, failure string
		missingGolden                          bool
	}{
		{"ordered", "error", "(Missing) = import(\"lib\")\nImported: absent.Unit\n", ordered, "", false},
		{"reversed", "error", "(Missing) = import(\"lib\")\nImported: absent.Unit\n", "SELECTIVE_IMPORT_TYPE_NOT_FOUND\nTYPE_NOT_FOUND\n", "diagnostic codes mismatch: got [TYPE_NOT_FOUND SELECTIVE_IMPORT_TYPE_NOT_FOUND], expected nonempty [SELECTIVE_IMPORT_TYPE_NOT_FOUND TYPE_NOT_FOUND]", false},
		{"unexpected-error", "success", "Imported: absent.Unit\n", "", "unexpected diagnostic status: [main.tup:1:11: error[TYPE_NOT_FOUND]: type \"absent.Unit\" was not found]", false},
		{"unexpected-success", "error", "Unit: type ()\n", "", "unexpected diagnostic status: []", false},
		{"create-golden", "success", "Unit: type ()\n", "", "", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			root := t.TempDir()
			for _, category := range []string{"success", "error"} {
				if err := os.MkdirAll(filepath.Join(root, "testdata", "multi", category, "case"), 0755); err != nil {
					t.Fatal(err)
				}
			}
			dir := filepath.Join(root, "testdata", "multi", tc.category, "case")
			for name, data := range map[string]string{"main.tup": tc.source, "lib.tup": "Unit: type ()\n", "expected-codes.txt": tc.codes} {
				if err := os.WriteFile(filepath.Join(dir, name), []byte(data), 0644); err != nil {
					t.Fatal(err)
				}
			}
			golden := filepath.Join(dir, "golden.txt")
			if !tc.missingGolden {
				if err := os.WriteFile(golden, []byte("unchanged\n"), 0644); err != nil {
					t.Fatal(err)
				}
			}
			exe, err := os.Executable()
			if err != nil {
				t.Fatal(err)
			}
			cmd := exec.Command(exe, "-test.run=^TestIRMultiFixtures$/^"+tc.category+"$/^case$", "-test.v")
			cmd.Dir = root
			for _, env := range os.Environ() {
				if !strings.HasPrefix(env, "UPDATE_IR_GOLDEN=") {
					cmd.Env = append(cmd.Env, env)
				}
			}
			cmd.Env = append(cmd.Env, "UPDATE_IR_GOLDEN=1")
			out, err := cmd.CombinedOutput()
			if tc.failure == "" && err != nil {
				t.Fatalf("unexpected failure: %v\n%s", err, out)
			}
			if tc.failure != "" && (err == nil || !strings.Contains(string(out), tc.failure)) {
				t.Fatalf("expected failure %q, got %v\n%s", tc.failure, err, out)
			}
			got, err := os.ReadFile(golden)
			if err != nil {
				t.Fatal(err)
			}
			if tc.failure != "" && string(got) != "unchanged\n" {
				t.Fatalf("golden changed: %q", got)
			}
			if tc.failure == "" && (len(got) == 0 || string(got) == "unchanged\n") {
				t.Fatalf("golden not generated: %q", got)
			}
		})
	}
}
