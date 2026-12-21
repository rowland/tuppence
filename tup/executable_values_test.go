package main

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
)

const identityProgram = `identity = fn(x: Int) Int { x }
main = fx() _ {
 a = identity(42)
 b = identity(a)
 debug(b)
}
`

func executableFixture(t *testing.T, src, provider string) bodyApp {
	t.Helper()
	a := newBodyApp(t, "debug(0)")
	if err := os.WriteFile(a.app+".tup", []byte(src), 0600); err != nil {
		t.Fatal(err)
	}
	if provider != "" {
		if err := os.WriteFile(filepath.Join(filepath.Dir(a.app), "provider.tup"), []byte(provider), 0600); err != nil {
			t.Fatal(err)
		}
	}
	return a
}

func TestExecutableValues(t *testing.T) {
	for _, tc := range []struct{ name, src, provider, want string }{
		{"identity", identityProgram, "", "42\n"},
		{"forward-and-reuse", `main = fx() _ {
 x = relay(-17)
 debug(x)
 debug(42)
 debug(x)
}
relay = fn(n: Int) Int {
 a = identity(n)
 identity(a)
}
identity = fn(n: Int) Int { n }
`, "", "-17\n42\n-17\n"},
		{"named", `second = fn(a: Int, b: Int) Int { b }
main = fx() _ {
 a = second(b: 7, a: 9)
 b = second(a, -3)
 debug(a)
 debug(b)
}
`, "", "7\n-3\n"},
		{"qualified", `lib = import("provider")
main = fx() _ {
 a = lib.identity(33)
 debug(a)
}
`, "identity: fn(x: Int) Int { x }\n", "33\n"},
		{"effect-once", `trace = fx(x: Int) Int {
 debug(x)
 x
}
main = fx() _ {
 a = trace(13)
 debug(99)
 debug(a)
 debug(a)
}
`, "", "13\n99\n13\n13\n"},
		{"limits", `identity = fn(n: Int) Int { n }
main = fx() _ {
 x = identity(-9223372036854775808)
 y = identity(9223372036854775807)
 debug(x)
 debug(y)
}
`, "", "-9223372036854775808\n9223372036854775807\n"},
		{"nested", `identity = fn(n: Int) Int { n }
main = fx() _ { debug(identity(identity(-42))) }
`, "", "-42\n"},
		{"ordered-effects", `trace = fx(n: Int) Int {
 debug(n)
 n
}
first = fn(a: Int, b: Int) Int { a }
main = fx() _ {
 debug(first(b: trace(9), a: trace(11)))
}
`, "", "9\n11\n11\n"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			a := executableFixture(t, tc.src, tc.provider)
			for _, flag := range []string{"-s", "-t", "-c"} {
				a.check(t, "", flag)
				noBodyFile(t, a.exe)
				if flag != "-c" {
					noBodyFile(t, stagedC(a.app))
				}
			}
			src, err := os.ReadFile(stagedC(a.app))
			if err != nil || len(src) == 0 {
				t.Fatalf("generated C: %v", err)
			}
			if tc.name == "identity" && bytes.Count(src, []byte("= tu_fn_")) != 2 {
				t.Fatalf("expected two native helper calls:\n%s", src)
			}
			a.build(t, tc.want)
			again, err := os.ReadFile(stagedC(a.app))
			if err != nil || !bytes.Equal(src, again) {
				t.Fatalf("non-deterministic emission: %v", err)
			}
		})
	}
}

func TestExecutableValuesAlias(t *testing.T) {
	checkEmbedded(t, `trace = fx(x: Int) Int {
 debug(x)
 x
}
main = fx() _ {
 a = trace(13)
 b = a
 c = b
 debug(99)
 debug(add(a, c))
 debug(c.add(b))
 other = trace(5)
 alias = other
 debug(sub(c, alias))
 debug(sub(alias, c))
}
`, "13\n99\n26\n26\n5\n8\n-8\n")
}

func TestExecutableValuesEmbedded(t *testing.T) {
	checkEmbedded(t, identityProgram, "42\n")
}

func TestEmbeddedAddition(t *testing.T) {
	checkEmbedded(t, `main = fx() _ { debug(add(20, 22)) }`, "42\n")
}

func TestEmbeddedAdditionComposition(t *testing.T) {
	checkEmbedded(t, `tap = fx(x: Int) Int {
 debug(x)
 x
}
sum = fn(x: Int, y: Int) Int { add(x, y) }
main = fx() _ {
 n = add(b: tap(22), a: tap(20))
 debug(add(n, n))
 debug(sum(9223372036854775807, 1))
 debug(sum(-9223372036854775808, -1))
}`, "22\n20\n84\n-9223372036854775808\n9223372036854775807\n")
}

func TestEmbeddedAdditionIdentity(t *testing.T) {
	checkEmbedded(t, `add = fn(a: Int, b: Int) Int { b }
twice = fn(x: Int) Int { internal.add(x.0, x.0) }
main = fx() _ {
 debug(add(20, 22))
 debug(twice(21))
}`, "22\n42\n")
}

func TestEmbeddedArithmetic(t *testing.T) {
	for _, tc := range []struct{ name, body, want string }{
		{"sub", `debug(sub(b: tap(8), a: tap(50)))
 debug(sub(-9223372036854775808, 1))`, "8\n50\n42\n9223372036854775807\n"},
		{"mul", `debug(mul(b: tap(-6), a: tap(-7)))
 debug(mul(9223372036854775807, 2))`, "-6\n-7\n42\n-2\n"},
		{"div", `debug(div(b: tap(5), a: tap(-17)))
 debug(div(17, -5))
 debug(div(-17, -5))
 debug(div(17, 0))
 debug(div(-9223372036854775808, -1))`, "5\n-17\n-3\n-3\n3\n0\n-9223372036854775808\n"},
		{"mod", `debug(mod(b: tap(5), a: tap(-17)))
 debug(mod(17, -5))
 debug(mod(-17, -5))
 debug(mod(17, 0))
 debug(mod(-9223372036854775808, -1))`, "5\n-17\n-2\n2\n-2\n0\n0\n"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			checkEmbedded(t, `tap = fx(x: Int) Int {
 debug(x)
 x
}
main = fx() _ {
 `+tc.body+`
}`, tc.want)
		})
	}
}

func TestEmbeddedArithmeticComposition(t *testing.T) {
	checkEmbedded(t, `reverse = fn(x: Int, y: Int) Int { internal.sub(y.0, x.0) }
twice_second = fn(x: Int, y: Int) Int { internal.add(y.0, y.0) }
main = fx() _ {
 n = reverse(2, 23)
 debug(add(mul(div(n, 3), 6), mod(n, 7)))
 debug(sub(twice_second(9, n), n))
}`, "42\n21\n")
}

// Explicit output paths let embedded-core tests run concurrently. Tests of
// default output placement still use newBodyApp and its private working dir.
func embeddedFixture(t *testing.T, src string) bodyApp {
	t.Helper()
	a := bodyApp{app: filepath.Join(t.TempDir(), "app"), exe: filepath.Join(t.TempDir(), "app")}
	if runtime.GOOS == "windows" {
		a.exe += ".exe"
	}
	if err := os.WriteFile(a.app+".tup", []byte(src), 0600); err != nil {
		t.Fatal(err)
	}
	return a
}

func checkEmbedded(t *testing.T, src, want string) {
	t.Helper()
	t.Parallel()
	a := embeddedFixture(t, src)
	if _, err := exec.LookPath("cc"); err != nil {
		t.Skip(err)
	}
	var stderr bytes.Buffer
	if status := run([]string{"-o", a.exe, a.app}, &stderr); status != 0 || stderr.Len() != 0 {
		t.Fatalf("build: %d %s", status, stderr.String())
	}
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	if got, err := exec.CommandContext(ctx, a.exe).CombinedOutput(); err != nil || string(got) != want {
		if ctx.Err() != nil {
			t.Fatalf("run: %v", ctx.Err())
		}
		t.Fatalf("run: %q %v", got, err)
	}
}

func TestExecutableValuesReject(t *testing.T) {
	for _, tc := range []struct{ name, expr string }{
		{"wrong-arity", "identity(1, 2)"}, {"bad-type", `identity("wrong")`}, {"bad-nested", "identity(missing(1))"}, {"overflow", "identity(9223372036854775808)"}, {"unknown-use", "identity(unbound)"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			src := strings.Replace(identityProgram, "identity(42)", tc.expr, 1)
			a := executableFixture(t, src, "")
			a.check(t, "", "-s")
			var err bytes.Buffer
			if status := run([]string{"-prolog", a.core, "-c", a.app}, &err); status != 1 || !strings.Contains(err.String(), "app.tup:") {
				t.Fatalf("%s: %d %s", tc.expr, status, err.String())
			}
			noBodyFile(t, stagedC(a.app))
			noBodyFile(t, a.exe)
		})
	}
}

func TestExecutableValuesChain(t *testing.T) {
	const n = 48
	var s strings.Builder
	s.WriteString("identity = fn(x: Int) Int { x }\nmain = fx() _ {\nv0 = identity(-7)\n")
	for i := 1; i < n; i++ {
		fmt.Fprintf(&s, "v%d = identity(v%d)\n", i, i-1)
	}
	fmt.Fprintf(&s, "debug(v%d)\ndebug(v0)\n}\n", n-1)
	a := executableFixture(t, s.String(), "")
	a.build(t, "-7\n-7\n")
}
