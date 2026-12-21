package compiler

import (
	"github.com/rowland/tuppence/tup/ir"
	"testing"
)

const loopAliasSource = `keep = fn(x: Int) Int { x }
combine = fn(x: Int, y: Int) Int { x + y }
check = fn(n: Int) Int {
 seed = keep(n)
 start = seed
 s, _ = for total, i = (start,n); i > 0 {
  a = keep(i)
  b = a
  c = combine(a,b)
  (total + c,i - 1)
 }
 s
}
main = fx() _ { debug(check(3)) }`

func TestLoopAliasSSA(t *testing.T) {
	p, g := executableFixture(t, map[string]string{"app.tup": loopAliasSource})
	prog, err := LowerExecutable(p, g)
	if err != nil {
		t.Fatal(err)
	}
	if err := ir.VerifySSA(prog); err != nil {
		t.Fatal(err)
	}
	for _, fn := range prog.Functions {
		target, _ := p.Functions.Find(fn.ID)
		decl, _ := p.Declarations.Find(target.Declaration)
		if decl.Name != "check" {
			continue
		}
		var seed, step ir.SSAValueID
		var uses int
		for i, block := range fn.Blocks {
			for _, op := range block.Instructions {
				if op.Op != ir.SSACall {
					continue
				}
				f, _ := p.Functions.Find(op.Callee)
				name, _ := p.Declarations.Find(f.Declaration)
				switch name.Name {
				case "keep":
					switch i {
					case 0:
						if seed != 0 {
							t.Fatal("repeated seed")
						}
						seed = op.Result.ID
					case 2:
						if step != 0 {
							t.Fatal("repeated step")
						}
						step = op.Result.ID
					default:
						t.Fatal("producer in wrong block", block.ID)
					}
				case "combine":
					uses++
					if i != 2 || step == 0 || len(op.Args) != 2 || op.Args[0] != step || op.Args[1] != step {
						t.Fatalf("expected two reads of step %d, got %v", step, op.Args)
					}
				}
			}
		}
		if seed == 0 || step == 0 || seed == step || uses != 1 {
			t.Fatal(seed, step, uses)
		}
		return
	}
	t.Fatal("missing loop")
}
