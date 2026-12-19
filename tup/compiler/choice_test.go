package compiler

import (
	"github.com/rowland/tuppence/tup/ir"
	"testing"
)

func TestChoiceSSA(t *testing.T) {
	const src = `choose = fn(x: Int, width: Int) Int {
 zero = x - x
 neg = x < zero
 size = width + if neg { 1 } else { 0 }
 size + if neg { 1 } else { 0 }
}
main = fx() { debug(choose(-1, 20)) }`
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
		var comparison ir.SSAValueID
		var previous ir.SSAValueID
		for _, i := range []int{0, 3} {
			b := bs[i]
			join := bs[i+3]
			if b.Branch == nil || len(b.Instructions) < 2 || len(join.Parameters) != 1 || join.Parameters[0].Type != prog.I64 {
				t.Fatalf("missing choice: %+v", bs)
			}
			test := b.Instructions[len(b.Instructions)-1]
			if i == 0 {
				if len(b.Instructions) != 3 {
					t.Fatal("expected subtraction, comparison and truth test")
				}
				comparison = b.Instructions[1].Result.ID
				previous = b.Parameters[1].ID
			} else if len(b.Instructions) != 2 {
				t.Fatal("replayed comparison")
			}
			if test.Op != ir.SSACall || len(test.Args) != 1 || test.Args[0] != comparison || b.Branch.Condition != test.Result.ID || test.Result.Type != prog.Bool {
				t.Fatal("lost shared Boolean")
			}
			for j, edge := range []ir.SSAEdge{b.Branch.True, b.Branch.False} {
				arm := bs[i+j+1]
				if edge.Target != arm.ID || len(arm.Instructions) != 1 || arm.Instructions[0].Op != ir.SSAConstI64 || arm.Instructions[0].Integer != int64(1-j) || arm.Jump == nil || arm.Jump.Target != join.ID || len(arm.Jump.Args) != 1 || arm.Jump.Args[0] != arm.Instructions[0].Result.ID {
					t.Fatal("bad choice edge")
				}
			}
			add := join.Instructions[0]
			if add.Op != ir.SSACall || len(add.Args) != 2 || add.Args[0] != previous || add.Args[1] != join.Parameters[0].ID {
				t.Fatal("lost ordered operands")
			}
			previous = add.Result.ID
		}
		if bs[6].Return.Value != previous {
			t.Fatal("wrong return")
		}
		return
	}
	t.Fatal("missing joined choices")
}
