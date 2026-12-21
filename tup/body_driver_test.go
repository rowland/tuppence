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

// Use a small real prolog so each schedule can exercise the entire driver.
type bodyApp struct{ app, core, exe string }

func newBodyApp(t *testing.T, body string) bodyApp {
	t.Helper()
	dir := t.TempDir()
	t.Chdir(t.TempDir())
	exe, err := filepath.Abs("app")
	if err != nil {
		t.Fatal(err)
	}
	if runtime.GOOS == "windows" {
		exe += ".exe"
	}
	a := bodyApp{filepath.Join(dir, "app"), filepath.Join(dir, "core"), exe}
	if err := os.WriteFile(a.core+".tup", []byte(`Int: type(internal.I64)
Nil: type()
nil: Nil()
debug: fx(value: Int) Nil { internal.print_i64_line(value.0) }
`), 0600); err != nil {
		t.Fatal(err)
	}
	a.source(t, body)
	return a
}

func (a bodyApp) source(t *testing.T, body string) {
	t.Helper()
	if err := os.WriteFile(a.app+".tup", []byte("main = fx() _ {\n"+body+"\n}\n"), 0600); err != nil {
		t.Fatal(err)
	}
}

func (a bodyApp) check(t *testing.T, diagnostic string, flags ...string) {
	t.Helper()
	var stderr bytes.Buffer
	code := run(append(flags, "-prolog", a.core, a.app), &stderr)
	if diagnostic == "" {
		if code != 0 || stderr.Len() != 0 {
			t.Fatalf("driver %v: %d %s", flags, code, stderr.String())
		}
	} else if code != 1 || !strings.Contains(stderr.String(), diagnostic) {
		t.Errorf("driver %v: %d %s; want %q", flags, code, stderr.String(), diagnostic)
	}
}

func noBodyFile(t *testing.T, path string) {
	t.Helper()
	if _, err := os.Lstat(path); !os.IsNotExist(err) {
		t.Fatalf("expected no %s, got %v", path, err)
	}
}

func (a bodyApp) build(t *testing.T, want string) {
	t.Helper()
	if _, err := exec.LookPath("cc"); err != nil {
		t.Skip(err)
	}
	a.check(t, "")
	if out, err := exec.Command(a.exe).Output(); err != nil || string(out) != want {
		t.Fatalf("run: %q %v, want %q", out, err, want)
	}
}

func TestBodyDriverUnsupported(t *testing.T) {
	for _, tc := range []struct{ name, body, location string }{
		{"first", `debug("stop")
debug(2)
debug(3)`, "2:1"},
		{"middle", "debug(1)\ndebug(\"stop\")\ndebug(3)", "3:1"},
		{"terminal", `debug(1)
debug(2)
debug("stop")`, "4:1"},
		{"bound-overflow", "x = 9223372036854775808\ndebug(1)\ndebug(x)", "2:5"},
		{"bound-underflow", "x = -9223372036854775809\ndebug(1)\ndebug(x)", "2:6"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			a := newBodyApp(t, tc.body)
			a.check(t, "", "-t")
			want := "app.tup:" + tc.location + ": CGEN_UNSUPPORTED: "
			if strings.HasPrefix(tc.name, "bound-") {
				want += "integer literal does not fit internal.I64"
			}
			a.check(t, want, "-c")
			noBodyFile(t, stagedC(a.app))
			noBodyFile(t, a.exe)
		})
	}
}

func TestBodyDriverNestedMismatch(t *testing.T) {
	a := newBodyApp(t, "debug(1)\ndebug(Nil())\ndebug(3)")
	const want = `app.tup:3:1: error[BODY_CALL_UNRESOLVED]: no applicable overload of "debug"`
	a.check(t, want, "-t")
	a.check(t, want, "-c")
	noBodyFile(t, stagedC(a.app))
	noBodyFile(t, a.exe)
}

func TestBodyDriverSchedules(t *testing.T) {
	for _, tc := range []struct{ name, body, want string }{
		{"middle-nested", "debug(1)\ndebug(Int(2))\ndebug(3)", "1\n2\n3\n"},
		{"middle-explicit", "debug(1)\ndebug(Int.new(2))\ndebug(3)", "1\n2\n3\n"},
		{"prefix", "x = 42\ny = -17\ndebug(y)\ndebug(x)\ndebug(y)", "-17\n42\n-17\n"},
		{"interleaved", "x = 42\ndebug(x)\ny = -17\ndebug(y)\ndebug(x)", "42\n-17\n42\n"},
		{"call-first", "debug(9)\nx = 12\ndebug(x)\ndebug(x)", "9\n12\n12\n"},
		{"delayed-use", `a = 1
debug(7)
b = 2
c = 3
debug(c)
debug(b)
d = 4
debug(a)
debug(d)
debug(0)
debug(c)`, "7\n3\n2\n1\n4\n0\n3\n"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			a := newBodyApp(t, tc.body)
			for _, stop := range []string{"-s", "-t", "-c"} {
				a.check(t, "", stop)
				noBodyFile(t, a.exe)
				if stop != "-c" {
					noBodyFile(t, stagedC(a.app))
				} else if info, err := os.Stat(stagedC(a.app)); err != nil || info.Size() == 0 {
					t.Fatalf("missing C: %v", err)
				}
			}
			a.build(t, tc.want)
		})
	}
}
