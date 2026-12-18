package compiler

import (
	"fmt"
	"github.com/rowland/tuppence/tup/ir"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// App imports m flat providers. Vary nominal diversity at fixed function
// count or redistribute exactly the same declarations across providers.
func inventoryTarget(t testing.TB, m, k, n, uses int, effects bool) ir.CompilationTarget {
	dir := t.TempDir()
	target := ir.CompilationTarget{OS: "linux", Architecture: "amd64", PrimaryPath: filepath.Join(dir, "app"), ModuleRoots: ir.ModuleResolutionConfig{ProgramRoot: dir}}
	var app strings.Builder
	write := func(name, src string) {
		if err := os.WriteFile(filepath.Join(dir, name+".tup"), []byte(src), 0600); err != nil {
			t.Fatal(err)
		}
	}
	for j := 0; j < m; j++ {
		name := fmt.Sprintf("lib%d", j)
		fmt.Fprintf(&app, "%s = import(%q)\n", name, name)
		var b strings.Builder
		for i := j; i < k; i += m {
			fmt.Fprintf(&b, "Word%d: type(internal.I64)\n", i)
		}
		for i := j; i < n; i += m {
			fmt.Fprintf(&b, "keep%d: fn(x: Word%d) Word%d { x }\n", i, i%k, i%k)
		}
		write(name, b.String())
	}
	kind := "fn"
	if effects {
		kind = "fx"
	}
	app.WriteString("Local = type(internal.I64)\ntake = " + kind + "(x: Local) Local { x }\nrun = " + kind + "(x: Local) Local { " + strings.Repeat("take(x)\n", uses-1) + "take(x) }\n")
	write("app", app.String())
	return target
}
func inventoryVerify(t testing.TB, p ir.IndexedProgram, m, k, n, uses int) {
	if !p.Valid() || len(p.Modules) != m+1 || len(p.Functions) != n+2 || len(p.Calls) != uses || len(p.Types) != k+1 {
		t.Fatalf("m=%d f=%d c=%d t=%d", len(p.Modules), len(p.Functions), len(p.Calls), len(p.Types))
	}
	types := map[ir.TypeID]string{}
	for _, v := range p.Types {
		d, _ := p.Declarations.Find(v.Declaration)
		types[v.ID] = d.Name
	}
	seen := map[int]bool{}
	var take ir.FunctionID
	for _, f := range p.Functions {
		d, _ := p.Declarations.Find(f.Declaration)
		if d.Name == "take" {
			take = f.ID
		}
		if !strings.HasPrefix(d.Name, "keep") {
			continue
		}
		var i int
		_, err := fmt.Sscanf(d.Name, "keep%d", &i)
		if err != nil || i < 0 || i >= n || seen[i] || len(f.Parameters) != 1 || f.Parameters[0].Type != f.Result || types[f.Result] != fmt.Sprintf("Word%d", i%k) {
			t.Fatal(d.Name, f.Result)
		}
		scope, _ := p.Scopes.Find(d.Scope)
		mod, _ := p.Modules.Find(scope.Module)
		typ, _ := p.Types.Find(f.Result)
		if mod.Name != fmt.Sprintf("lib%d", i%m) || typ.HomeModule != mod.ID || !d.Exported {
			t.Fatal(d, mod)
		}
		seen[i] = true
	}
	q := p.Query()
	for _, call := range p.Calls {
		if ids := q.FindCallCandidates(call); len(seen) != n || !take.Valid() || len(ids) != 1 || ids[0] != take {
			t.Fatal(len(seen), ids)
		}
	}
}
func BenchmarkInventory(b *testing.B) {
	for _, axis := range []string{"types", "modules", "joint", "uses"} {
		for _, size := range []int{1, 8, 32, 64, 128, 256} {
			uses := 1
			if axis == "uses" {
				uses = size
			}
			m, k, n := 1, size, 256
			if axis == "modules" {
				m, k = size, 256
			} else if axis == "uses" {
				m, k = 8, 256
			}
			if axis == "joint" {
				m, n = size, size
			}
			b.Run(fmt.Sprintf("%s/%d", axis, size), func(b *testing.B) {
				target := inventoryTarget(b, m, k, n, uses, axis == "uses")
				g := scaleLoad(b, target)
				p := scaleCheck(b, g)
				inventoryVerify(b, p, m, k, n, uses)
				b.Run("Load", func(b *testing.B) {
					var last *Graph
					for b.Loop() {
						last = scaleLoad(b, target)
					}
					if len(last.Order) != m+1 {
						b.Fatal(last.Order)
					}
				})
				b.Run("Check", func(b *testing.B) {
					var last ir.IndexedProgram
					for b.Loop() {
						last = scaleCheck(b, g)
					}
					inventoryVerify(b, last, m, k, n, uses)
				})
				b.Run("Valid", func(b *testing.B) {
					for b.Loop() {
						if !p.Valid() {
							b.Fatal("invalid")
						}
					}
				})
			})
		}
	}
}
