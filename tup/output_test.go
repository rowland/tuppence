package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func stagedC(app string) string {
	name := filepath.Base(app)
	return filepath.Join(filepath.Dir(app), ".tup", "build", name, name+".c")
}

func TestStageC(t *testing.T) {
	dir := t.TempDir()
	app := filepath.Join(dir, "hello")
	out := stagedC(app)
	write := func(path, data string) {
		t.Helper()
		if err := os.WriteFile(path, []byte(data), 0600); err != nil {
			t.Fatal(err)
		}
	}
	write(app+".tup", "main = fx() _ { debug(42) }\n")
	write(app+".c", "handwritten")
	for _, flag := range []string{"-s", "-t", "-c"} {
		var stderr bytes.Buffer
		if run([]string{flag, "-prolog", "../lib/coremin", app}, &stderr) != 0 {
			t.Fatal(stderr.String())
		}
		if flag != "-c" {
			if _, err := os.Stat(filepath.Join(dir, ".tup")); !os.IsNotExist(err) {
				t.Fatalf("%s created staging directory", flag)
			}
		}
	}
	if data, err := os.ReadFile(out); err != nil || !bytes.Contains(data, []byte("INT64_C(42)")) {
		t.Fatalf("initial generation: %v", err)
	}
	write(out, "unmarked")
	alias := filepath.Join(dir, "alias")
	if err := os.Link(out, alias); err != nil {
		t.Fatal(err)
	}
	write(app+".tup", "main = fx() _ { debug(43) }\n")
	var stderr bytes.Buffer
	if run([]string{"-c", "-prolog", "../lib/coremin", app}, &stderr) != 0 {
		t.Fatal(stderr.String())
	}
	for path, want := range map[string]string{alias: "unmarked", app + ".c": "handwritten"} {
		if data, err := os.ReadFile(path); err != nil || string(data) != want {
			t.Fatalf("%s changed: %q %v", path, data, err)
		}
	}
	if data, err := os.ReadFile(out); err != nil || !bytes.Contains(data, []byte("INT64_C(43)")) {
		t.Fatalf("regeneration: %v", err)
	}
	if entries, err := os.ReadDir(filepath.Dir(out)); err != nil || len(entries) != 1 {
		t.Fatalf("unexpected staging files: %v %v", entries, err)
	}
}

func TestStageRefusesLinks(t *testing.T) {
	for _, rel := range []string{".tup", ".tup/build", ".tup/build/app", ".tup/build/app/app.c"} {
		t.Run(rel, func(t *testing.T) {
			dir := t.TempDir()
			app := filepath.Join(dir, "app")
			link := filepath.Join(dir, rel)
			if err := os.WriteFile(app+".tup", []byte("main = fx() _ { debug(42) }\n"), 0600); err != nil {
				t.Fatal(err)
			}
			if err := os.MkdirAll(filepath.Dir(link), 0700); err != nil {
				t.Fatal(err)
			}
			target := t.TempDir()
			if link == stagedC(app) {
				target = filepath.Join(target, "target")
				if err := os.WriteFile(target, []byte("original"), 0600); err != nil {
					t.Fatal(err)
				}
			}
			if err := os.Symlink(target, link); err != nil {
				t.Skip(err)
			}
			var stderr bytes.Buffer
			if run([]string{"-c", "-prolog", "../lib/coremin", app}, &stderr) != 1 || !strings.Contains(stderr.String(), "write generated C") {
				t.Fatalf("link not rejected: %s", stderr.String())
			}
			if got, err := os.Readlink(link); err != nil || got != target {
				t.Fatal("link replaced")
			}
			if link == stagedC(app) {
				if data, err := os.ReadFile(target); err != nil || string(data) != "original" {
					t.Fatal("target modified")
				}
			} else if entries, err := os.ReadDir(target); err != nil || len(entries) != 0 {
				t.Fatal("wrote through directory link")
			}
		})
	}
}
func TestStagingExcludedFromDiscovery(t *testing.T) {
	dir := t.TempDir()
	hidden := filepath.Join(dir, ".tup", "build", "app")
	if err := os.MkdirAll(hidden, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(hidden, "ghost.tup"), []byte("Ghost: type()\n"), 0600); err != nil {
		t.Fatal(err)
	}
	app := filepath.Join(dir, "app")
	if err := os.WriteFile(app+".tup", []byte(`g = import(".tup/build/app/ghost")`+"\n"), 0600); err != nil {
		t.Fatal(err)
	}
	for _, module := range []string{app, filepath.Join(hidden, "ghost")} {
		var stderr bytes.Buffer
		if run([]string{"-s", module}, &stderr) != 1 || !strings.Contains(stderr.String(), "not found") {
			t.Errorf("staging source not excluded: %s: %s", module, stderr.String())
		}
	}
}
