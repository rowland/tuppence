package main

import (
	"bytes"
	"os"
	"os/exec"
	"strings"
	"testing"
)

func TestNativeExitCode(t *testing.T) {
	if _, err := exec.LookPath("cc"); err != nil {
		t.Skip(err)
	}
	for _, tc := range []struct {
		name, src, output string
		code              int
	}{
		{"output", `main = fx() { debug(42) }`, "42\n", 0},
		{"bare", `main = fx() { return }`, "", 0},
		{"output-and-bare", `main = fx() { debug(42)
 return }`, "42\n", 0},
		{"helper", `emit = fx(n: Int) { debug(n) }
main = fx() { emit(42) }`, "42\n", 0},
		{"explicit", `main = fx() Int { 7 }`, "", 7},
		{"helper-and-bare", `emit = fx(n: Int) { debug(n) }
main = fx() { emit(42)
 return }`, "42\n", 0},
		{"helper-and-result", `emit = fx(n: Int) { debug(n) }
main = fx() Int {
 emit(42)
 7
}`, "42\n", 7},
		{"nil-helper", `emit = fx(n: Int) Nil { debug(n) }
main = fx() Int { emit(7)
 7 }`, "7\n", 7},
		{"pure", `main = fn() Int { 9 }`, "", 9},
		{"return", `main = fn() Int { return add(6, 7) }`, "", 13},
		{"return-infix", `id = fn(x: Int) Int { x }
main = fn() Int { return id(6) * 7 }`, "", 42},
		{"return-debug-infix", `id = fn(x: Int) Int { x }
main = fx() _ { return debug(id(6) * 7) }`, "42\n", 0},
		{"alias", `Code = Int
main = fx() Code { 11 }`, "", 11},
		{"pure-inferred", `main = fn() _ { 13 }`, "", 13},
		{"inferred", `main = fx() _ { 5 }`, "", 5},
		{"computed", `main = fn() Int { sub(50, 8) }`, "", 42},
		{"output-and-result", `main = fx() Int {
 debug(42)
 0
}`, "42\n", 0},
		{"reuse", `main = fx() _ {
 n = add(20, 22)
 debug(n)
 n
}`, "42\n", 42},
		{"inferred-call", `main = fn() _ { mul(6, 7) }`, "", 42},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			a := embeddedFixture(t, tc.src)
			var stderr bytes.Buffer
			if code := run([]string{"-o", a.exe, a.app}, &stderr); code != 0 || stderr.Len() != 0 {
				t.Fatalf("build: %d %s", code, stderr.String())
			}
			cmd := exec.Command(a.exe)
			got, err := cmd.CombinedOutput()
			if cmd.ProcessState == nil || cmd.ProcessState.ExitCode() != tc.code || string(got) != tc.output {
				t.Fatalf("run: %q %v, want %q status %d", got, err, tc.output, tc.code)
			}
		})
	}
}

func TestRejectExitCode(t *testing.T) {
	for _, tc := range []struct{ name, src, diagnostic string }{
		{"mixed-success", `main = fn() (Int | Nil) { 7 }`, "CGEN_UNSUPPORTED: main result"},
		{"bad-success", `main = fn() !Int32 { Int32(7) }`, "CGEN_UNSUPPORTED: main result"},
		{"wrong-effect", `main = fn() !Nil { debug(7) }`, "BODY_EFFECT"},
		{"wrong-type", `main = fn() Int32 { 7 }`, "CGEN_UNSUPPORTED: main result"},
		{"shadow", `Int = type(internal.I64)
main = fn() Int { 7 }`, "CGEN_UNSUPPORTED: main result"},
		{"inferred-other", `Other = type(internal.I64)
value = fn() Other { 7 }
main = fn() _ { value() }`, "CGEN_UNSUPPORTED: main result"},
		{"bare-int", `main = fx() Int { return }`, "CGEN_UNSUPPORTED"},
		{"return-infix-effect", `id = fn(x: Int) Int { x }
mul = fx(a: Int, b: Int) Int { a }
main = fn() Int { return id(6) * 7 }`, "BODY_EFFECT"},
		{"bare-inferred", `main = fx() _ { return }`, "CGEN_UNSUPPORTED"},
		{"early", "main = fx() { return\n debug(42) }", "CGEN_UNSUPPORTED"},
		{"unsupported-prefix", "main = fx() { missing()\n return }", "CGEN_UNSUPPORTED"},
		{"unused-prefix", "main = fx() { add(1, 2)\n return }", "BODY_UNUSED_PURE_CALL"},
		{"output-as-int", `main = fx() Int { debug(7) }`, "CGEN_UNSUPPORTED"},
		{"helper-as-int", `emit = fx(n: Int) { debug(n) }
main = fx() Int { emit(7) }`, "CGEN_UNSUPPORTED"},
		{"helper-as-argument", `emit = fx(n: Int) { debug(n) }
main = fx() { debug(emit(7)) }`, "CGEN_UNSUPPORTED"},
		{"pure-helper-call", `emit = fx(n: Int) { debug(n) }
main = fn() Int { emit(7) }`, "BODY_EFFECT"},
		{"inferred-helper", `emit = fx(n: Int) _ { debug(n) }
main = fx() { emit(7) }`, "CGEN_UNSUPPORTED"},
		{"helper-data-tail", `emit = fx(n: Int) { add(n, 1) }
main = fx() { emit(7) }`, "CGEN_UNSUPPORTED"},
		{"pure-output", `main = fn() Int {
 debug(7)
 1
}`, "BODY_EFFECT"},
		{"arguments", `main = fn(x: Int) Int { x }`, "CGEN_UNSUPPORTED"},
		{"overflow", `main = fn() Int { 9223372036854775808 }`, "BODY_INTEGER_RANGE"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			a := embeddedFixture(t, tc.src)
			var stderr bytes.Buffer
			if code := run([]string{"-c", a.app}, &stderr); code != 1 || !strings.Contains(stderr.String(), tc.diagnostic) {
				t.Fatalf("build: %d %s", code, stderr.String())
			}
			if _, err := os.Stat(stagedC(a.app)); !os.IsNotExist(err) {
				t.Fatal("unexpected C artifact", err)
			}
		})
	}
}
