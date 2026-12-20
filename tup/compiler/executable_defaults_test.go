package compiler

import (
	"strings"
	"testing"

	"github.com/rowland/tuppence/tup/ir"
)

func TestIntegerDefaultSlots(t *testing.T) {
	p, g := executableFixture(t, map[string]string{"app.tup": `lib = import("provider")
main = fx() _ { debug(lib.combine(c: 7, a: 4)) }`, "provider.tup": `combine: fn(a: Int, b: 10, c: Int) Int { a * b + c }`})
	program, err := LowerExecutable(p, g)
	if err != nil {
		t.Fatal(err)
	}
	op := entryBody(t, p).Operations[0]
	for _, f := range program.Functions {
		if f.ID != program.Entry {
			continue
		}
		ins := f.Blocks[0].Instructions
		if len(ins) != 5 || ins[0].Integer != 7 || ins[1].Integer != 4 ||
			ins[2].Op != ir.SSAConstI64 || ins[2].Integer != 10 || ins[2].Origin != op.Origin ||
			ins[3].Op != ir.SSACall || len(ins[3].Args) != 3 ||
			ins[3].Args[0] != ins[1].Result.ID || ins[3].Args[1] != ins[2].Result.ID || ins[3].Args[2] != ins[0].Result.ID {
			t.Fatal(program.Dump())
		}
	}
	// An internally consistent edit still disagrees with the provider source.
	d, _ := p.Defaults.Find(op.Plan.Defaults[0].Default)
	for i := range p.Expressions {
		if p.Expressions[i].ID == d.Expression {
			p.Expressions[i].LiteralText = "11"
		}
	}
	if !p.Valid() {
		t.Fatal("expected consistent mutation")
	}
	if got, err := LowerExecutable(p, g); err == nil || !strings.Contains(err.Error(), "source graph") || len(got.Functions) != 0 {
		t.Fatal(got, err)
	}
}
