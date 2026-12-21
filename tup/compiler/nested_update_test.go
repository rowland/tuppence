package compiler

import (
	"github.com/rowland/tuppence/tup/ir"
	"testing"
)

func TestNestedUpdateOperand(t *testing.T) {
	at := ir.Span{Start: 3, End: 18}
	b := executableBlock{definitions: []ir.SSAValueID{0, 3, 4}, formals: []ir.SSAValue{{ID: 1, Type: 1}, {ID: 2, Type: 2}}}
	b.Instructions = []ir.SSAInstruction{{Op: ir.SSAAppendByte, Result: ir.SSAValue{ID: 4, Type: 1}, Origin: at}}
	u := ir.BodyUse{Definition: 2, Origin: at}
	for _, op := range []ir.SSAOpcode{ir.SSAAppendByte, ir.SSAPrependByte} {
		b.Instructions[0].Op = op
		if !b.updateOperand(u, 0, 1) || b.reference(u) != 4 {
			t.Errorf("missing result for %v", op)
		}
	}
	if b.updateOperand(u, 1, 1) || b.updateOperand(u, 0, 2) {
		t.Fatal("wrong role or storage")
	}
	for _, bad := range []ir.BodyUse{{Definition: 1, Origin: at}, {Definition: 3, Origin: at}, {Definition: -1}, {Definition: 2, Parameter: 1, Origin: at}, {Definition: 2, Name: "out", Origin: at}, {Definition: 2}} {
		if b.updateOperand(bad, 0, 1) {
			t.Errorf("accepted stale reference %+v", bad)
		}
	}
	b.Instructions[0].Op = ir.SSAReserveBytes
	if b.updateOperand(u, 0, 1) {
		t.Fatal("reservation is not an update")
	}
}
