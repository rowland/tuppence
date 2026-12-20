package compiler

import (
	"os"
	"strings"
	"testing"

	"github.com/rowland/tuppence/tup/ir"
)

func TestDependentLoopTerminalConditionalSSA(t *testing.T) {
	src, err := os.ReadFile("../testdata/loop_choice.tup")
	if err != nil {
		t.Fatal(err)
	}
	text := strings.Replace(string(src), "String(ordered)", `value = String(ordered)
    if neg { "!" + value } else { value }`, 1)
	p, g := executableFixture(t, map[string]string{"app.tup": text})
	prog, err := LowerExecutable(p, g)
	if err != nil {
		t.Fatal(err)
	}
	if err := ir.VerifySSA(prog); err != nil {
		t.Fatal(err)
	}
	for _, f := range prog.Functions {
		loop, ok := p.LoopBody(f.ID, prog.I64)
		if !ok || loop.Next == nil || loop.Next.Branch == nil {
			continue
		}
		blocks := f.Blocks
		end := len(blocks)
		exit, yes, no, join := blocks[end-4], blocks[end-3], blocks[end-2], blocks[end-1]
		entry := blocks[0].Instructions
		first := entry[len(entry)-1]
		pack, test := exit.Instructions[0], exit.Instructions[1]
		if pack.Op != ir.SSAPackBytes || test.Callee != loop.Next.Branch.Truth.Predicate || first.Callee != test.Callee || first.Args[0] != test.Args[0] || exit.Branch.Condition != test.Result.ID || exit.Branch.True.Target != yes.ID || exit.Branch.False.Target != no.ID {
			t.Fatal(exit)
		}
		concat := yes.Instructions[len(yes.Instructions)-1]
		if concat.Op != ir.SSAConcatBytes || concat.Args[1] != pack.Result.ID || len(no.Instructions) != 0 || yes.Jump.Args[0] != concat.Result.ID || no.Jump.Args[0] != pack.Result.ID || yes.Jump.Target != join.ID || no.Jump.Target != join.ID || join.Return.Value != join.Parameters[0].ID {
			t.Fatal(yes, no, join)
		}
		// The true arm's concat cannot supply the false edge, even at the same type.
		no.Jump.Args[0] = concat.Result.ID
		if err := ir.VerifySSA(prog); err == nil {
			t.Fatal("accepted non-dominating value")
		}
		return
	}
	t.Fatal("missing terminal branch")
}
