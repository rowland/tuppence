package ir

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestMultiFixtureDiscovery(t *testing.T) {
	cmd := exec.Command("go", "test", ".", "-run", "^TestIRMultiFixtures$", "-v", "-count=1")
	for _, env := range os.Environ() {
		if !strings.HasPrefix(env, "UPDATE_IR_GOLDEN=") {
			cmd.Env = append(cmd.Env, env)
		}
	}
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("fixture run: %v\n%s", err, out)
	}
	for _, category := range []string{"success", "error"} {
		entries, err := os.ReadDir(filepath.Join("testdata", "multi", category))
		if err != nil {
			t.Fatal(err)
		}
		for _, entry := range entries {
			if entry.IsDir() {
				name := "TestIRMultiFixtures/" + category + "/" + entry.Name()
				if !strings.Contains(string(out), "--- PASS: "+name+" ") {
					t.Errorf("fixture not discovered: %s\n%s", name, out)
				}
			}
		}
	}
}
