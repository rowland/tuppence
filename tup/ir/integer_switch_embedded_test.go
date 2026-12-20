package ir_test

import (
	"os"
	"testing"

	"github.com/rowland/tuppence/tup/compiler"
	"github.com/rowland/tuppence/tup/ir"
)

func TestIntegerSwitchPlanEmbedded(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(dir+"/app.tup", []byte(`mul = fn(x: Int, y: Int) Int { x }
sizeof = fn(x: Int) Int { x }
`), 0600); err != nil {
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
		if d.Name != "max_digits" {
			continue
		}
		e, ok := p.SwitchBody(f.ID, f.Result)
		if !ok {
			t.Fatal("no embedded plan")
		}
		for id, name := range map[ir.FunctionID]string{e.Subject.Operations[1].Plan.Function: "mul", e.Equal: "eq?", e.Truth.Predicate: "true?"} {
			target, _ := p.Functions.Find(id)
			decl, _ := p.Declarations.Find(target.Declaration)
			if decl.Scope != d.Scope || decl.Name != name {
				t.Fatal(decl)
			}
		}
		if len(e.Cases) != 4 || e.Subject.Operations[0].Sizeof != 1 || e.Cases[3].Body.Switch.Cases[3].Body.Operations[0].Integer.IntegerLiteral.Text != "17" {
			t.Fatal(e)
		}
		t.Logf("embedded max_digits=%d Int=%d mul=%d eq?=%d true?=%d", f.ID, f.Result, e.Subject.Operations[1].Plan.Function, e.Equal, e.Truth.Predicate)
		return
	}
	t.Fatal("missing max_digits")
}
