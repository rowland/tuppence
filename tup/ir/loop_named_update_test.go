package ir

import (
	"strings"
	"testing"
)

func TestMixedLoopNamedUpdate(t *testing.T) {
	const push = "push[a] = fn(xs: []a, item: a) []a { shl(x: item, xs: xs) }\n"
	for _, expr := range []string{"push(item: b, xs: out)", "out.push(item: b)", "out << b", "push(1: b, 0: out)"} {
		t.Run(expr, func(t *testing.T) {
			src := loopIndexTypes + push + strings.Replace(forwardCopy, "(j + 1, out << b)", "next = "+expr+"\n        (j + 1, next)", 1)
			p, d := buildSelectiveFunctions(t, "lib", "", src)
			f, _ := functionByName(p, "copy")
			l, ok := p.LoopBody(f.ID, f.Parameters[0].Type)
			if !ok || !p.Valid() || len(d.Diagnostics) != 0 || len(l.Locals) != 3 {
				t.Fatalf("missing named update: %v", d.Formatted)
			}
			local := l.Locals[2]
			op := local.Value.Operations[0]
			carry := l.Step[1].Operations[0]
			if local.Name != "next" || op.Shift == nil || src[op.Origin.Start:op.Origin.End] != expr || len(op.Uses) != 2 ||
				carry.Shift != nil || len(carry.Uses) != 1 || carry.Uses[0].Parameter != 7 || carry.Uses[0].Name != "next" ||
				carry.Result != op.Result || src[carry.Origin.Start:carry.Origin.End] != "next" {
				t.Fatal(local, carry)
			}
			if strings.HasPrefix(expr, "push(") && (op.Uses[0].Parameter != 6 || op.Uses[1].Parameter != 4 || op.Plan.Arguments[0].Parameter != 1) {
				t.Fatal(op)
			}
			op.Shift.Callee = 0
			if !p.Valid() {
				t.Fatal("query leaked shift")
			}
			f.loop.Locals[2].Value.Operations[0].Plan.Arguments[0].Parameter ^= 1
			if _, ok := p.LoopBody(f.ID, f.Parameters[0].Type); ok || p.Valid() {
				t.Fatal("accepted changed formal slot")
			}
		})
	}
}

func TestMixedLoopNamedUpdateOrder(t *testing.T) {
	const body = `out = shl(out, b)
        after = j + 1
        (after, out)`
	src := loopIndexTypes + strings.Replace(forwardCopy, "(j + 1, out << b)", body, 1)
	p, d := buildSelectiveFunctions(t, "lib", "", src)
	f, _ := functionByName(p, "copy")
	l, ok := p.LoopBody(f.ID, f.Parameters[0].Type)
	if !ok || !p.Valid() || len(d.Diagnostics) != 0 || len(l.Locals) != 4 {
		t.Fatal(d.Formatted)
	}
	if l.Locals[2].Value.Operations[0].Uses[0].Parameter != 4 || l.Locals[3].Value.Operations[0].Uses[0].Parameter != 3 || l.Step[0].Operations[0].Uses[0].Parameter != 8 || l.Step[1].Operations[0].Uses[0].Parameter != 7 {
		t.Fatal("shadowing changed slot order")
	}
	f.loop.Step[1].Operations[0].Uses[0].Parameter = 4
	f.loop.operands, f.loop.parameters = f.loop.stageReads()
	if _, ok := p.LoopBody(f.ID, f.Parameters[0].Type); ok || p.Valid() {
		t.Fatal("accepted hidden old slot")
	}
}

func TestMixedLoopUpdateTerminal(t *testing.T) {
	for _, step := range []string{"(out << next, i)", "updated = out << next\n        (updated, i)"} {
		for _, tc := range []struct{ result, exit, code string }{
			{"Int", "source", "BODY_RESULT_MISMATCH"}, {"Int", "count", ""}, {"Int", "9223372036854775808", "BODY_INTEGER_RANGE"},
			{"String", "source", ""}, {"String", "n", "BODY_RESULT_MISMATCH"}, {"String", "9223372036854775808", "BODY_INTEGER_RANGE"},
		} {
			body := parameterCopy()
			if tc.result == "Int" {
				body = strings.NewReplacer(") String {", ") Int {", "ordered, _", "_, count", `return "!"`, "return -1").Replace(body)
			}
			src := loopIndexTypes + strings.NewReplacer("String(ordered)", tc.exit, "(out << next, i)", step).Replace(body)
			p, d := buildSelectiveFunctions(t, "lib", "", src)
			f, found := functionByName(p, "copy")
			if !found || !p.Valid() || tc.code == "" && len(d.Diagnostics) != 0 || tc.code != "" && (f.loop != nil || len(p.Calls) != 0 || len(d.Diagnostics) != 1 || d.Diagnostics[0].Code != tc.code) {
				t.Errorf("%s %s: %v", step, tc.exit, d.Formatted)
				continue
			}
			if tc.code != "" {
				at := d.Diagnostics[0].Origin.Primary
				if src[at.Start:at.End] != tc.exit {
					t.Error(at)
				}
			}
		}
	}
}

func TestMixedLoopNamedUpdateReplay(t *testing.T) {
	for _, tc := range []struct{ step, codes string }{
		{"(next, next)", "BODY_LOOP_SHAPE"},
		{"(j + 1, next, j)", "BODY_LOOP_SHAPE"},
		{"(next, next, next)", "BODY_LOOP_SHAPE"},
		{"next", "BODY_LOOP_SHAPE"},
		{"alias = next\n        (missing(j), next)", "BODY_CALL_UNRESOLVED"},
		{"(missing(next), next)", "BODY_CALL_UNRESOLVED"},
		{"next = missing(next)\n        (j + 1, next)", "BODY_DUPLICATE_BINDING BODY_CALL_UNRESOLVED"},
	} {
		src := loopIndexTypes + "push = fn(xs: []Byte, item: Byte) []Byte { shl(xs, item) }\n" + strings.Replace(forwardCopy, "(j + 1, out << b)", "next = push(out,b)\n        "+tc.step, 1)
		p, d := buildSelectiveFunctions(t, "lib", "", src)
		f, found := functionByName(p, "copy")
		var codes []string
		for _, diag := range d.Diagnostics {
			codes = append(codes, string(diag.Code))
		}
		if !found || !p.Valid() || f.loop != nil || strings.Join(codes, " ") != tc.codes {
			t.Errorf("%s: %v", tc.step, d.Formatted)
		}
	}
}

func TestMixedLoopNamedUpdateReject(t *testing.T) {
	for _, tc := range []struct{ body, code string }{
		{"next = shl(out,b)\n        next = out\n        (j + 1, next)", "BODY_DUPLICATE_BINDING"},
		{"next = shl(out,b)\n        next = j\n        (j + 1, next)", "BODY_DUPLICATE_BINDING"},
		{"next = shl(out,b)\n        (missing(j), next)", "BODY_CALL_UNRESOLVED"},
		{"next = shl(out,wrong: b)\n        (j + 1, next)", "ARRAY_SHIFT_MISMATCH"},
		{"next = mut shl(out,b)\n        (j + 1, next)", ""},
		{"next = shl(out,b)\n        (j + 1, out)", ""},
		{"next = shl(out,b)\n        tick(j)\n        (j + 1, next)", ""},
		{"next = change(out,b)\n        (j + 1, next)", ""},
	} {
		src := loopIndexTypes + "tick = fx(i: Int) Int { i }\nchange = fx(xs: []Byte, x: Byte) []Byte { xs }\n" + strings.Replace(forwardCopy, "(j + 1, out << b)", tc.body, 1)
		p, d := buildSelectiveFunctions(t, "lib", "", src)
		f, found := functionByName(p, "copy")
		if !found || !p.Valid() || f.loop != nil || tc.code != "" && (len(d.Diagnostics) != 1 || d.Diagnostics[0].Code != tc.code) {
			t.Errorf("%s: %v", tc.body, d.Formatted)
		}
	}
}
