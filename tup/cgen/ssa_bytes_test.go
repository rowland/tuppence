package cgen

import (
	"testing"

	"github.com/rowland/tuppence/tup/ir"
)

func byteIndexExample() ir.SSAProgram {
	at := ir.Span{File: 1, Start: 1, End: 10}
	p := ir.SSAProgram{Entry: 1, I64: 91, Bool: 93, U8: 97, Bytes: 99}
	v := func(id ir.SSAValueID, typ ir.TypeID) ir.SSAValue { return ir.SSAValue{ID: id, Type: typ, Origin: at} }
	get := func(id ir.FunctionID, data []byte) ir.SSAFunction {
		return ir.SSAFunction{ID: id, Origin: at, Effect: ir.EffectPure, Result: p.I64, Blocks: []ir.SSABlock{
			{ID: 1, Origin: at, Parameters: []ir.SSAValue{v(1, p.I64)}, Instructions: []ir.SSAInstruction{
				{Op: ir.SSAConstBytes, Bytes: data, Result: v(2, p.Bytes), Origin: at},
				{Op: ir.SSAIndexBytesI64, Args: []ir.SSAValueID{2, 1}, Result: v(3, p.Bool), Payload: v(4, p.U8), Origin: at},
			}, Branch: &ir.SSABranch{Condition: 3, Origin: at, True: ir.SSAEdge{Target: 2, Origin: at}, False: ir.SSAEdge{Target: 3, Origin: at}}},
			{ID: 2, Origin: at, Instructions: []ir.SSAInstruction{{Op: ir.SSAWidenU8I64, Args: []ir.SSAValueID{4}, Result: v(5, p.I64), Origin: at}}, Return: ir.SSAReturn{Value: 5, Origin: at}},
			{ID: 3, Origin: at, Instructions: []ir.SSAInstruction{{Op: ir.SSAConstI64, Integer: -1, Result: v(6, p.I64), Origin: at}}, Return: ir.SSAReturn{Value: 6, Origin: at}},
		}}
	}
	p.Functions = []ir.SSAFunction{
		{ID: 1, Effect: ir.Effectful, Origin: at, Blocks: []ir.SSABlock{{ID: 1, Origin: at, Return: ir.SSAReturn{Origin: at}}}},
		get(2, []byte("0123456789ABCDEF")), get(3, []byte{128, 0, 255}), get(4, []byte{}),
	}
	return p
}

func TestEmitSSAByteIndex(t *testing.T) {
	p := byteIndexExample()
	// Exercise explicit edge arguments as well as direct dominated use.
	blocks := p.Functions[2].Blocks
	at := blocks[0].Origin
	blocks[0].Branch.True.Args = []ir.SSAValueID{4, 2}
	blocks[1].Parameters = []ir.SSAValue{{ID: 7, Type: p.U8, Origin: at}, {ID: 8, Type: p.Bytes, Origin: at}}
	blocks[1].Instructions[0].Args[0] = 7
	source, err := EmitSSA(p)
	if err != nil {
		t.Fatal(err)
	}
	runC(t, `#include <assert.h>
#define main generated_main
`+source+`
#undef main
int main(void) {
    int64_t out;
    assert(tu_fn_2(10,&out)==TU_OK && out==65);
    assert(tu_fn_2(16,&out)==TU_OK && out==-1);
    assert(tu_fn_3(-1,&out)==TU_OK && out==-1);
    assert(tu_fn_3(INT64_MIN,&out)==TU_OK && out==-1);
    assert(tu_fn_3(0,&out)==TU_OK && out==128);
    assert(tu_fn_3(1,&out)==TU_OK && out==0);
    assert(tu_fn_3(2,&out)==TU_OK && out==255);
    assert(tu_fn_3(3,&out)==TU_OK && out==-1);
    assert(tu_fn_3(INT64_MAX,&out)==TU_OK && out==-1);
    assert(tu_fn_4(0,&out)==TU_OK && out==-1);
    return 0;
}
`, "-std=c11", "-pedantic-errors")
}

func TestSSAByteIndexInvalid(t *testing.T) {
	for _, name := range []string{
		"alias bool", "alias bytes", "alias integer", "missing bytes",
		"nil literal", "literal integer", "literal args", "literal payload",
		"index bytes", "index callee", "index arity", "index order", "index result",
		"payload type", "payload origin", "payload collision", "payload reused",
		"other condition", "late instruction", "failure use", "failure argument", "join use",
		"widen bool", "widen result", "widen integer",
	} {
		t.Run(name, func(t *testing.T) {
			p := byteIndexExample()
			blocks := p.Functions[1].Blocks
			entry, success, failure := &blocks[0], &blocks[1], &blocks[2]
			lit, index, widen := &entry.Instructions[0], &entry.Instructions[1], &success.Instructions[0]
			switch name {
			case "alias bool":
				p.U8 = p.Bool
				index.Payload.Type = p.Bool
				p.Functions = p.Functions[:2]
			case "alias bytes":
				p.Bytes = p.U8
				lit.Result.Type = p.U8
				p.Functions = p.Functions[:2]
			case "alias integer":
				p.Bytes = p.I64
				lit.Result.Type = p.I64
				p.Functions = p.Functions[:2]
			case "missing bytes":
				p.Bytes = 0
			case "nil literal":
				lit.Bytes = nil
			case "literal integer":
				lit.Integer = 1
			case "literal args":
				lit.Args = []ir.SSAValueID{1}
			case "literal payload":
				lit.Payload = index.Payload
			case "index bytes":
				index.Bytes = []byte{}
			case "index callee":
				index.Callee = 2
			case "index arity":
				index.Args = nil
			case "index order":
				index.Args = []ir.SSAValueID{1, 2}
			case "index result":
				index.Result.Type = p.U8
			case "payload type":
				index.Payload.Type = p.Bool
			case "payload origin":
				index.Payload.Origin = ir.Span{}
			case "payload collision":
				index.Payload.ID = 3
			case "payload reused":
				failure.Instructions[0].Result.ID = 4
				failure.Return.Value = 4
			case "other condition":
				other := index.Result
				other.ID = 7
				entry.Instructions = append([]ir.SSAInstruction{{Op: ir.SSAEqI64, Args: []ir.SSAValueID{1, 1}, Result: other, Origin: entry.Origin}}, entry.Instructions...)
				entry.Branch.Condition = 7
			case "late instruction":
				extra := failure.Instructions[0]
				extra.Result.ID = 7
				entry.Instructions = append(entry.Instructions, extra)
			case "failure use":
				failure.Instructions[0] = *widen
				failure.Instructions[0].Result.ID = 6
			case "failure argument":
				param := index.Payload
				param.ID = 7
				failure.Parameters = []ir.SSAValue{param}
				entry.Branch.False.Args = []ir.SSAValueID{4}
			case "join use":
				// Both paths now reach the widening instruction.
				failure.Jump = &ir.SSAEdge{Target: 2, Origin: failure.Origin}
				failure.Return = ir.SSAReturn{}
				blocks[1], blocks[2] = blocks[2], blocks[1]
			case "widen bool":
				widen.Args[0] = 3
			case "widen result":
				widen.Result.Type = p.U8
			case "widen integer":
				widen.Integer = 1
			}
			if ir.VerifySSA(p) == nil {
				t.Error("accepted invalid SSA")
			}
			if code, err := EmitSSA(p); err == nil || code != "" {
				t.Error("emitted invalid SSA")
			}
		})
	}
}
