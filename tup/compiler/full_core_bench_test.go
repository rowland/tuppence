package compiler

import (
	"os"
	"path/filepath"
	"runtime"
	"testing"

	"github.com/rowland/tuppence/tup/ir"
)

// Measure semantic collection and validation separately, excluding parsing.
func BenchmarkFullCore(b *testing.B) {
	dir := b.TempDir()
	app := filepath.Join(dir, "app")
	if err := os.WriteFile(app+".tup", []byte("main = fx() _ { debug(42) }\n"), 0600); err != nil {
		b.Fatal(err)
	}
	g, err := Load(ir.CompilationTarget{OS: runtime.GOOS, Architecture: runtime.GOARCH, PrimaryPath: app, ModuleRoots: ir.ModuleResolutionConfig{ProgramRoot: dir}, PrologPaths: []string{DefaultProlog}, PrologExclusions: []string{DefaultProlog}})
	if err != nil {
		b.Fatal(err)
	}
	check := func(b *testing.B) ir.IndexedProgram {
		p, d, err := g.Check()
		if err != nil || len(d.Diagnostics) != 0 || len(primaryCalls(p)) != 1 {
			b.Fatal(err, d.Formatted)
		}
		return p
	}
	b.Run("Check", func(b *testing.B) {
		for b.Loop() {
			check(b)
		}
	})
	b.Run("Valid", func(b *testing.B) {
		p := check(b)
		for b.Loop() {
			if !p.Valid() {
				b.Fatal("invalid full core")
			}
		}
	})
}
