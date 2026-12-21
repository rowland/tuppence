package ir

import (
	"strings"
	"testing"
)

func TestMixedLoopOperandAliasOwner(t *testing.T) {
	const body = `src = out
        x = b
        arr = src
        y = x
        next = shl(arr,y)
        (j + 1, shl(next, x))`
	build := func(body string) (IndexedProgram, Function) {
		src := loopIndexTypes + strings.Replace(forwardCopy, "(j + 1, out << b)", body, 1)
		p, d := buildSelectiveFunctions(t, "lib", "", src)
		f, ok := functionByName(p, "copy")
		if !ok || !p.Valid() || f.loop == nil || len(d.Diagnostics) != 0 {
			t.Fatal(body, d.Formatted)
		}
		return p, f
	}
	for _, tc := range []struct {
		from, to string
		local    int
	}{
		{"arr = src", "arr = out", 4},
		{"y = x", "y = b", 5},
		{"shl(arr,y)", "shl(src,y)", 6},
		{"shl(arr,y)", "shl(arr,b)", 6},
	} {
		p, f := build(body)
		_, other := build(strings.Replace(body, tc.from, tc.to, 1))
		l := f.loop
		l.Locals[tc.local].Value = other.loop.Locals[tc.local].Value
		l.operands, l.parameters = l.stageReads()
		_, ok := p.LoopBody(f.ID, f.Parameters[0].Type)
		if valid := p.Valid(); ok || valid {
			t.Errorf("%s: accepted transplant query=%v valid=%v", tc.to, ok, valid)
		}
	}
}

func TestMixedLoopOperandAlias(t *testing.T) {
	for _, tc := range []struct {
		bindings, array, item string
		arraySlot, byteSlot   int
	}{
		{"item = b", "out", "item", 4, 7},
		{"start = out", "start", "b", 7, 6},
		{"src = out\n        x = b\n        out = src\n        y = x", "out", "y", 9, 10},
	} {
		for _, named := range []bool{true, false} {
			expr := "push(push(item: " + tc.item + ", xs: " + tc.array + "), " + tc.item + ")"
			step := "(j + 1, " + expr + ")"
			if named {
				step = "twice = " + expr + "\n        (j + 1, twice)"
			}
			src := loopIndexTypes + nestedPush + strings.Replace(forwardCopy, "(j + 1, out << b)", tc.bindings+"\n        "+step, 1)
			p, d := buildSelectiveFunctions(t, "lib", "", src)
			f, _ := functionByName(p, "copy")
			l, ok := p.LoopBody(f.ID, f.Parameters[0].Type)
			if !ok || !p.Valid() || len(d.Diagnostics) != 0 {
				t.Errorf("%s %s: missing checked loop: %v", tc.bindings, step, d.Formatted)
				continue
			}
			region := l.Step[1]
			locals := l.Locals[2:]
			if named {
				region = locals[len(locals)-1].Value
				locals = locals[:len(locals)-1]
			}
			for _, local := range locals {
				ops := local.Value.Operations
				if len(ops) != 1 || ops[0].Shift != nil || ops[0].Index != nil || ops[0].Call.Valid() || len(ops[0].Uses) != 1 || ops[0].Uses[0].Name != src[local.Value.Origin.Start:local.Value.Origin.End] {
					t.Fatal(local)
				}
			}
			ops := region.Operations
			if len(l.shifts) != 2 || len(ops) != 2 || ops[0].Uses[0].Parameter != tc.byteSlot || ops[0].Uses[1].Parameter != tc.arraySlot || ops[1].Uses[0].Definition != 1 || ops[1].Uses[1].Parameter != tc.byteSlot {
				t.Fatal(ops)
			}
		}
	}
}
