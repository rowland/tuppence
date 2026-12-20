package compiler

import (
	"github.com/rowland/tuppence/tup/ir"
	"testing"
)

func TestByteUpdateRequiresProvider(t *testing.T) {
	p, g := executableFixture(t, map[string]string{"app.tup": byteArgumentReader + updateLoopSource})
	program, err := LowerExecutable(p, g)
	if err != nil {
		t.Fatal(err)
	}
	l := executableLowerer{p: p, graph: g, program: program}
	for _, f := range p.Functions {
		d, _ := p.Declarations.Find(f.Declaration)
		if d.Name != "build" {
			continue
		}
		for _, name := range []string{"shl", "shr"} {
			b := executableBlock{source: l.declaration(f), definitions: []ir.SSAValueID{0, 1, 2}, next: 3}
			op := ir.BodyOperation{Origin: f.Origin.Primary, Result: program.ByteArray, Shift: &ir.ArrayShift{Operator: name, Input: program.ByteArray, Element: program.U8, Result: program.ByteArray}, Uses: []ir.BodyUse{{Definition: 1}, {Definition: 2}}}
			if id, err := l.updateBytes(&b, op); err == nil || id != 0 || len(b.Instructions) != 0 {
				t.Errorf("%s emitted without a provider: %v", name, b.Instructions)
			}
		}
		return
	}
	t.Fatal("missing build")
}
