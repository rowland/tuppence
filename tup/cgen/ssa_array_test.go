package cgen

import (
	"os"
	"strings"
	"testing"

	"github.com/rowland/tuppence/tup/ir"
)

func arrayLoopExample() ir.SSAProgram {
	at := ir.Span{File: 1, End: 10}
	p := ir.SSAProgram{Entry: 1, I64: 21, U8: 23, Bool: 24, Bytes: 25, ByteArray: 27}
	v := func(id ir.SSAValueID, t ir.TypeID) ir.SSAValue { return ir.SSAValue{ID: id, Type: t, Origin: at} }
	edge := func(id ir.SSABlockID, args ...ir.SSAValueID) ir.SSAEdge {
		return ir.SSAEdge{Target: id, Args: args, Origin: at}
	}
	start := edge(2, 3, 6, 7, 6, 7)
	next := edge(2, 15, 16, 11, 10, 10)
	p.Functions = []ir.SSAFunction{
		{ID: 1, Effect: ir.Effectful, Origin: at, Blocks: []ir.SSABlock{{ID: 1, Origin: at, Return: ir.SSAReturn{Origin: at}}}},
		{ID: 2, Effect: ir.Effectful, Origin: at, Result: p.I64, Blocks: []ir.SSABlock{
			{ID: 1, Origin: at, Parameters: []ir.SSAValue{v(1, p.I64), v(2, p.U8), v(5, p.Bytes), v(20, p.U8)}, Instructions: []ir.SSAInstruction{
				{Op: ir.SSAConstI64, Result: v(3, p.I64), Origin: at},
				{Op: ir.SSAConstI64, Integer: 1, Result: v(4, p.I64), Origin: at},

				{Op: ir.SSAReserveBytes, Args: []ir.SSAValueID{1}, Result: v(6, p.ByteArray), Origin: at},
				{Op: ir.SSAAppendByte, Args: []ir.SSAValueID{6, 2}, Result: v(7, p.ByteArray), Origin: at},
			}, Jump: &start},
			{ID: 2, Origin: at, Parameters: []ir.SSAValue{v(8, p.I64), v(9, p.ByteArray), v(10, p.ByteArray), v(11, p.ByteArray), v(12, p.ByteArray)}, Instructions: []ir.SSAInstruction{
				{Op: ir.SSAIndexBytesI64, Args: []ir.SSAValueID{5, 8}, Result: v(13, p.Bool), Payload: v(14, p.U8), Origin: at},
			}, Branch: &ir.SSABranch{Condition: 13, Origin: at, True: edge(3), False: edge(4, 9)}},
			{ID: 3, Origin: at, Instructions: []ir.SSAInstruction{
				{Op: ir.SSAAddI64, Args: []ir.SSAValueID{8, 4}, Result: v(15, p.I64), Origin: at},
				{Op: ir.SSAAppendByte, Args: []ir.SSAValueID{9, 14}, Result: v(16, p.ByteArray), Origin: at},
			}, Jump: &next},
			{ID: 4, Origin: at, Parameters: []ir.SSAValue{v(17, p.ByteArray)}, Instructions: []ir.SSAInstruction{
				{Op: ir.SSAAppendByte, Args: []ir.SSAValueID{17, 2}, Result: v(18, p.ByteArray), Origin: at},
				{Op: ir.SSAAppendByte, Args: []ir.SSAValueID{17, 20}, Result: v(19, p.ByteArray), Origin: at},
				{Op: ir.SSAPrintI64Line, Args: []ir.SSAValueID{8}, Origin: at},
			}, Return: ir.SSAReturn{Value: 8, Origin: at}},
		}},
	}
	return p
}

func TestSSAArrayFailurePayload(t *testing.T) {
	p := arrayLoopExample()
	p.Functions[1].Blocks[3].Instructions[0].Args[1] = 14
	if code, err := EmitSSA(p); err == nil || code != "" {
		t.Fatal("accepted payload on failure")
	}
}

func TestEmitSSAArray(t *testing.T) {
	p := arrayLoopExample()
	source, err := EmitSSA(p)
	if err != nil {
		t.Fatal(err)
	}
	// Observe local values before cleanup without introducing an array ABI.
	const ret = "*out = v8;"
	if strings.Count(source, ret) != 1 {
		t.Fatal("missing loop return")
	}
	source = strings.Replace(source, ret, `
    size_t n = v5.len;
    assert(v6.len == 0 && v7.len == 1 && v7.buf->data[0] == 42);
    assert(v10.len == 1-n%2 && v11.len == n%2 && v12.len == (n ? n%2 : 1));
    assert(v17.len == n && !memcmp(v17.buf->data, v5.data, n));
    assert(v18.len == n+1 && !memcmp(v18.buf->data, v5.data, n) && v18.buf->data[n] == 42);
    assert(v19.len == n+1 && !memcmp(v19.buf->data, v5.data, n) && v19.buf->data[n] == 255);
    `+ret, 1)
	flags := []string{"-std=c17", "-pedantic-errors"}
	if os.Getenv("TUP_ASAN") == "1" {
		flags = append(flags, "-fsanitize=address", "-fno-omit-frame-pointer")
	}
	runC(t, `#include <assert.h>
#include <stdio.h>
#include <stdlib.h>
#include <string.h>
static int attempts, fail_at, live, fail_print;
static void *alloc(size_t n) {
    if (++attempts == fail_at) return NULL;
    void *p = malloc(n);
    if (p) ++live;
    return p;
}
static void *grow(void *p, size_t n) {
    if (++attempts == fail_at) return NULL;
    int fresh = !p;
    void *q = realloc(p,n);
    if (q && fresh) ++live;
    return q;
}
static void release(void *p) { if (p) --live; free(p); }
#define malloc alloc
#define realloc grow
#define free release
#define printf(format, value) ((void)(value), fail_print ? -1 : 1)
#define main generated_main
`+source+`
#undef main
int main(void) {
    int64_t out = 99;
    uint8_t data[4096] = {128,0,255};
    tu_bytes input = {data,3};
    assert(tu_fn_2(-1,42,input,255,&out) == TU_ERROR && live == 0 && out == 99);
    for (int cap=0; cap<=4; cap++) {
        attempts = fail_at = 0;
        assert(tu_fn_2(cap,42,input,255,&out) == TU_OK && live == 0 && out == 3);
        int total = attempts;
        assert(total > 0);
        out = 99;
        for (fail_at=1; fail_at<=total; ++fail_at) {
            attempts = 0;
            assert(tu_fn_2(cap,42,input,255,&out) == TU_ERROR && live == 0 && out == 99);
        }
    }
    fail_at = 0;
    fail_print = 1;
    assert(tu_fn_2(1,42,input,255,&out) == TU_ERROR && live == 0 && out == 99);
    fail_print = 0;
    input.len = 0;
    assert(tu_fn_2(0,42,input,255,&out) == TU_OK && live == 0 && out == 0);
    input.len = sizeof data;
    attempts = 0;
    assert(tu_fn_2(0,42,input,255,&out) == TU_OK && live == 0 && out == 4096);
    assert(attempts < 32); /* geometric growth, not one copy per append */
    return 0;
}
`, flags...)
}
