package compiler

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/rowland/tuppence/tup/ir"
)

// Vary the declaration inventory, not the call count, overload count, scope
// depth or conversions. Keep construction and validation out of the query.
func BenchmarkUnrelatedFunctions(b *testing.B) {
	for _, n := range []int{0, 64, 256, 1024, 2048} {
		b.Run(fmt.Sprintf("extra=%d", n), func(b *testing.B) {
			p := scaleCheck(b, unrelatedGraph(b, n))
			if !p.Valid() || len(p.Functions) != n+2 || len(p.Calls) != 1 || p.Calls[0].Name != "take" {
				b.Fatalf("invalid fixture: %d functions, %d calls", len(p.Functions), len(p.Calls))
			}
			call := p.Calls[0]
			var want ir.FunctionID
			for _, fn := range p.Functions {
				if decl, ok := p.Declarations.Find(fn.Declaration); ok && decl.Name == "take" {
					want = fn.ID
				}
			}
			if !want.Valid() {
				b.Fatal("missing take declaration")
			}
			b.ReportAllocs()
			for b.Loop() {
				got := p.FindCallCandidates(call)
				if len(got) != 1 || got[0] != want {
					b.Fatalf("got %v, want [%v]", got, want)
				}
			}
		})
	}
}

func unrelatedGraph(b testing.TB, n int) *Graph {
	dir := b.TempDir()
	target := ir.CompilationTarget{OS: "linux", Architecture: "amd64", PrimaryPath: filepath.Join(dir, "app"), ModuleRoots: ir.ModuleResolutionConfig{ProgramRoot: dir}}
	var src strings.Builder
	src.WriteString("Word = type(internal.I64)\n")
	for i := 0; i < n; i++ {
		fmt.Fprintf(&src, "other%d = fn(x: Word) Word { x }\n", i)
	}
	src.WriteString("take = fn(x: Word) Word { x }\nrun = fn(x: Word) Word { take(x) }\n")
	if err := os.WriteFile(target.PrimaryPath+".tup", []byte(src.String()), 0600); err != nil {
		b.Fatal(err)
	}
	return scaleLoad(b, target)
}
