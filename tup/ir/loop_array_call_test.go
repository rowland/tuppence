package ir

import (
	"strings"
	"testing"
)

const arrayShl = "shl[a]: fn(xs: []a, x: a) []a { internal.append(xs, x) }\n"
const arrayShr = "shr[a]: fn(xs: []a, x: a) []a { internal.prepend(xs, x) }\n"

func TestMixedLoopArrayCall(t *testing.T) {
	for name, decl := range map[string]string{
		"concrete": "shl = fn(xs: []Byte, x: Byte) []Byte { xs }\n",
		"generic":  "shl[a]: fn(xs: []a, x: a) []a { xs }\n",
	} {
		t.Run(name, func(t *testing.T) { checkLoopArrayCall(t, decl) })
	}
}

func TestMixedLoopPrepend(t *testing.T) {
	src := loopIndexTypes + arrayShr + strings.Replace(guardedMixedLoop, "out << b", "out >> b", 1)
	p, d := buildSelectiveFunctions(t, "lib", "answer: 1\n", src)
	f, _ := functionByName(p, "count")
	loop, ok := p.LoopBody(f.ID, f.Result)
	if !ok || !p.Valid() || len(d.Diagnostics) != 0 {
		t.Fatalf("missing prepend: %v", d.Formatted)
	}
	op := loop.Step[1].Operations[0]
	s := op.Shift
	provider, found := functionByName(p, "shr")
	if s == nil || s.Operator != "shr" || s.written || !found || s.Callee != provider.ID || s.Result != s.Input ||
		s.Element != loop.Locals[1].Value.Operations[0].Result || src[op.Origin.Start:op.Origin.End] != "out >> b" {
		t.Fatal(op)
	}
	f.loop.Step[1].Operations[0].Shift.Operator = "shl"
	if _, ok := p.LoopBody(f.ID, f.Result); ok || p.Valid() {
		t.Fatal("accepted changed shift direction")
	}
}

var loopArrayForms = []struct{ name, expr string }{
	{"shl", "out << b"}, {"shl", "shl(out, b)"}, {"shl", "out.shl(b)"},
	{"shr", "out >> b"}, {"shr", "shr(out, b)"}, {"shr", "out.shr(b)"},
	{"shl", "shl((out), (b))"}, {"push", "push(out, b)"}, {"push", "out.push(b)"},
}

func checkLoopArrayCall(t *testing.T, decl string) {
	for _, form := range loopArrayForms {
		name, expr := form.name, form.expr
		t.Run(expr, func(t *testing.T) {
			src := loopIndexTypes + strings.Replace(decl, "shl", name, 1) + strings.Replace(guardedMixedLoop, "out << b", expr, 1)
			p, d := buildSelectiveFunctions(t, "lib", "answer: 1\n", src)
			f, _ := functionByName(p, "count")
			provider, _ := functionByName(p, name)
			loop, ok := p.LoopBody(f.ID, f.Result)
			if !ok || !p.Valid() || len(d.Diagnostics) != 0 {
				t.Fatalf("missing loop: %v", d.Formatted)
			}
			op := loop.Step[1].Operations[0]
			shift := op.Shift
			want := provider.Result
			if provider.Generic {
				want = loop.Initial[1].Operations[0].Result
			}
			if shift == nil || shift.Operator != name || !shift.Callee.Valid() || shift.Callee != provider.ID || shift.Result != want ||
				shift.written != strings.Contains(expr, "(") ||
				src[op.Origin.Start:op.Origin.End] != expr || src[shift.Left.Start:shift.Left.End] != "out" ||
				src[shift.Right.Start:shift.Right.End] != "b" || shift.receiver != strings.Contains(expr, ".") {
				t.Fatal(op)
			}
			for _, wrong := range []FunctionID{0, f.ID} {
				f.loop.Step[1].Operations[0].Shift.Callee = wrong
				if _, ok := p.LoopBody(f.ID, f.Result); ok || p.Valid() {
					t.Fatal("lost selected provider")
				}
			}
		})
	}
}

func TestMixedLoopArrayCallSignature(t *testing.T) {
	for _, params := range []string{"x: Byte, y: 0", "x: ...Byte", "x: Byte, y: ...Byte"} {
		for _, form := range loopArrayForms {
			expr := form.expr
			decl := form.name + " = fn(xs: []Byte, " + params + ") []Byte { xs }\n"
			src := loopIndexTypes + decl + strings.Replace(guardedMixedLoop, "out << b", expr, 1)
			p, d := buildSelectiveFunctions(t, "lib", "answer: 1\n", src)
			if len(d.Diagnostics) != 1 || d.Diagnostics[0].Code != "ARRAY_SHIFT_MISMATCH" {
				t.Errorf("%s with %s: wrong diagnostic: %v", expr, params, d.Formatted)
			} else if at := d.Diagnostics[0].Origin.Primary; src[at.Start:at.End] != expr {
				t.Errorf("wrong location: %v", at)
			}
			f, _ := functionByName(p, "count")
			if _, ok := p.LoopBody(f.ID, f.Result); ok || f.loop != nil || !p.Valid() {
				t.Errorf("%s with %s: accepted unrecorded adaptation: %v", expr, params, d.Formatted)
			}
		}
	}
}

func TestMixedLoopArrayCallReject(t *testing.T) {
	for _, expr := range []string{"shl(out,b)", "out.shl(b)", "shr(out,b)", "out.shr(b)", "out >> j", "shl(out,b,b)", "shl(out,b,*)", "shl(out,missing)", "other.shl(b)", "shl(out, j)"} {
		for _, decl := range []string{"", "shl = fn(xs: []Byte, x: Byte) []Byte { xs }\n"} {
			if decl != "" && (expr == "shl(out,b)" || expr == "out.shl(b)") {
				continue
			}
			p, _ := buildSelectiveFunctions(t, "lib", "answer: 1\n", loopIndexTypes+decl+strings.Replace(guardedMixedLoop, "out << b", expr, 1))
			f, _ := functionByName(p, "count")
			if !p.Valid() || f.loop != nil {
				t.Fatalf("unexpected checked loop for %s %s", decl, expr)
			}
		}
	}
}
