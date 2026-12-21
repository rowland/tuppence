package compiler

import (
	"github.com/rowland/tuppence/tup/ir"
	"testing"
)

func TestLoopAliasSSAType(t *testing.T) {
	b := executableBlock{formals: []ir.SSAValue{{ID: 3, Type: 1}}}
	for slot := 1; slot <= 2; slot++ {
		op := ir.BodyOperation{Result: 2, Uses: []ir.BodyUse{{Parameter: slot}}}
		if got := b.loopLocalType(op, 4, 1); got != op.Result {
			t.Fatal("computed value inherited operand type")
		}
		id := b.reference(op.Uses[0])
		typ := b.loopLocalType(op, id, 1)
		if typ != 1 {
			t.Fatalf("alias of slot %d has type %d, want reservation 1", slot, typ)
		}
		b.formals = append(b.formals, ir.SSAValue{ID: id, Type: typ})
	}
}

func TestLoopLocalSSAType(t *testing.T) {
	op := ir.BodyOperation{Result: 2}
	if loopSSAType(op, 1) != op.Result {
		t.Fatal("ordinary result type lost")
	}
	op.Shift = &ir.ArrayShift{Input: 1, Result: op.Result}
	if got := loopSSAType(op, 1); got != op.Shift.Input {
		t.Fatalf("update local type %d, want reservation %d", got, op.Shift.Input)
	}
	op.Shift.Input = 3 // preceding provider's result
	if got := loopSSAType(op, 1); got != 1 {
		t.Fatalf("chained update type %d, want reservation 1", got)
	}
}
