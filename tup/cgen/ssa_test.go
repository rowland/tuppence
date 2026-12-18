package cgen

import (
	"math"
	"strings"
	"testing"

	"github.com/rowland/tuppence/tup/ir"
)

func ssaExample() ir.SSAProgram {
	origin := ir.Span{File: 1, Start: 1, End: 10}
	const i64 ir.TypeID = 17
	value := func(id ir.SSAValueID) ir.SSAValue { return ir.SSAValue{ID: id, Type: i64, Origin: origin} }
	line := func(id ir.SSAValueID) ir.SSAInstruction {
		return ir.SSAInstruction{Op: ir.SSAPrintI64Line, Args: []ir.SSAValueID{id}, Origin: origin}
	}
	fn := func(id ir.FunctionID, effect ir.EffectKind, params []ir.SSAValue, ret ir.SSAValueID, ops ...ir.SSAInstruction) ir.SSAFunction {
		b := ir.SSABlock{ID: 1, Parameters: params, Instructions: ops, Return: ir.SSAReturn{Value: ret, Origin: origin}, Origin: origin}
		f := ir.SSAFunction{ID: id, Effect: effect, Blocks: []ir.SSABlock{b}, Origin: origin}
		if ret != 0 {
			f.Result = i64
		}
		return f
	}
	return ir.SSAProgram{Entry: 9, I64: i64, Functions: []ir.SSAFunction{
		fn(9, ir.Effectful, nil, 0,
			ir.SSAInstruction{Op: ir.SSAConstI64, Result: value(3), Integer: 42, Origin: origin},
			line(3),
			ir.SSAInstruction{Op: ir.SSAConstI64, Result: value(1), Integer: math.MinInt64, Origin: origin},
			ir.SSAInstruction{Op: ir.SSACall, Callee: 7, Args: []ir.SSAValueID{1, 3}, Result: value(8), Origin: origin},
			ir.SSAInstruction{Op: ir.SSACall, Callee: 4, Args: []ir.SSAValueID{8}, Origin: origin}),
		fn(7, ir.Effectful, []ir.SSAValue{value(2), value(1)}, 3,
			ir.SSAInstruction{Op: ir.SSACall, Callee: 4, Args: []ir.SSAValueID{1}, Origin: origin},
			ir.SSAInstruction{Op: ir.SSACall, Callee: 5, Args: []ir.SSAValueID{1, 2}, Result: value(3), Origin: origin}),
		fn(4, ir.Effectful, []ir.SSAValue{value(1)}, 0, line(1)),
		fn(5, ir.EffectPure, []ir.SSAValue{value(1), value(2)}, 2),
	}}
}

func TestEmitSSARejectsCorruption(t *testing.T) {
	for _, tc := range []struct {
		name    string
		corrupt func(*ir.SSAFunction)
	}{
		{"missing origin", func(f *ir.SSAFunction) { f.Origin = ir.Span{} }},
		{"unknown opcode", func(f *ir.SSAFunction) { f.Blocks[0].Instructions[1].Op = 255 }},
		{"missing callee", func(f *ir.SSAFunction) { f.Blocks[0].Instructions[1].Callee = 999 }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			p := ssaExample()
			tc.corrupt(&p.Functions[1])
			if code, err := EmitSSA(p); err == nil || code != "" {
				t.Fatalf("corrupt program yielded %d bytes, err=%v", len(code), err)
			}
		})
	}
}

func TestEmitSSA(t *testing.T) {
	p := ssaExample()
	source, err := EmitSSA(p)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(source, "tu_user_main();") || !strings.Contains(source, "tu_print_i64_line(INT64_C(42));") {
		t.Fatal(source)
	}
	if again, err := EmitSSA(p); err != nil || again != source {
		t.Fatal("unstable SSA emission", err)
	}
	// Capture each print and inject a single failure, including inside a data-returning caller.
	runC(t, `#include <stdio.h>
#include <assert.h>
#include <stdint.h>
static int attempts, fail_at;
static int64_t values[4];
#define printf(format, value) (values[attempts++] = (value), attempts == fail_at ? -1 : 1)
#define main generated_main
`+source+`
#undef main
int main(void) {
    assert(generated_main() == EXIT_SUCCESS);
    assert(attempts == 3 && values[0] == 42 && values[1] == 42 && values[2] == INT64_MIN);
    for (fail_at = 1; fail_at <= 3; ++fail_at) {
        attempts = 0;
        assert(generated_main() == EXIT_FAILURE && attempts == fail_at);
    }
    int64_t out = 99;
    attempts = 0;
    fail_at = 1;
    assert(tu_fn_7(11, 22, &out) == TU_ERROR && out == 99);
    assert(tu_fn_7(11, 22, &out) == TU_OK && out == 11);
    return 0;
}
`)
}

func TestEmitSSAIntEntry(t *testing.T) {
	p := ssaExample()
	f := &p.Functions[0]
	f.Result = p.I64
	b := &f.Blocks[0]
	b.Return.Value = 3
	source, err := EmitSSA(p)
	if err != nil {
		t.Fatal(err)
	}
	runC(t, `#include <stdio.h>
#include <assert.h>
static int fail_write, fail_flush, writes;
#define printf(format, value) ((void)(value), ++writes, fail_write ? -1 : 1)
#define fflush(stream) (fail_flush ? EOF : 0)
#define main generated_main
`+source+`
#undef main
int main(void) {
    assert(generated_main() == 42 && writes == 3);
    fail_flush = 1;
    assert(generated_main() == EXIT_FAILURE && writes == 6);
    fail_flush = 0;
    fail_write = 1;
    assert(generated_main() == EXIT_FAILURE && writes == 7);
    return 0;
}
`)
}

func TestEmitSSAPureIntEntry(t *testing.T) {
	p := ssaExample()
	p.Functions = p.Functions[:1]
	f := &p.Functions[0]
	f.Effect, f.Result = ir.EffectPure, p.I64
	b := &f.Blocks[0]
	b.Instructions = b.Instructions[:1]
	b.Instructions[0].Integer = math.MaxInt64
	b.Return.Value = 3
	source, err := EmitSSA(p)
	if err != nil {
		t.Fatal(err)
	}
	runC(t, `#include <assert.h>
#define main generated_main
`+source+`
#undef main
int main(void) {
    assert(generated_main() == (int)INT64_MAX);
    return 0;
}
`)
}
