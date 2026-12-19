package main

import (
	"bytes"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestBodyNativeIntegerPairs(t *testing.T) {
	// One link for all cases. Direct and bound outputs must each match the decimal oracle.
	var declarations, calls, want strings.Builder
	for i, tc := range []struct{ literal, decimal string }{
		{"0", "0"}, {"-0", "0"}, {"+42", "42"}, {"08", "8"}, {"-0x2a", "-42"}, {"0o52", "42"}, {"+0b101010", "42"},
		{"-9223372036854775808", "-9223372036854775808"}, {"9223372036854775807", "9223372036854775807"},
	} {
		fmt.Fprintf(&declarations, "v%d = %s\n", i, tc.literal)
		fmt.Fprintf(&calls, "debug(%s)\ndebug(v%d)\n", tc.literal, i)
		fmt.Fprintf(&want, "%s\n%s\n", tc.decimal, tc.decimal)
	}
	newBodyApp(t, declarations.String()+calls.String()).build(t, want.String())
}

func TestBodyNativePrintFailure(t *testing.T) {
	if _, err := exec.LookPath("cc"); err != nil {
		t.Skip(err)
	}
	t.Run("direct", func(t *testing.T) {
		checkPrintFailure(t, newBodyApp(t, "x = 41\ndebug(x)\ndebug(7)\ndebug(x)"))
	})
	t.Run("status-only", func(t *testing.T) {
		checkPrintFailure(t, executableFixture(t, `main = fx() {
 relay(41)
 emit(41)
}
relay = fx(n: Int) {
 emit(n)
 emit(7)
}
emit = fx(n: Int) { debug(n) }
`, ""))
	})
	for _, tc := range []struct{ name, before string }{{"computed guard", ""}, {"guard sequence", "if x < 0 { return -1 }"}} {
		t.Run(tc.name, func(t *testing.T) {
			a := executableFixture(t, `trace = fx(x: Int) Int {
    debug(x)
    x
}
choose = fx(x: Int) Int {
    `+tc.before+`
    seen = trace(x)
    if seen == x { return 7 }
    seen
}
main = fx() {
    debug(choose(41))
    debug(41)
}
`, "")
			// Use the embedded core for Bool and its comparison wrappers.
			var stderr bytes.Buffer
			if status := run([]string{"-c", a.app}, &stderr); status != 0 || stderr.Len() != 0 {
				t.Fatalf("build: %d %s", status, stderr.String())
			}
			checkStagedPrintFailure(t, a)
		})
	}
	t.Run("choice", func(t *testing.T) {
		a := executableFixture(t, `trace = fx(x: Int) Int {
 debug(x)
 x
}
choose = fx(x: Int) Int {
 seen = trace(x)
 same = seen == x
 if same { 7 } else { 0 }
}
main = fx() {
 debug(choose(41))
 debug(41)
}`, "")
		var stderr bytes.Buffer
		if status := run([]string{"-c", a.app}, &stderr); status != 0 || stderr.Len() != 0 {
			t.Fatalf("build: %d %s", status, stderr.String())
		}
		checkStagedPrintFailure(t, a)
	})
	t.Run("nested", func(t *testing.T) {
		checkPrintFailure(t, executableFixture(t, `trace = fx(x: Int) Int {
    debug(x)
    x
}
relay = fx(x: Int) Int {
    a = trace(x)
    debug(7)
    a
}
main = fx() _ { debug(relay(41)) }
`, ""))
	})
}

func checkPrintFailure(t *testing.T, a bodyApp) {
	t.Helper()
	a.check(t, "", "-c")
	checkStagedPrintFailure(t, a)
}

func checkStagedPrintFailure(t *testing.T, a bodyApp) {
	t.Helper()
	generated, err := os.ReadFile(stagedC(a.app))
	if err != nil {
		t.Fatal(err)
	}
	// Fail exactly one write. Later writes would succeed, making a missing early return visible.
	const inject = `#include <stdio.h>
#include <stdlib.h>
static int attempts;
#define printf(...) (++attempts == atoi(getenv("FAIL_AT")) ? -1 : fprintf(stdout, __VA_ARGS__))
`
	if err := os.WriteFile("probe.c", append([]byte(inject), generated...), 0600); err != nil {
		t.Fatal(err)
	}
	exe := filepath.Join(t.TempDir(), "probe.exe")
	if out, err := exec.Command("cc", "-std=c11", "probe.c", "-o", exe).CombinedOutput(); err != nil {
		t.Fatalf("cc: %v %s", err, out)
	}
	for i, want := range []string{"41\n7\n41\n", "", "41\n", "41\n7\n"} {
		cmd := exec.Command(exe)
		cmd.Env = append(os.Environ(), fmt.Sprintf("FAIL_AT=%d", i))
		got, err := cmd.CombinedOutput()
		if cmd.ProcessState == nil || cmd.ProcessState.ExitCode() != min(i, 1) || string(got) != want {
			t.Errorf("failure at %d: %q %v, want %q and exit %d", i, got, err, want, min(i, 1))
		}
	}
}

func TestBodyDriverRejectedRebuild(t *testing.T) {
	a := newBodyApp(t, "x = 11\ndebug(x)\ndebug(13)")
	a.build(t, "11\n13\n")
	before, err := os.ReadFile(a.exe)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(stagedC(a.app)); err != nil {
		t.Fatal(err)
	}
	a.source(t, "debug(8)\ndebug(9223372036854775808)\ndebug(9)")
	a.check(t, "app.tup:3:7: CGEN_UNSUPPORTED: integer literal does not fit internal.I64")
	noBodyFile(t, stagedC(a.app))
	if after, err := os.ReadFile(a.exe); err != nil || !bytes.Equal(before, after) {
		t.Fatalf("failed rebuild changed executable: %v", err)
	}
	if out, err := exec.Command(a.exe).Output(); err != nil || string(out) != "11\n13\n" {
		t.Fatalf("prior executable: %q %v", out, err)
	}
}
