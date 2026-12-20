package compiler

import (
	"github.com/rowland/tuppence/tup/ir"
	"testing"
)

// Equal bytes alone cannot tell a selected declaration from implicit append.
func TestCoreAppendSelection(t *testing.T) {
	p, _ := executableFixture(t, map[string]string{"app.tup": `main = fx() _ { debug(1) }`})
	var seen int
	var selected ir.FunctionID
	for _, f := range p.Functions {
		d, _ := p.Declarations.Find(f.Declaration)
		if d.Name != "format_int" {
			continue
		}
		l, ok := p.LoopBody(f.ID, f.Parameters[1].Type)
		if !ok {
			t.Fatal("missing formatter loop")
		}
		for stage := l; stage != nil; stage = stage.Next {
			for _, step := range stage.Step {
				for _, op := range step.Operations {
					s := op.Shift
					if s == nil {
						continue
					}
					provider, found := p.Functions.Find(s.Callee)
					decl, _ := p.Declarations.Find(provider.Declaration)
					impl, valid := p.IntrinsicImplementation(s.Callee)
					if !found || provider.Generic || decl.Name != "shl" || !valid || !impl.Signature.IsAppend() || provider.Result != s.Result || (selected.Valid() && selected != s.Callee) {
						t.Fatalf("wrong append provider: %+v", s)
					}
					selected = s.Callee
					seen++
				}
			}
		}
	}
	if seen != 2 {
		t.Fatalf("expected both formatter stages to use concrete append, got %d", seen)
	}
}
