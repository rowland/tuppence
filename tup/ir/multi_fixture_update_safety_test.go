package ir

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestMultiFixtureUpdateDiagnosticCodes(t *testing.T) {
	const correct = "SELECTIVE_IMPORT_TYPE_NOT_FOUND\n"
	for _, tc := range []struct {
		name     string
		metadata *string
		pass     bool
		failure  string
	}{
		{"correct", ptrCodes(correct), true, ""},
		{"mismatch", ptrCodes("OTHER_CODE\n"), false, "diagnostic codes mismatch: got [SELECTIVE_IMPORT_TYPE_NOT_FOUND], expected nonempty [OTHER_CODE]"},
		{"missing-actual", ptrCodes(correct + "OTHER_CODE\n"), false, "diagnostic codes mismatch: got [SELECTIVE_IMPORT_TYPE_NOT_FOUND], expected nonempty [SELECTIVE_IMPORT_TYPE_NOT_FOUND OTHER_CODE]"},
		{"extra-actual", ptrCodes(correct), false, "diagnostic codes mismatch: got [SELECTIVE_IMPORT_TYPE_NOT_FOUND SELECTIVE_IMPORT_TYPE_NOT_FOUND], expected nonempty [SELECTIVE_IMPORT_TYPE_NOT_FOUND]"},
		{"missing", nil, false, "read expected diagnostic codes"},
		{"empty", ptrCodes(" \n"), false, "diagnostic codes mismatch: got [SELECTIVE_IMPORT_TYPE_NOT_FOUND], expected nonempty []"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			root := t.TempDir()
			if err := os.MkdirAll(filepath.Join(root, "testdata", "multi", "success", "placeholder"), 0755); err != nil {
				t.Fatal(err)
			}
			dir := filepath.Join(root, "testdata", "multi", "error", "missing_export")
			if err := os.MkdirAll(dir, 0755); err != nil {
				t.Fatal(err)
			}
			for _, name := range []string{"main.tup", "lib.tup"} {
				data, err := os.ReadFile(filepath.Join("testdata", "multi", "error", "missing_export", name))
				if err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(filepath.Join(dir, name), data, 0644); err != nil {
					t.Fatal(err)
				}
			}
			if tc.name == "extra-actual" {
				if err := os.WriteFile(filepath.Join(dir, "main.tup"), []byte("(Missing, Other) = import(\"lib\")\n"), 0644); err != nil {
					t.Fatal(err)
				}
			}
			golden := filepath.Join(dir, "golden.txt")
			if err := os.WriteFile(golden, []byte("unchanged\n"), 0644); err != nil {
				t.Fatal(err)
			}
			if tc.metadata != nil {
				if err := os.WriteFile(filepath.Join(dir, "expected-codes.txt"), []byte(*tc.metadata), 0644); err != nil {
					t.Fatal(err)
				}
			}
			exe, err := os.Executable()
			if err != nil {
				t.Fatal(err)
			}
			cmd := exec.Command(exe, "-test.run=^TestIRMultiFixtures$/^error$/^missing_export$", "-test.v")
			cmd.Dir = root
			for _, env := range os.Environ() {
				if !strings.HasPrefix(env, "UPDATE_IR_GOLDEN=") {
					cmd.Env = append(cmd.Env, env)
				}
			}
			cmd.Env = append(cmd.Env, "UPDATE_IR_GOLDEN=1")
			out, err := cmd.CombinedOutput()
			if (err == nil) != tc.pass {
				t.Fatalf("unexpected result: %v\n%s", err, out)
			}
			if tc.failure != "" && !strings.Contains(string(out), tc.failure) {
				t.Fatalf("expected failure %q; got:\n%s", tc.failure, out)
			}
			got, err := os.ReadFile(golden)
			if err != nil {
				t.Fatal(err)
			}
			if tc.pass && string(got) == "unchanged\n" {
				t.Fatal("golden not updated")
			}
			if !tc.pass && string(got) != "unchanged\n" {
				t.Fatal("golden changed despite invalid expectations")
			}
		})
	}
}

func ptrCodes(s string) *string { return &s }
