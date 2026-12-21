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

func TestMixedLoopArrayLabels(t *testing.T) {
	for _, decl := range []string{
		"push = fn(xs: []Byte, item: Byte) []Byte { xs }\n",
		arrayShl + "push[a] = fn(xs: []a, item: a) []a { shl(x: item, xs: xs) }\n",
	} {
		for _, expr := range []string{
			"push(item: b, xs: out)", "push(xs: out, item: b)", "push(out, item: b)",
			"push(1: b, 0: out)", "push(item: b, 0: out)", "out.push(item: b)", "out.push(1: b)",
		} {
			t.Run(expr, func(t *testing.T) {
				src := loopIndexTypes + decl + strings.Replace(forwardCopyBody, "out << b", expr, 1)
				p, d := buildSelectiveFunctions(t, "lib", "", src)
				f, _ := functionByName(p, "copy")
				provider, _ := functionByName(p, "push")
				l, ok := p.LoopBody(f.ID, f.Parameters[0].Type)
				if !ok || !p.Valid() || len(d.Diagnostics) != 0 {
					t.Fatalf("missing loop: %v", d.Formatted)
				}
				op := l.Step[1].Operations[0]
				s := op.Shift
				if s == nil || s.Callee != provider.ID || s.Input != l.Initial[1].Operations[0].Result || s.Element != l.Locals[1].Value.Operations[0].Result ||
					op.Plan.Function != provider.ID || len(op.Plan.Arguments) != 2 || len(op.Uses) != 2 || s.receiver != strings.Contains(expr, ".") {
					t.Fatal(op)
				}
				for i, u := range op.Uses {
					slot := i
					if strings.Index(expr, "b") < strings.Index(expr, "out") {
						slot = 1 - i
					}
					span := []Span{s.Left, s.Right}[i]
					a := op.Plan.Arguments[i]
					if a.Parameter != slot || a.Adaptation != AdaptExact || u.Name != []string{"out", "b"}[slot] || u.Origin != span || src[span.Start:span.End] != u.Name {
						t.Fatal(u, a)
					}
					if a.Source.Ordinal != nil {
						*a.Source.Ordinal = 9
					}
				}
				if !p.Valid() {
					t.Fatal("query aliases ordinal")
				}
				stored := &f.loop.Step[1].Operations[0]
				stored.Plan.Arguments[0].Parameter = stored.Plan.Arguments[1].Parameter
				if _, ok := p.LoopBody(f.ID, f.Parameters[0].Type); ok || p.Valid() {
					t.Fatal("accepted forged formal slot")
				}
			})
		}
	}
}

func TestMixedLoopArrayLabelEvidence(t *testing.T) {
	const providers = `put[a] = fn(xs: []a, x: a) []a { xs }
put = fn(xs: []Byte, y: Byte) []Byte { xs }
`
	// Both declarations are visible. Dropping x would select the concrete one.
	src := loopIndexTypes + providers + strings.Replace(guardedMixedLoop, "out << b", "put(x: b, xs: out)", 1)
	p, d := buildRelaySource(t, src, "")
	f, _ := functionByName(p, "count")
	if !p.Valid() || len(d.Diagnostics) != 0 || f.loop == nil {
		t.Fatal(d.Formatted)
	}
	fn, _ := p.findFunction(f.loop.Step[1].Operations[0].Shift.Callee)
	if !fn.Generic || !strings.Contains(p.Dump(), "labels=[x xs] slots=[1 0]") {
		t.Fatal("lost labels or selected wrong provider")
	}
	other, d := buildRelaySource(t, strings.Replace(src, "put(x:", "put(y:", 1), "")
	g, _ := functionByName(other, "count")
	if !other.Valid() || len(d.Diagnostics) != 0 || g.loop == nil {
		t.Fatal(d.Formatted)
	}
	f.loop.Step[1] = g.loop.Step[1]
	if _, ok := p.LoopBody(f.ID, f.Result); ok || p.Valid() {
		t.Fatal("accepted equal-span call transplant")
	}
	stale, _ := buildRelaySource(t, src, "put(y: b, xs: out)")
	h, _ := functionByName(stale, "count")
	if h.loop != nil {
		t.Fatal("accepted stale label")
	}
}

func TestMixedLoopArrayLabelReject(t *testing.T) {
	for _, expr := range []string{
		"shl(x: b, x: out)", "shl(1: b, 1: out)", "shl(x: b, 1: out)", "shl(out, 0: b)", "out.shl(0: b)",
		"shl(2: b, 0: out)", "shl(y: b, xs: out)", "shl(xs: b, x: out)", "shl(x: pos, xs: out)",
		"shl(x: b, xs: out)", "out.shl(x: b)", // valid labels, shadowed head
	} {
		src := loopIndexTypes + arrayShl + strings.Replace(guardedMixedLoop, "out << b", expr, 1)
		if expr == "shl(x: b, xs: out)" || expr == "out.shl(x: b)" {
			src = strings.ReplaceAll(src, "pos", "shl")
		}
		p, d := buildSelectiveFunctions(t, "lib", "", src)
		f, _ := functionByName(p, "count")
		if !p.Valid() || f.loop != nil || len(p.Calls) != 0 || len(d.Diagnostics) != 1 || d.Diagnostics[0].Code != "ARRAY_SHIFT_MISMATCH" {
			t.Errorf("%s: %v", expr, d.Formatted)
		} else if at := d.Diagnostics[0].Origin.Primary; src[at.Start:at.End] != expr {
			t.Errorf("%s: %v", expr, at)
		}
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
