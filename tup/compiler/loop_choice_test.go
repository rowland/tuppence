package compiler

import (
	"os"
	"slices"
	"testing"

	"github.com/rowland/tuppence/tup/ir"
)

func TestStringLoopChoiceSSA(t *testing.T) {
	src, err := os.ReadFile("../testdata/loop_choice.tup")
	if err != nil {
		t.Fatal(err)
	}
	p, g := executableFixture(t, map[string]string{"app.tup": string(src)})
	prog, err := LowerExecutable(p, g)
	if err != nil {
		t.Fatal(err)
	}
	if err := ir.VerifySSA(prog); err != nil {
		t.Fatal(err)
	}
	for _, f := range prog.Functions {
		fn, _ := p.Functions.Find(f.ID)
		d, _ := p.Declarations.Find(fn.Declaration)
		if d.Name != "convert" {
			continue
		}
		loop, ok := p.LoopBody(fn.ID, prog.I64)
		if !ok || len(loop.Prefix) != 4 || len(f.Blocks) < 5 {
			t.Fatal("missing conversion loop")
		}
		comparison := loop.Prefix[2].Value.Operations[0]
		ops := loop.Prefix[3].Value.Operations
		if len(ops) != 3 || ops[1].Choice == nil {
			t.Fatal(ops)
		}
		entry, yes, no, join := f.Blocks[0], f.Blocks[1], f.Blocks[2], f.Blocks[3]
		if len(entry.Instructions) != 5 || len(join.Parameters) != 1 || len(join.Instructions) < 2 {
			t.Fatal(entry, join)
		}
		x, base := entry.Parameters[0].ID, entry.Parameters[1].ID
		zero, cmp, width, test := entry.Instructions[0], entry.Instructions[2], entry.Instructions[3], entry.Instructions[4]
		checkCall := func(i ir.SSAInstruction, id ir.FunctionID, name string, args ...ir.SSAValueID) {
			t.Helper()
			target, _ := p.Functions.Find(id)
			decl, _ := p.Declarations.Find(target.Declaration)
			if i.Op != ir.SSACall || i.Callee != id || decl.Name != name || !slices.Equal(i.Args, args) {
				t.Fatalf("want %s %v, got %+v", name, args, i)
			}
		}
		if zero.Op != ir.SSAConstI64 || zero.Integer != 0 || entry.Branch == nil || entry.Branch.Condition != test.Result.ID ||
			entry.Branch.True.Target != yes.ID || entry.Branch.False.Target != no.ID {
			t.Fatal(entry)
		}
		checkCall(cmp, comparison.Plan.Function, "lt?", x, zero.Result.ID)
		checkCall(width, ops[0].Plan.Function, "max_digits", x, base)
		checkCall(test, ops[1].Choice.Truth.Predicate, "true?", cmp.Result.ID)
		for j, arm := range []ir.SSABlock{yes, no} {
			if len(arm.Instructions) != 1 || arm.Instructions[0].Op != ir.SSAConstI64 || arm.Instructions[0].Integer != int64(1-j) ||
				arm.Jump == nil || arm.Jump.Target != join.ID || !slices.Equal(arm.Jump.Args, []ir.SSAValueID{arm.Instructions[0].Result.ID}) {
				t.Fatal(arm)
			}
		}
		add := join.Instructions[0]
		checkCall(add, ops[2].Plan.Function, "add", width.Result.ID, join.Parameters[0].ID)
		reserves := 0
		for _, block := range f.Blocks {
			for _, op := range block.Instructions {
				if op.Op == ir.SSAReserveBytes {
					if !slices.Equal(op.Args, []ir.SSAValueID{add.Result.ID}) || block.Jump == nil || block.Jump.Args[0] != op.Result.ID {
						t.Fatal(block)
					}
					reserves++
				}
			}
		}
		if reserves != 2 {
			t.Fatalf("got %d reservations", reserves)
		}
		return
	}
	t.Fatal("missing convert")
}
