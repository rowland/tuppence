package compiler

import (
	"testing"

	"github.com/rowland/tuppence/tup/ir"
)

func TestComputedGuardSSA(t *testing.T) {
	const src = `choose = fn(x: Int) Int {
 zero = x - x
 if zero > x || x == zero { return zero }
 x
}
main = fx() { debug(choose(6)) }`
	p, g := executableFixture(t, map[string]string{"app.tup": src})
	prog, err := LowerExecutable(p, g)
	if err != nil {
		t.Fatal(err)
	}
	if err := ir.VerifySSA(prog); err != nil {
		t.Fatal(err)
	}
	for _, fn := range prog.Functions {
		if len(fn.Blocks) != 4 {
			continue
		}
		entry, rhs := fn.Blocks[0], fn.Blocks[1]
		if len(entry.Instructions) != 3 || len(rhs.Instructions) != 2 || entry.Instructions[0].Op != ir.SSACall {
			t.Fatalf("expected one producer before both tests: %+v", fn.Blocks)
		}
		zero := entry.Instructions[0].Result.ID
		x := entry.Parameters[0].ID
		lhsArgs, rhsArgs := entry.Instructions[1].Args, rhs.Instructions[0].Args
		if len(lhsArgs) != 2 || len(rhsArgs) != 2 || lhsArgs[0] != zero || lhsArgs[1] != x || rhsArgs[0] != x || rhsArgs[1] != zero || fn.Blocks[2].Return.Value != zero || fn.Blocks[3].Return.Value != x {
			t.Fatalf("guard lost local identity: %+v", fn.Blocks)
		}
		return
	}
	t.Fatal("missing short-circuit guard")
}
