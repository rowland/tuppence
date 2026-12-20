package compiler

import (
	"testing"

	"github.com/rowland/tuppence/tup/ir"
)

// Alternatives share a branch body, not copies of the subject or its calls.
func TestSwitchRegionEdges(t *testing.T) {
	p, g := executableFixture(t, map[string]string{"app.tup": `bump = fn(x: Int) Int { x + 1 }
choose = fn(x: Int) Int {
 switch x + 1 {
  2, 8 { bump(x) }
  else { x }
 }
}
main = fx() { debug(choose(7)) }`})
	prog, err := LowerExecutable(p, g)
	if err != nil {
		t.Fatal(err)
	}
	if err := ir.VerifySSA(prog); err != nil {
		t.Fatal(err)
	}
	for _, f := range prog.Functions {
		fn, _ := p.Functions.Find(f.ID)
		decl, _ := p.Declarations.Find(fn.Declaration)
		if decl.Name != "choose" {
			continue
		}
		calls := map[string]int{}
		var matches []ir.SSABlockID
		var subject ir.SSAValueID
		var arm ir.SSABlockID
		for _, b := range f.Blocks {
			if b.Branch != nil {
				matches = append(matches, b.Branch.True.Target)
			}
			for _, ins := range b.Instructions {
				if ins.Op != ir.SSACall {
					continue
				}
				target, _ := p.Functions.Find(ins.Callee)
				d, _ := p.Declarations.Find(target.Declaration)
				calls[d.Name]++
				switch d.Name {
				case "add":
					subject = ins.Result.ID
				case "eq?":
					if subject == 0 || len(ins.Args) != 2 || ins.Args[0] != subject {
						t.Fatal("subject not reused")
					}
				case "bump":
					arm = b.ID
				}
			}
		}
		if calls["add"] != 1 || calls["eq?"] != 2 || calls["bump"] != 1 || len(matches) != 2 || matches[0] != arm || matches[1] != arm {
			t.Fatalf("calls %v, matches %v, arm %v", calls, matches, arm)
		}
		return
	}
	t.Fatal("missing switch function")
}
