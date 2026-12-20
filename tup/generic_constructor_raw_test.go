package main

import (
	"os"
	"os/exec"
	"testing"

	"github.com/rowland/tuppence/tup/compiler"
	"github.com/rowland/tuppence/tup/ir"
)

func TestGenericConstructionStaleSource(t *testing.T) {
	dir := t.TempDir()
	target := ir.CompilationTarget{
		OS: "linux", Architecture: "amd64", PrimaryPath: dir + "/app",
		ModuleRoots: ir.ModuleResolutionConfig{ProgramRoot: dir},
		PrologPaths: []string{compiler.DefaultProlog}, PrologExclusions: []string{compiler.DefaultProlog},
	}
	// Keep main's entire source digest identical across both graphs.
	if err := os.WriteFile(target.PrimaryPath+".tup", []byte(`use = fn(x: Int) Int { build(x) }
main = fx() { debug(use(7)) }`), 0600); err != nil {
		t.Fatal(err)
	}
	load := func(value string) *compiler.Graph {
		src := `build[t] = fn(x: t) t { t(` + value + `) }`
		if err := os.WriteFile(target.PrimaryPath+".helper.tup", []byte(src), 0600); err != nil {
			t.Fatal(err)
		}
		g, err := compiler.Load(target)
		if err != nil {
			t.Fatal(err)
		}
		return g
	}
	g := load("1")
	p, report, err := g.Check()
	if err != nil || len(report.Diagnostics) != 0 {
		t.Fatal(err, report.Formatted)
	}
	if _, err := compiler.LowerExecutable(p, g); err != nil {
		t.Fatal(err)
	}
	if _, err := compiler.LowerExecutable(p, load("2")); err == nil {
		t.Fatal("accepted a different constructor literal at the same position")
	}
}

func TestGenericConstructionRaw(t *testing.T) {
	if _, err := exec.LookPath("cc"); err != nil {
		t.Skip(err)
	}
	for _, tc := range []struct{ name, body, want string }{
		{"direct", "t(0)", "0\n"},
		{"owned", "t.new(42)", "42\n"},
		{"owned local", "v = t.new(-19)\n v", "-19\n"},
		{"local", "zero = t(-17)\n zero", "-17\n"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			a := executableFixture(t, `Count = Int
use = fn(x: Count) Count { build(x) }
build[t] = fn(x: t) t { `+tc.body+` }
main = fx() { debug(use(7)) }
`, "")
			a.check(t, "")
			if out, err := exec.Command(a.exe).CombinedOutput(); err != nil || string(out) != tc.want {
				t.Fatalf("%q %v", out, err)
			}
		})
	}
}
