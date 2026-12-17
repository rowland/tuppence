package compiler

import (
	"strings"
	"testing"

	"github.com/rowland/tuppence/tup/ir"
)

func entryBody(t *testing.T, p ir.IndexedProgram) *ir.CheckedBody {
	t.Helper()
	for _, f := range p.Functions {
		d, _ := p.Declarations.Find(f.Declaration)
		if d.Name == "main" && f.StraightLine != nil {
			return f.StraightLine
		}
	}
	t.Fatal("no entry body")
	return nil
}

func TestCheckedBodyPublication(t *testing.T) {
	p := checkPrologBody(t, bodyFixture(t, "local_interleaved"), false)
	b := entryBody(t, p)
	if b.Result != 5 || len(b.Operations) != 5 {
		t.Fatalf("%+v", b)
	}
	for i, pos := range []int{1, 3, 1} {
		op := b.Operations[[]int{1, 3, 4}[i]]
		if op.Uses[0].Definition != pos || op.Plan.Arguments[0].Storage != ir.StorageI64 || op.Call != primaryCalls(p)[i].ID {
			t.Fatal(op)
		}
	}
	if !strings.Contains(p.Dump(), "checked_body ") {
		t.Fatal("missing checked body for interleaved calls")
	}
}
