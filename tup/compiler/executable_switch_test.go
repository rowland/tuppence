package compiler

import (
	"testing"

	"github.com/rowland/tuppence/tup/ir"
)

func TestMaxDigitsSSA(t *testing.T) {
	t.Parallel()
	p, g := executableFixture(t, map[string]string{"app.tup": `capacity = fn(x: Int, base: Int) Int {
 max_digits(x, base)
}
width = fn(x: Int, base: Int) Int {
 zero = x - x
 neg = x < zero
 max_digits(x, base) + if neg { 1 } else { 0 }
}
main = fx() {
 debug(capacity(1, 2))
 debug(width(-1, 10))
 debug(max_digits(Int(7)))
}`})
	prog, err := LowerExecutable(p, g)
	if err != nil {
		t.Fatal(err)
	}
	if err := ir.VerifySSA(prog); err != nil {
		t.Fatal(err)
	}
	var helper ir.FunctionID
	for _, f := range p.Functions {
		d, _ := p.Declarations.Find(f.Declaration)
		if d.Name == "max_digits" && f.Generic {
			helper = f.ID
		}
	}
	if !helper.Valid() {
		t.Fatal("missing generic declaration")
	}
	var instances, uses int
	for _, f := range prog.Functions {
		if f.ID == helper {
			instances++
			args := f.Blocks[0].Parameters
			if len(args) != 2 || args[0].Type != prog.I64 || args[1].Type != prog.I64 || f.Result != prog.I64 || f.Blocks[0].Branch == nil {
				t.Fatal("missing concrete integer switch")
			}
		}
		for _, block := range f.Blocks {
			for _, op := range block.Instructions {
				if op.Op == ir.SSACall && op.Callee == helper {
					uses++
				}
			}
		}
	}
	if instances != 1 || uses != 3 {
		t.Fatalf("got %d instances for %d calls", instances, uses)
	}
	if !executableSourceMatches(p, g) {
		t.Fatal("lowering mutated the source or checked generic declaration")
	}
}
