package cgen

import (
	"testing"

	"github.com/rowland/tuppence/tup/ir"
)

func comparisonExample() ir.SSAProgram {
	p := ssaExample()
	p.Bool = 44
	at := p.Functions[0].Origin
	flag := func(id ir.SSAValueID) ir.SSAValue { return ir.SSAValue{ID: id, Type: p.Bool, Origin: at} }
	p.Functions = append(p.Functions,
		ir.SSAFunction{ID: 54, Effect: ir.EffectPure, Result: p.Bool, Origin: at, Blocks: []ir.SSABlock{{ID: 1, Origin: at,
			Parameters: []ir.SSAValue{{ID: 1, Type: p.I64, Origin: at}, {ID: 2, Type: p.I64, Origin: at}},
			Instructions: []ir.SSAInstruction{
				{Op: ir.SSALtI64, Args: []ir.SSAValueID{1, 2}, Result: flag(3), Origin: at},
				{Op: ir.SSACall, Callee: 55, Args: []ir.SSAValueID{3}, Result: flag(4), Origin: at},
			}, Return: ir.SSAReturn{Value: 4, Origin: at}}}},
		ir.SSAFunction{ID: 55, Effect: ir.EffectPure, Result: p.Bool, Origin: at, Blocks: []ir.SSABlock{{ID: 1, Origin: at, Parameters: []ir.SSAValue{flag(1)}, Return: ir.SSAReturn{Value: 1, Origin: at}}}},
	)
	return p
}

func TestEmitSSAComparison(t *testing.T) {
	source, err := EmitSSA(comparisonExample())
	if err != nil {
		t.Fatal(err)
	}
	runC(t, `#include <assert.h>
#define main generated_main
`+source+`
#undef main
int main(void) {
    uint8_t out = 0;
    assert(tu_fn_54(INT64_MIN, INT64_MAX, &out) == TU_OK && out == 1);
    assert(tu_fn_54(-7, -7, &out) == TU_OK && out == 0);
    assert(tu_fn_54(0, -7, &out) == TU_OK && out == 0);
    return 0;
}
`)
}

func branchExample() ir.SSAProgram {
	p := comparisonExample()
	main := &p.Functions[0]
	main.Result = p.I64
	main.Blocks[0].Return.Value = 8
	f := &p.Functions[1]
	at := f.Origin
	value := func(id ir.SSAValueID, typ ir.TypeID) ir.SSAValue { return ir.SSAValue{ID: id, Type: typ, Origin: at} }
	edge := func(target ir.SSABlockID, args ...ir.SSAValueID) ir.SSAEdge {
		return ir.SSAEdge{Target: target, Args: args, Origin: at}
	}
	arm := func(id ir.SSABlockID, arg, other ir.SSAValueID) ir.SSABlock {
		jump := edge(4, 3, other)
		return ir.SSABlock{ID: id, Origin: at, Parameters: []ir.SSAValue{value(arg, p.I64)}, Instructions: []ir.SSAInstruction{
			{Op: ir.SSACall, Callee: 4, Args: []ir.SSAValueID{arg}, Origin: at},
		}, Jump: &jump}
	}
	// Print the smaller operand in the selected arm; return the larger via the join.
	f.Blocks = []ir.SSABlock{
		{ID: 1, Origin: at, Parameters: f.Blocks[0].Parameters, Instructions: []ir.SSAInstruction{
			{Op: ir.SSACall, Callee: 54, Args: []ir.SSAValueID{2, 1}, Result: value(3, p.Bool), Origin: at},
		}, Branch: &ir.SSABranch{Condition: 3, True: edge(9, 2), False: edge(2, 1), Origin: at}},
		arm(9, 4, 1), arm(2, 5, 2),
		{ID: 4, Origin: at, Parameters: []ir.SSAValue{value(6, p.Bool), value(7, p.I64)},
			Branch: &ir.SSABranch{Condition: 6, True: edge(5, 7, 2), False: edge(5, 2, 7), Origin: at}},
		{ID: 5, Origin: at, Parameters: []ir.SSAValue{value(8, p.I64), value(9, p.I64)},
			Instructions: []ir.SSAInstruction{{Op: ir.SSACall, Callee: 5, Args: []ir.SSAValueID{9, 8}, Result: value(10, p.I64), Origin: at}}, Return: ir.SSAReturn{Value: 10, Origin: at}},
	}
	return p
}

func TestEmitSSABranch(t *testing.T) {
	p := branchExample()
	source, err := EmitSSA(p)
	if err != nil {
		t.Fatal(err)
	}
	runC(t, `#include <stdio.h>
#include <stdint.h>
#include <assert.h>
static int attempts, fail_at;
static int64_t last;
#define printf(format, value) (last = (value), ++attempts == fail_at ? -1 : 1)
#define main generated_main
`+source+`
#undef main
int main(void) {
    int64_t out = 99;
    assert(tu_fn_7(-7, 42, &out) == TU_OK && out == 42 && attempts == 1 && last == -7);
    assert(tu_fn_7(31, 12, &out) == TU_OK && out == 31 && attempts == 2 && last == 12);
    fail_at = 3;
    assert(tu_fn_7(66, 12, &out) == TU_ERROR && out == 31 && attempts == 3);
    attempts = 0;
    fail_at = 2;
    assert(generated_main() == EXIT_FAILURE && attempts == 2 && last == INT64_MIN);
    attempts = fail_at = 0;
    assert(generated_main() == 42 && attempts == 3 && last == 42);
    return 0;
}
`)
	p.Functions[1].Blocks[1].Jump.Args[0] = 1
	if code, err := EmitSSA(p); err == nil || code != "" {
		t.Fatalf("mistyped edge yielded %d bytes, err=%v", len(code), err)
	}
}

func TestEmitSSALoopParallelCopy(t *testing.T) {
	p := ssaExample()
	p.Bool = 44
	f := &p.Functions[1]
	at := f.Origin
	v := func(id ir.SSAValueID) ir.SSAValue { return ir.SSAValue{ID: id, Type: p.I64, Origin: at} }
	edge := func(target ir.SSABlockID, args ...ir.SSAValueID) *ir.SSAEdge {
		return &ir.SSAEdge{Target: target, Args: args, Origin: at}
	}
	// Count down the first input, swapping the second input and 1 each trip.
	f.Blocks = []ir.SSABlock{
		{ID: 1, Origin: at, Parameters: []ir.SSAValue{v(1), v(2)}, Instructions: []ir.SSAInstruction{
			{Op: ir.SSAConstI64, Result: v(3), Origin: at},
			{Op: ir.SSAConstI64, Result: v(4), Integer: 1, Origin: at},
		}, Jump: edge(10, 1, 2, 4)},
		{ID: 10, Origin: at, Parameters: []ir.SSAValue{v(5), v(6), v(7)}, Instructions: []ir.SSAInstruction{
			{Op: ir.SSAGtI64, Args: []ir.SSAValueID{5, 3}, Result: ir.SSAValue{ID: 8, Type: p.Bool, Origin: at}, Origin: at},
		}, Branch: &ir.SSABranch{Condition: 8, True: *edge(2), False: *edge(3), Origin: at}},
		{ID: 2, Origin: at, Instructions: []ir.SSAInstruction{
			{Op: ir.SSASubI64, Args: []ir.SSAValueID{5, 4}, Result: v(9), Origin: at},
		}, Jump: edge(10, 9, 7, 6)},
		{ID: 3, Origin: at, Instructions: []ir.SSAInstruction{
			{Op: ir.SSASubI64, Args: []ir.SSAValueID{6, 7}, Result: v(10), Origin: at},
		}, Return: ir.SSAReturn{Value: 10, Origin: at}},
	}
	source, err := EmitSSA(p)
	if err != nil {
		t.Fatal(err)
	}
	runC(t, `#include <assert.h>
#define main generated_main
`+source+`
#undef main
int main(void) {
    int64_t out = 0;
    assert(tu_fn_7(0, 42, &out) == TU_OK && out == 41);
    assert(tu_fn_7(1, 42, &out) == TU_OK && out == -41);
    assert(tu_fn_7(10000, 42, &out) == TU_OK && out == 41);
    assert(tu_fn_7(10001, 42, &out) == TU_OK && out == -41);
    return 0;
}
`)
}
