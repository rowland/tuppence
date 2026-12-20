package cgen

import (
	"os"
	"testing"

	"github.com/rowland/tuppence/tup/ir"
)

// Copy input through an array. Pack and forward each prefix before the
// next append, including an extra append after packing the final result.
func packLoopExample() ir.SSAProgram {
	p := arrayLoopExample()
	f := &p.Functions[1]
	f.Result = p.Bytes
	at := f.Origin
	v := func(id ir.SSAValueID) ir.SSAValue { return ir.SSAValue{ID: id, Type: p.Bytes, Origin: at} }
	// Keep the initial reservation exclusive to the growing prefix: the
	// array fixture normally forks it by appending a sentinel first.
	f.Blocks[0].Jump.Args = []ir.SSAValueID{3, 6}
	f.Blocks[0].Instructions = f.Blocks[0].Instructions[:3]
	f.Blocks[2].Jump.Args = []ir.SSAValueID{15, 16}
	header := &f.Blocks[1]
	header.Parameters = header.Parameters[:2]
	header.Instructions = append([]ir.SSAInstruction{
		{Op: ir.SSAPackBytes, Args: []ir.SSAValueID{9}, Result: v(21), Origin: at},
		{Op: ir.SSACall, Callee: 3, Args: []ir.SSAValueID{21}, Result: v(22), Origin: at},
	}, header.Instructions...)
	exit := &f.Blocks[3]
	exit.Return.Value = 22
	p.Functions = append(p.Functions, ir.SSAFunction{ID: 3, Effect: ir.EffectPure, Result: p.Bytes, Origin: at, Blocks: []ir.SSABlock{
		{ID: 1, Origin: at, Parameters: []ir.SSAValue{v(1)}, Return: ir.SSAReturn{Value: 1, Origin: at}},
	}})
	return p
}

func TestSSAPrependByte(t *testing.T) {
	p := packLoopExample()
	f := &p.Functions[1]
	f.Blocks[2].Instructions[1].Op = ir.SSAPrependByte
	// Read all three views after both operations. Try prepend both before
	// and after append extends the original backing buffer.
	exit := &f.Blocks[3]
	exit.Instructions[1].Op = ir.SSAPrependByte
	at := exit.Origin
	add := func(op ir.SSAOpcode, id ir.SSAValueID, args ...ir.SSAValueID) {
		exit.Instructions = append(exit.Instructions, ir.SSAInstruction{Op: op, Args: args, Result: ir.SSAValue{ID: id, Type: p.Bytes, Origin: at}, Origin: at})
	}
	add(ir.SSAPackBytes, 23, 17)
	add(ir.SSAPackBytes, 24, 18)
	add(ir.SSAPackBytes, 25, 19)
	add(ir.SSAConcatBytes, 26, 23, 24)
	add(ir.SSAConcatBytes, 27, 26, 25)
	exit.Return.Value = 27
	const harness = `
    const uint8_t data[] = "A\0BC";
    tu_bytes input = {.data=data, .len=sizeof data-1}, out = {0};
    const uint8_t want[] = "CB\0ACB\0A!\0CB\0A";
    for (int cap=0; cap<=8; ++cap) {
        attempts = fail_at = 0;
        assert(tu_fn_2(cap,'!',input,0,&out) == TU_OK);
        assert(out.len == sizeof want-1 && !memcmp(out.data,want,out.len));
        tu_drop_string(out);
        assert(!live);
        int total = attempts;
        for (fail_at=1; fail_at<=total; ++fail_at) {
            attempts = 0;
            out = (tu_bytes){0};
            assert(tu_fn_2(cap,'!',input,0,&out) == TU_ERROR && !out.owner && !live);
        }
    }
`
	runPackC(t, p, harness)
	ops := exit.Instructions
	ops[0], ops[1] = ops[1], ops[0]
	runPackC(t, p, harness)
}

func TestSSAPackEdges(t *testing.T) {
	p := packLoopExample()
	at := p.Functions[0].Origin
	v := func(id ir.SSAValueID, typ ir.TypeID) ir.SSAValue { return ir.SSAValue{ID: id, Type: typ, Origin: at} }
	edge := func(id ir.SSABlockID, args ...ir.SSAValueID) ir.SSAEdge {
		return ir.SSAEdge{Target: id, Args: args, Origin: at}
	}
	start := edge(2, 2, 5, 6, 6)
	next := edge(2, 13, 9, 8, 8)
	// Start with two independently returned strings. Swap them and
	// duplicate the old first argument on every successful index.
	p.Functions = append(p.Functions, ir.SSAFunction{ID: 4, Effect: ir.Effectful, Result: p.Bytes, Origin: at, Blocks: []ir.SSABlock{
		{ID: 1, Origin: at, Parameters: []ir.SSAValue{v(1, p.U8)}, Instructions: []ir.SSAInstruction{
			{Op: ir.SSAConstI64, Result: v(2, p.I64), Origin: at},
			{Op: ir.SSAConstI64, Integer: 1, Result: v(3, p.I64), Origin: at},
			{Op: ir.SSAConstBytes, Bytes: []byte{0, 128, 255}, Result: v(4, p.Bytes), Origin: at},
			{Op: ir.SSACall, Callee: 2, Args: []ir.SSAValueID{2, 1, 4, 1}, Result: v(5, p.Bytes), Origin: at},
			{Op: ir.SSAConstBytes, Bytes: []byte{42}, Result: v(14, p.Bytes), Origin: at},
			{Op: ir.SSACall, Callee: 2, Args: []ir.SSAValueID{2, 1, 14, 1}, Result: v(6, p.Bytes), Origin: at},
		}, Jump: &start},
		{ID: 2, Origin: at, Parameters: []ir.SSAValue{v(7, p.I64), v(8, p.Bytes), v(9, p.Bytes), v(10, p.Bytes)}, Instructions: []ir.SSAInstruction{
			{Op: ir.SSAIndexBytesI64, Args: []ir.SSAValueID{5, 7}, Result: v(11, p.Bool), Payload: v(12, p.U8), Origin: at},
		}, Branch: &ir.SSABranch{Condition: 11, True: edge(3), False: edge(4, 10), Origin: at}},
		{ID: 3, Origin: at, Instructions: []ir.SSAInstruction{
			{Op: ir.SSAAddI64, Args: []ir.SSAValueID{7, 3}, Result: v(13, p.I64), Origin: at},
		}, Jump: &next},
		{ID: 4, Origin: at, Parameters: []ir.SSAValue{v(15, p.Bytes)}, Return: ir.SSAReturn{Value: 15, Origin: at}},
	}})
	runPackC(t, p, `
    tu_bytes out = {0};
    uint8_t want[] = {0,128,255};
    assert(tu_fn_4(7,&out) == TU_OK);
    assert(out.len == sizeof want && !memcmp(out.data,want,sizeof want));
    tu_drop_string(out);
    assert(!live);
    int total = attempts;
    for (fail_at=1; fail_at<=total; ++fail_at) {
        attempts = 0;
        out = (tu_bytes){0};
        assert(tu_fn_4(7,&out) == TU_ERROR && !out.owner && !live);
    }
`)
}

func TestSSAPackInvalid(t *testing.T) {
	p := packLoopExample()
	p.Functions[1].Blocks[3].Instructions[0].Args[1] = 14
	if code, err := EmitSSA(p); err == nil || code != "" {
		t.Fatal("accepted stale index payload on loop exit")
	}
	for _, bad := range []ir.SSAValueID{5, 14, 99} {
		p := packLoopExample()
		p.Functions[1].Blocks[1].Instructions[0].Args[0] = bad
		if code, err := EmitSSA(p); err == nil || code != "" {
			t.Fatalf("accepted pack operand %d", bad)
		}
	}
}

func runPackC(t *testing.T, p ir.SSAProgram, harness string) {
	t.Helper()
	src, err := EmitSSA(p)
	if err != nil {
		t.Fatal(err)
	}
	flags := []string{"-std=c17", "-pedantic-errors"}
	if os.Getenv("TUP_ASAN") == "1" {
		flags = append(flags, "-fsanitize=address", "-fno-omit-frame-pointer")
	}
	runC(t, `#include <assert.h>
#include <stdio.h>
#include <stdlib.h>
#include <string.h>
static int attempts, fail_at, live, moves, fail_print;
static void *alloc(size_t n) {
    if (++attempts == fail_at) return NULL;
    void *p = malloc(n);
    assert(p);
    ++live;
    return p;
}
static void release(void *p) { if (p) --live; free(p); }
// Array growth doubles capacity. Allocate first so the old address
// cannot be returned, even without a sanitizer allocator.
static void *grow(void *p, size_t n) {
    void *q = alloc(n);
    if (q && p) {
        memcpy(q, p, n/2);
        release(p);
        ++moves;
    }
    return q;
}
#define malloc alloc
#define realloc grow
#define free release
#define printf(format, value) ((void)(value), fail_print ? -1 : 1)
#define main generated_main
`+src+`
#undef main
int main(void) {
`+harness+`
    assert(live == 0);
    return 0;
}
`, flags...)
}

func TestSSAPackBytes(t *testing.T) {
	runPackC(t, packLoopExample(), `
    uint8_t data[] = {128,0,255,9};
    tu_bytes input = {.data=data, .len=sizeof data};
    tu_bytes a, b;
    assert(tu_fn_2(4,42,input,255,&a) == TU_OK && moves == 1);
    assert(tu_fn_3(a,&b) == TU_OK);
    tu_drop_string(a);
    for (int i=0; i<100; ++i) {
        assert(tu_fn_2(0,42,input,255,&a) == TU_OK);
        assert(a.len == sizeof data && !memcmp(a.data,data,a.len));
        tu_drop_string(a);
    }
    assert(b.len == sizeof data && !memcmp(b.data,data,b.len));
    tu_drop_string(b);
    assert(live == 0);
    assert(tu_fn_2(0,42,(tu_bytes){0},255,&a) == TU_OK && !a.len);
    tu_drop_string(a);
    attempts = 0;
    assert(tu_fn_2(0,42,input,255,&a) == TU_OK);
    tu_drop_string(a);
    int total = attempts;
    a = input;
    for (fail_at=1; fail_at<=total; ++fail_at) {
        attempts = 0;
        assert(tu_fn_2(0,42,input,255,&a) == TU_ERROR && live == 0);
        assert(a.data == data && a.len == sizeof data && !a.owner);
    }
    fail_at = 0;
    fail_print = 1;
    assert(tu_fn_2(0,42,input,255,&a) == TU_ERROR && a.data == data);
 `)
}
