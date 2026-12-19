package compiler

import (
	"testing"

	"github.com/rowland/tuppence/tup/ir"
)

func TestGuardSequenceSSA(t *testing.T) {
	const src = `choose = fn(x: Int, base: Int) Int {
 a = x - x
 if base < 2 || base > 16 { return -1 }
 b = a + 1
 if x > a && x < b { return b }
 a
}
main = fx() { debug(choose(0, 2)) }`
	p, g := executableFixture(t, map[string]string{"app.tup": src})
	prog, err := LowerExecutable(p, g)
	if err != nil {
		t.Fatal(err)
	}
	if err := ir.VerifySSA(prog); err != nil {
		t.Fatal(err)
	}
	for _, fn := range prog.Functions {
		bs := fn.Blocks
		if len(bs) != 7 {
			continue
		}
		// Both paths through each short-circuit test agree on where to resume.
		for _, step := range []struct {
			index   int
			yes, no ir.SSABlockID
		}{{0, 3, 2}, {1, 3, 4}, {3, 5, 7}, {4, 6, 7}} {
			br := bs[step.index].Branch
			if br == nil || br.True.Target != step.yes || br.False.Target != step.no {
				t.Fatalf("block %d: %+v", step.index+1, br)
			}
		}
		a := bs[0].Instructions[0].Result.ID
		if bs[3].Instructions[0].Op != ir.SSAConstI64 {
			t.Fatal("expected literal operand on continuation")
		}
		b := bs[3].Instructions[1]
		if b.Op != ir.SSACall || b.Args[0] != a || bs[5].Return.Value != b.Result.ID || bs[6].Return.Value != a {
			t.Fatal("lost definition across guards")
		}
		return
	}
	t.Fatal("missing guard blocks")
}
