package cgen

import (
	"strings"
	"testing"

	"github.com/rowland/tuppence/tup/ir"
)

func TestSSAConcatDiscarded(t *testing.T) {
	at := ir.Span{File: 1, End: 10}
	p := ir.SSAProgram{Entry: 1, I64: 11, Bytes: 12}
	v := func(id ir.SSAValueID) ir.SSAValue { return ir.SSAValue{ID: id, Type: p.Bytes, Origin: at} }
	p.Functions = []ir.SSAFunction{{ID: 1, Effect: ir.Effectful, Origin: at, Blocks: []ir.SSABlock{{
		ID: 1, Origin: at, Return: ir.SSAReturn{Origin: at}, Instructions: []ir.SSAInstruction{
			{Op: ir.SSAConstBytes, Bytes: []byte{42}, Result: v(1), Origin: at},
			{Op: ir.SSAConcatBytes, Args: []ir.SSAValueID{1, 1}, Result: v(2), Origin: at},
			{Op: ir.SSACall, Callee: 2, Origin: at},
		},
	}}}, {ID: 2, Effect: ir.Effectful, Origin: at, Blocks: []ir.SSABlock{{ID: 1, Origin: at, Return: ir.SSAReturn{Origin: at}}}}}
	src, err := EmitSSA(p)
	if err != nil {
		t.Fatal(err)
	}
	runC(t, src, "-std=c17", "-pedantic-errors")
}

func TestSSAConcatBytes(t *testing.T) {
	at := ir.Span{File: 1, End: 10}
	p := ir.SSAProgram{Entry: 1, I64: 11, Bool: 12, Bytes: 13}
	v := func(id ir.SSAValueID, typ ir.TypeID) ir.SSAValue { return ir.SSAValue{ID: id, Type: typ, Origin: at} }
	edge := func(id ir.SSABlockID, args ...ir.SSAValueID) ir.SSAEdge {
		return ir.SSAEdge{Target: id, Args: args, Origin: at}
	}
	start, next := edge(2, 1, 3), edge(2, 9, 8)
	p.Functions = []ir.SSAFunction{
		{ID: 1, Effect: ir.Effectful, Origin: at, Blocks: []ir.SSABlock{{ID: 1, Origin: at, Return: ir.SSAReturn{Origin: at}}}},
		{ID: 2, Effect: ir.EffectPure, Result: p.Bytes, Origin: at, Blocks: []ir.SSABlock{{ID: 1, Origin: at, Parameters: []ir.SSAValue{v(1, p.Bytes), v(2, p.Bytes)}, Instructions: []ir.SSAInstruction{
			{Op: ir.SSAConcatBytes, Args: []ir.SSAValueID{1, 2}, Result: v(3, p.Bytes), Origin: at},
		}, Return: ir.SSAReturn{Value: 3, Origin: at}}}},
		// Repeatedly concatenate a carried string with itself, then append a literal.
		{ID: 3, Effect: ir.EffectPure, Result: p.Bytes, Origin: at, Blocks: []ir.SSABlock{
			{ID: 1, Origin: at, Parameters: []ir.SSAValue{v(1, p.I64)}, Instructions: []ir.SSAInstruction{
				{Op: ir.SSAConstBytes, Bytes: []byte{0, 255}, Result: v(2, p.Bytes), Origin: at},
				{Op: ir.SSAConstBytes, Bytes: []byte{}, Result: v(3, p.Bytes), Origin: at},
				{Op: ir.SSAConstI64, Integer: 1, Result: v(4, p.I64), Origin: at},
			}, Jump: &start},
			{ID: 2, Origin: at, Parameters: []ir.SSAValue{v(5, p.I64), v(6, p.Bytes)}, Instructions: []ir.SSAInstruction{
				{Op: ir.SSACall, Callee: 2, Args: []ir.SSAValueID{6, 6}, Result: v(7, p.Bytes), Origin: at},
				{Op: ir.SSAConcatBytes, Args: []ir.SSAValueID{7, 2}, Result: v(8, p.Bytes), Origin: at},
				{Op: ir.SSAGtI64, Args: []ir.SSAValueID{5, 4}, Result: v(10, p.Bool), Origin: at},
			}, Branch: &ir.SSABranch{Condition: 10, True: edge(3), False: edge(4), Origin: at}},
			{ID: 3, Origin: at, Instructions: []ir.SSAInstruction{{Op: ir.SSASubI64, Args: []ir.SSAValueID{5, 4}, Result: v(9, p.I64), Origin: at}}, Jump: &next},
			{ID: 4, Origin: at, Return: ir.SSAReturn{Value: 8, Origin: at}},
		}},
	}
	src, err := EmitSSA(p)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(src, "tu_byte_array") || strings.Contains(src, "tu_pack_bytes") {
		t.Fatal("concat required array helpers")
	}
	runC(t, src, "-std=c17", "-pedantic-errors")
	runPackC(t, p, `
    (void)grow; (void)fail_print;
    uint8_t data[] = {1,0,2,3,0};
    tu_bytes a = {data,3,NULL}, b = {data+3,2,NULL}, empty = {0}, out = a;
    assert(tu_fn_2(empty,empty,&out) == TU_OK && !out.len && !out.owner && !attempts);
    assert(tu_fn_2(a,b,&out) == TU_OK && out.len == sizeof data && !memcmp(out.data,data,out.len));
    tu_bytes copy;
    assert(tu_fn_2(out,empty,&copy) == TU_OK);
    tu_drop_string(out);
    assert(copy.len == sizeof data && !memcmp(copy.data,data,copy.len));
    tu_drop_string(copy);
    attempts = 0;
    out = a;
    tu_bytes huge = {data,SIZE_MAX,NULL};
    assert(tu_fn_2(a,huge,&out) == TU_ERROR);
    assert(tu_fn_2(huge,empty,&out) == TU_ERROR);
    assert(!attempts && out.data == data && out.len == 3 && !out.owner);
    assert(tu_fn_3(3,&out) == TU_OK && out.len == 14);
    for (size_t i=0; i<out.len; ++i) assert(out.data[i] == (i%2 ? 255 : 0));
    tu_drop_string(out);
    int total = attempts;
    assert(total > 1 && !live);
    for (fail_at=1; fail_at<=total; ++fail_at) {
        attempts = 0;
        out = a;
        assert(tu_fn_3(3,&out) == TU_ERROR && !live);
        assert(out.data == data && out.len == 3 && !out.owner);
    }
`)
}
