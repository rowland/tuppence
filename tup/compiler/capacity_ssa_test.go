package compiler

import (
	"github.com/rowland/tuppence/tup/ir"
	"testing"
)

func TestStringLoopCapacitySSA(t *testing.T) {
	const source = `collect = fn(n: Int, initial: Int) String {
    text = "AB"
    cap = initial + 1
    _, result = for j, out = (0, array(Byte, cap)); j < n {
        pos = j + 0
        b = text[pos] || { return "!" }
        (j + 1, out << b)
    }
    String(result)
}
read = fn(text: String, i: Int) Int {
    b = text[i] || { return -1 }
    int(b)
}
main = fx() _ { debug(read(collect(2, 0), 1)) }`
	p, g := executableFixture(t, map[string]string{"app.tup": source})
	program, err := LowerExecutable(p, g)
	if err != nil {
		t.Fatal(err)
	}
	if err := ir.VerifySSA(program); err != nil {
		t.Fatal(err)
	}
	count := 0
	for _, fn := range program.Functions {
		entry := fn.Blocks[0]
		var capacity ir.SSAValueID
		for _, block := range fn.Blocks {
			for _, op := range block.Instructions {
				if block.ID == entry.ID && op.Op == ir.SSACall && len(op.Args) == 2 && len(entry.Parameters) == 2 && op.Args[0] == entry.Parameters[1].ID {
					capacity = op.Result.ID
				}
				if op.Op == ir.SSAReserveBytes {
					count++
					header := fn.Blocks[1]
					exit := fn.Blocks[len(fn.Blocks)-1]
					if entry.Jump == nil || entry.Jump.Target != header.ID || entry.Jump.Args[1] != op.Result.ID ||
						header.Branch == nil || header.Branch.False.Target != exit.ID || len(exit.Instructions) != 1 {
						t.Fatalf("unexpected loop edges: %+v", fn.Blocks)
					}
					pack := exit.Instructions[0]
					if pack.Op != ir.SSAPackBytes || pack.Args[0] != header.Parameters[1].ID || exit.Return.Value != pack.Result.ID {
						t.Fatalf("normal exit must pack carried array %d: %+v", header.Parameters[1].ID, exit)
					}
					if block.ID != entry.ID || capacity == 0 || op.Args[0] != capacity {
						t.Fatalf("reservation lost computed capacity: %+v", entry)
					}
				}
			}
		}
	}
	if count != 1 {
		t.Fatalf("got %d reservations, want one", count)
	}
}
