package compiler

import (
	"github.com/rowland/tuppence/tup/ir"
	"testing"
)

func TestLoopLocalSSAType(t *testing.T) {
	op := ir.BodyOperation{Result: 2}
	if loopSSAType(op) != op.Result {
		t.Fatal("ordinary result type lost")
	}
	op.Shift = &ir.ArrayShift{Input: 1, Result: op.Result}
	if got := loopSSAType(op); got != op.Shift.Input {
		t.Fatalf("update local type %d, want reservation %d", got, op.Shift.Input)
	}
}
