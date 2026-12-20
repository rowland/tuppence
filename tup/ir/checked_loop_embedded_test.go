package ir_test

import (
	"os"
	"testing"

	"github.com/rowland/tuppence/tup/compiler"
	"github.com/rowland/tuppence/tup/ir"
)

func TestCheckedLoopEmbedded(t *testing.T) {
	for _, tc := range []struct {
		name, src string
		slots     int
	}{
		{"down", `down = fn(x: Int) Int { for n = x; n > 0 { n - 1 } }
main = fx() {
 debug(down(-3))
 debug(down(0))
 debug(down(5))
}`, 1},
		{"rotate", `rotate = fn(x: Int, y: Int, k: Int) Int {
 first, _, _ = for a, b, n = (x, y, k); n > 0 { (b, a, n - 1) }
 first
}
main = fx() {
 debug(rotate(11, 22, 0))
 debug(rotate(11, 22, 1))
 debug(rotate(11, 22, 2))
}`, 3},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			if err := os.WriteFile(dir+"/app.tup", []byte(tc.src), 0600); err != nil {
				t.Fatal(err)
			}
			g, err := compiler.Load(ir.CompilationTarget{
				OS: "linux", Architecture: "amd64", PrimaryPath: dir + "/app",
				ModuleRoots: ir.ModuleResolutionConfig{ProgramRoot: dir},
				PrologPaths: []string{compiler.DefaultProlog}, PrologExclusions: []string{compiler.DefaultProlog},
			})
			if err != nil {
				t.Fatal(err)
			}
			p, r, err := g.Check()
			if err != nil || len(r.Diagnostics) != 0 || !p.Valid() {
				t.Fatal(err, r.Formatted)
			}
			for _, f := range p.Functions {
				d, _ := p.Declarations.Find(f.Declaration)
				if d.Name != tc.name {
					continue
				}
				l, ok := p.LoopBody(f.ID, f.Result)
				if !ok || len(l.Initial) != tc.slots || l.Result != 0 {
					t.Fatal("missing embedded checked loop", l)
				}
				cond := l.Condition.Operations[0]
				step := l.Step[tc.slots-1].Operations[0]
				for id, want := range map[ir.FunctionID]string{cond.Plan.Function: "gt?", step.Plan.Function: "sub", l.Truth.Predicate: "true?"} {
					target, _ := p.Functions.Find(id)
					decl, _ := p.Declarations.Find(target.Declaration)
					if decl.Name != want || decl.Scope == d.Scope {
						t.Fatal(decl)
					}
				}
				t.Logf("%s=%d slots=%d gt?=%d sub=%d true?=%d", tc.name, f.ID, len(l.Initial), cond.Plan.Function, step.Plan.Function, l.Truth.Predicate)
				return
			}
			t.Fatal("missing function")
		})
	}
}
