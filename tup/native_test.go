package main

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func nativeFixture(t *testing.T) (string, []string) {
	t.Helper()
	app := filepath.Join(t.TempDir(), "hello")
	if err := os.WriteFile(app+".tup", []byte("main = fx() _ { debug(42) }\n"), 0600); err != nil {
		t.Fatal(err)
	}
	t.Chdir(t.TempDir())
	return app, []string{app}
}

func TestNativeLocalIntegerEffects(t *testing.T) {
	src, err := os.ReadFile("compiler/testdata/prolog/local_integer.tup")
	if err != nil {
		t.Fatal(err)
	}
	checkNativeOutput(t, string(src), "42\n42\n")
}

func TestNativeMultipleIntegerBindings(t *testing.T) {
	src, err := os.ReadFile("compiler/testdata/prolog/local_integers.tup")
	if err != nil {
		t.Fatal(err)
	}
	checkNativeOutput(t, string(src), "42\n-17\n42\n")
}

func TestNativeOutputSequence(t *testing.T) {
	checkNativeOutput(t, `main = fx() _ {
    debug(42)
    debug(-17)
    debug(42)
}
`, "42\n-17\n42\n")
}

func checkNativeOutput(t *testing.T, src, want string) {
	t.Helper()
	if _, err := exec.LookPath("cc"); err != nil {
		t.Skip(err)
	}
	app, _ := nativeFixture(t)
	if err := os.WriteFile(app+".tup", []byte(src), 0600); err != nil {
		t.Fatal(err)
	}
	exe := filepath.Join(t.TempDir(), "sequence.exe")
	var stderr bytes.Buffer
	if code := run([]string{"-o", exe, app}, &stderr); code != 0 {
		t.Fatalf("build: %d %s", code, stderr.String())
	}
	if data, err := exec.Command(exe).CombinedOutput(); err != nil || string(data) != want {
		t.Fatalf("output: %q %v", data, err)
	}
}

func TestNativeBuild(t *testing.T) {
	if _, err := exec.LookPath("cc"); err != nil {
		t.Skip(err)
	}
	app, args := nativeFixture(t)
	name := "hello"
	if runtime.GOOS == "windows" {
		name += ".exe"
	}
	if err := os.Mkdir("bin dir", 0700); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct{ out, want string }{{"", name}, {"bin dir", filepath.Join("bin dir", name)}, {"bin dir/custom name", "bin dir/custom name"}, {"", name}} {
		var stderr bytes.Buffer
		flags := args
		if tc.out != "" {
			flags = append([]string{"-o", tc.out}, args...)
		}
		if code := run(flags, &stderr); code != 0 {
			t.Fatalf("build %v: %d %s", flags, code, stderr.String())
		}
		if _, err := os.Stat(stagedC(app)); err != nil {
			t.Fatal(err)
		}
		exe, err := filepath.Abs(tc.want)
		if err != nil {
			t.Fatal(err)
		}
		if data, err := exec.Command(exe).CombinedOutput(); err != nil || string(data) != "42\n" {
			t.Fatalf("run %s: %q %v", exe, data, err)
		}
	}
	if _, err := os.Stat(app); !os.IsNotExist(err) {
		t.Fatal("executable next to source")
	}
}

func TestNativeStopsAndFailure(t *testing.T) {
	app, args := nativeFixture(t)
	t.Setenv("PATH", t.TempDir())
	for _, stop := range []string{"-s", "-t", "-c"} {
		var stderr bytes.Buffer
		if code := run(append([]string{stop}, args...), &stderr); code != 0 {
			t.Fatal(stderr.String())
		}
		if code := run(append([]string{stop, "-o", "other"}, args...), &stderr); code != 2 {
			t.Errorf("%s with -o: %d", stop, code)
		}
	}
	if _, err := os.Stat(stagedC(app)); err != nil {
		t.Fatal(err)
	}
	var stderr bytes.Buffer
	if code := run(args, &stderr); code != 1 || !strings.Contains(stderr.String(), "cc") {
		t.Fatalf("missing cc: %d %s", code, stderr.String())
	}
	if entries, err := os.ReadDir("."); err != nil || len(entries) != 0 {
		t.Fatalf("unexpected files %v %v", entries, err)
	}
}

func TestNativeWindowsTextHeader(t *testing.T) {
	if executableHeader(strings.NewReader("MZ notes"), "windows") {
		t.Fatal("MZ-prefixed text would be overwritten")
	}
}

func TestNativeProtectsFiles(t *testing.T) {
	app, args := nativeFixture(t)
	if err := os.WriteFile("notes", []byte("MZ notes"), 0700); err != nil {
		t.Fatal(err)
	}
	paths := []string{"notes", app + ".tup", stagedC(app)}
	if err := os.Symlink("notes", "link"); err == nil {
		paths = append(paths, "link")
	}
	if err := os.Symlink(t.TempDir(), "linked-dir"); err == nil {
		paths = append(paths, filepath.Join("linked-dir", "hello"), "linked-dir/")
	}
	for _, path := range paths {
		var stderr bytes.Buffer
		if code := run(append([]string{"-o", path}, args...), &stderr); code != 1 || !strings.Contains(stderr.String(), "refusing") {
			t.Errorf("%s: %d %s", path, code, stderr.String())
		}
	}
	if got, err := os.ReadFile("notes"); err != nil || string(got) != "MZ notes" {
		t.Fatal("overwrote notes")
	}
}

func TestNativeRejectsAmbiguousTraversal(t *testing.T) {
	if _, err := exec.LookPath("cc"); err != nil {
		t.Skip(err)
	}
	app, args := nativeFixture(t)
	if err := os.MkdirAll("real/sub", 0700); err != nil {
		t.Fatal(err)
	}
	var stderr bytes.Buffer
	originals := make(map[string][]byte)
	for _, target := range []string{"victim", "real/victim"} {
		if run(append([]string{"-o", target}, args...), &stderr) != 0 {
			t.Fatal(stderr.String())
		}
		data, err := os.ReadFile(target)
		if err != nil {
			t.Fatal(err)
		}
		originals[target] = data
	}
	if err := os.WriteFile(app+".tup", []byte("main = fx() _ { debug(43) }\n"), 0600); err != nil {
		t.Fatal(err)
	}
	paths := []string{"missing/../new", "missing/", "missing/."}
	if err := os.Symlink("real/sub", "link"); err == nil {
		paths = append(paths, "link/../victim")
	}
	for _, path := range paths {
		if code := run(append([]string{"-o", path}, args...), &stderr); code != 1 {
			t.Errorf("-o %s: exit %d, want 1", path, code)
		}
	}
	for _, path := range []string{"new", "missing"} {
		if _, err := os.Lstat(path); !os.IsNotExist(err) {
			t.Errorf("created %s for missing parent", path)
		}
	}
	for target, original := range originals {
		if data, err := os.ReadFile(target); err != nil || !bytes.Equal(original, data) {
			t.Errorf("%s changed: %v", target, err)
		}
	}
}

func TestNativeLinkFailureKeepsExecutable(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("POSIX cc fixture")
	}
	if _, err := exec.LookPath("cc"); err != nil {
		t.Skip(err)
	}
	_, args := nativeFixture(t)
	var stderr bytes.Buffer
	if code := run(args, &stderr); code != 0 {
		t.Fatal(stderr.String())
	}
	old, err := os.ReadFile("hello")
	if err != nil {
		t.Fatal(err)
	}
	bin := t.TempDir()
	if err := os.WriteFile(filepath.Join(bin, "cc"), []byte("#!/bin/sh\necho 'link failed' >&2\nexit 1\n"), 0700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin)
	if code := run(args, &stderr); code != 1 || !strings.Contains(stderr.String(), "link failed") {
		t.Fatalf("cc: %d %s", code, stderr.String())
	}
	if got, err := os.ReadFile("hello"); err != nil || !bytes.Equal(got, old) {
		t.Fatal("failed link changed executable")
	}
}
