package ir

import (
	"strings"
	"testing"
)

func TestMixedLoopEarlyAlias(t *testing.T) {
	for _, tc := range []struct {
		bindings   string
		key, array int
	}{
		{"src = out\n        pos = j + 0", 6, 5},
		{"pos = j + 0\n        src = out", 5, 6},
		{"out = out\n        pos = j + 0\n        src = out", 6, 7},
	} {
		src := loopIndexTypes + nestedPush + strings.NewReplacer("pos = j + 0", tc.bindings, "out << b", "push(push(item: b, xs: src), b)").Replace(forwardCopy)
		p, d := buildSelectiveFunctions(t, "lib", "", src)
		f, _ := functionByName(p, "copy")
		l, ok := p.LoopBody(f.ID, f.Parameters[0].Type)
		if !ok || !p.Valid() || len(d.Diagnostics) != 0 {
			t.Errorf("%s: no checked loop: %v", tc.bindings, d.Formatted)
			continue
		}
		if len(l.Locals) != strings.Count(tc.bindings, "\n")+2 {
			t.Fatal("unexpected local count", len(l.Locals))
		}
		read := l.Locals[len(l.Locals)-1].Value.Operations[0]
		shift := l.Step[1].Operations[0]
		if read.Uses[1].Parameter != tc.key || shift.Uses[1].Parameter != tc.array || shift.Uses[0].Parameter != 4+len(l.Locals) {
			t.Fatal(read.Uses, shift.Uses)
		}
		// A shadowing out = out sees the reservation on its own RHS,
		// but the following src must read the new out, not the hidden slot.
		if tc.array == 7 {
			original := f.loop
			u := &original.Locals[2].Value.Operations[0].Uses[0]
			if u.Parameter != 5 || original.Locals[0].Value.Operations[0].Uses[0].Parameter != 4 {
				t.Fatal(u)
			}
			u.Parameter = 4
			original.updateBindings[1].source = *u
			original.operands, original.parameters = original.stageReads()
			if _, ok := p.LoopBody(f.ID, f.Parameters[0].Type); ok || p.Valid() {
				t.Fatal("accepted stale carried slot")
			}
		}
	}
}

func TestMixedLoopEarlyAliasRollback(t *testing.T) {
	for _, before := range []string{"pos =", "b = text"} {
		body := strings.Replace(forwardCopy, before, "src = out\n        "+before, 1)
		for _, tc := range []struct{ step, errors string }{
			{"(j + 1, shl(src,b))", ""}, // restarts from stale reservation
			{"(missing(j), next)", "missing(j)"},
			{"bad = unknown(src)\n        (missing(j), next)", "unknown(src) missing(j)"},
		} {
			src := loopIndexTypes + strings.Replace(body, "(j + 1, out << b)", "next = shl(src,b)\n        "+tc.step, 1)
			p, d := buildSelectiveFunctions(t, "lib", "", src)
			f, ok := functionByName(p, "copy")
			var sites []string
			for _, diag := range d.Diagnostics {
				at := diag.Origin.Primary
				if diag.Code != "BODY_CALL_UNRESOLVED" {
					t.Errorf("%s: %v", tc.step, d.Formatted)
				}
				sites = append(sites, src[at.Start:at.End])
			}
			if !ok || !p.Valid() || f.loop != nil || len(p.Calls) != 0 || strings.Join(sites, " ") != tc.errors {
				t.Errorf("%s %s: calls=%d diagnostics=%v", before, tc.step, len(p.Calls), d.Formatted)
			}
		}
	}
}

func TestMixedLoopEarlyShadowConsumer(t *testing.T) {
	for _, binding := range []string{"text = out", "src = out\n        text = src"} {
		for _, before := range []string{"pos = j", "b = text"} {
			src := loopIndexTypes + strings.NewReplacer(before, binding+"\n        "+before, "(j + 1, out << b)", "bad = missing(b)\n        (j + 1, out << b)").Replace(forwardCopy)
			p, d := buildSelectiveFunctions(t, "lib", "", src)
			f, ok := functionByName(p, "copy")
			var got []string
			for _, diag := range d.Diagnostics {
				at := diag.Origin.Primary
				got = append(got, string(diag.Code)+":"+src[at.Start:at.End])
			}
			if !ok || !p.Valid() || f.loop != nil || len(p.Calls) != 0 || strings.Join(got, " ") != "PARSED_CALL_ARGS_UNSUPPORTED:missing(b)" {
				t.Errorf("%s %s: %v", binding, before, got)
			}
		}
	}
}

func TestMixedLoopEarlyAliasShadow(t *testing.T) {
	for _, update := range []string{"out << b", "shl(out,b)"} {
		for _, tc := range []struct{ binding, next, want string }{
			{"text = out", "j + 1", ""},
			{"text = out", "bad(j)", "BODY_CALL_UNRESOLVED:bad(j)"},
			{"item = b", "bad(j)", "BODY_UNDEFINED_IDENTIFIER:b BODY_CALL_UNRESOLVED:bad(j)"},
		} {
			src := loopIndexTypes + strings.NewReplacer("b = text", tc.binding+"\n        b = text", "out << b", update, "j + 1,", tc.next+",").Replace(forwardCopy)
			p, d := buildSelectiveFunctions(t, "lib", "", src)
			f, ok := functionByName(p, "copy")
			var got []string
			for _, diag := range d.Diagnostics {
				at := diag.Origin.Primary
				got = append(got, string(diag.Code)+":"+src[at.Start:at.End])
			}
			if !ok || !p.Valid() || f.loop != nil || len(p.Calls) != 0 || strings.Join(got, " ") != tc.want {
				t.Errorf("%s; %s; %s: loop=%t calls=%d diagnostics=%v", tc.binding, update, tc.next, f.loop != nil, len(p.Calls), got)
			}
		}
	}
}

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
