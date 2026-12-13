package ir

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestFixtureUpdateDiagnosticCodes(t *testing.T) {
	const actual = "[IMPORT_SELF TYPE_NOT_FOUND TYPE_NOT_FOUND]"
	const correct = "IMPORT_SELF\nTYPE_NOT_FOUND\nTYPE_NOT_FOUND\n"
	for _, tc := range []struct {
		name     string
		metadata *string
		failure  string
		create   bool
	}{
		{"wrong", ptrCodes("OTHER_CODE\n"), "diagnostic codes mismatch: got " + actual + ", expected nonempty [OTHER_CODE]", false},
		{"extra-actual", ptrCodes("IMPORT_SELF\nTYPE_NOT_FOUND\n"), "diagnostic codes mismatch: got " + actual + ", expected nonempty [IMPORT_SELF TYPE_NOT_FOUND]", false},
		{"missing-actual", ptrCodes(correct + "OTHER_CODE\n"), "diagnostic codes mismatch: got " + actual + ", expected nonempty [IMPORT_SELF TYPE_NOT_FOUND TYPE_NOT_FOUND OTHER_CODE]", false},
		{"reordered", ptrCodes("TYPE_NOT_FOUND\nIMPORT_SELF\nTYPE_NOT_FOUND\n"), "diagnostic codes mismatch: got " + actual + ", expected nonempty [TYPE_NOT_FOUND IMPORT_SELF TYPE_NOT_FOUND]", false},
		{"missing-metadata", nil, "read expected diagnostic codes", false},
		{"empty-metadata", ptrCodes(" \n"), "diagnostic codes mismatch: got " + actual + ", expected nonempty []", false},
		{"update", ptrCodes(correct), "", false},
		{"create", ptrCodes(correct), "", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			root := t.TempDir()
			dir := filepath.Join(root, "testdata", "input", "error")
			outdir := filepath.Join(root, "testdata", "output", "error")
			for _, d := range []string{dir, outdir, filepath.Join(root, "testdata", "input", "success")} {
				if err := os.MkdirAll(d, 0755); err != nil {
					t.Fatal(err)
				}
			}
			if err := os.WriteFile(filepath.Join(root, "testdata", "input", "success", "placeholder.tup"), []byte("Unit: type ()\n"), 0644); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(filepath.Join(dir, "new_case.tup"), []byte("lib = import(\"main\")\nother = fn(value: Missing) Missing { value }\n"), 0644); err != nil {
				t.Fatal(err)
			}
			if tc.metadata != nil {
				if err := os.WriteFile(filepath.Join(dir, "new_case.expected-codes.txt"), []byte(*tc.metadata), 0644); err != nil {
					t.Fatal(err)
				}
			}
			golden := filepath.Join(outdir, "new_case.txt")
			if !tc.create {
				if err := os.WriteFile(golden, []byte("unchanged\n"), 0644); err != nil {
					t.Fatal(err)
				}
			}
			exe, err := os.Executable()
			if err != nil {
				t.Fatal(err)
			}
			cmd := exec.Command(exe, "-test.run=^TestIRFixtures$/^error$/^new_case$", "-test.v")
			cmd.Dir = root
			for _, env := range os.Environ() {
				if !strings.HasPrefix(env, "UPDATE_IR_GOLDEN=") {
					cmd.Env = append(cmd.Env, env)
				}
			}
			cmd.Env = append(cmd.Env, "UPDATE_IR_GOLDEN=1")
			output, err := cmd.CombinedOutput()
			if tc.failure != "" {
				if err == nil || !strings.Contains(string(output), tc.failure) {
					t.Fatalf("expected failure %q; err %v\n%s", tc.failure, err, output)
				}
			} else if err != nil {
				t.Fatalf("expected success: %v\n%s", err, output)
			}
			got, err := os.ReadFile(golden)
			if err != nil {
				t.Fatal(err)
			}
			if tc.failure != "" && string(got) != "unchanged\n" {
				t.Fatal("golden changed despite invalid expectations")
			}
			if tc.failure == "" && (string(got) == "unchanged\n" || !strings.Contains(string(got), "formatted_diagnostics:\n")) {
				t.Fatal("golden not created or updated")
			}
		})
	}
}
