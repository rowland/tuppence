package ir

import (
	"strings"
	"testing"
)

func TestMixedLoopInlineUpdateShape(t *testing.T) {
	for _, expr := range []string{"next << b", "shl(next,b)", "next.shl(b)", "shl(x: b, xs: next)"} {
		for _, sibling := range []string{"out", "missing(j)"} {
			src := loopIndexTypes + strings.Replace(forwardCopy, "(j + 1, out << b)", "next = shl(out,b)\n        ("+expr+", "+sibling+")", 1)
			p, d := buildSelectiveFunctions(t, "lib", "", src)
			f, ok := functionByName(p, "copy")
			want := "BODY_LOOP_SHAPE:" + expr
			if sibling != "out" {
				want += ";BODY_CALL_UNRESOLVED:" + sibling
			}
			var got []string
			for _, diag := range d.Diagnostics {
				at := diag.Origin.Primary
				got = append(got, string(diag.Code)+":"+src[at.Start:at.End])
			}
			if !ok || !p.Valid() || f.loop != nil || len(p.Calls) != 0 || strings.Join(got, ";") != want {
				t.Errorf("%s %s: %v", expr, sibling, d.Formatted)
			}
		}
	}
}

func TestMixedLoopInlineUpdateWidth(t *testing.T) {
	const push = "push[a] = fn(xs: []a, item: a) []a { shl(x: item, xs: xs) }\n"
	for _, tc := range []struct{ step, before, after string }{
		{"(j + 1, out, push(next, b))", "", ""},
		{"(next.push(b), out, missing(j))", "", ";BODY_CALL_UNRESOLVED:missing(j)"},
		{"(absent, out, shl(x: b, xs: next))", "BODY_UNDEFINED_IDENTIFIER:absent;", ""},
		{"(j, out, push(next, wrong: b))", "ARRAY_SHIFT_MISMATCH:push(next, wrong: b);", ""},
		{"(j, out, next << b)", "", ""},
		{"(j, push(next, b), missing(j, n))", "", ";BODY_CALL_UNRESOLVED:missing(j, n)"},
		{"(j, out, push(next, absent))", "BODY_UNDEFINED_IDENTIFIER:absent;", ""},
	} {
		src := loopIndexTypes + push + strings.Replace(forwardCopy, "(j + 1, out << b)", "next = push(item: b, xs: out)\n        "+tc.step, 1)
		p, d := buildSelectiveFunctions(t, "lib", "", src)
		f, ok := functionByName(p, "copy")
		var got []string
		for _, diag := range d.Diagnostics {
			at := diag.Origin.Primary
			got = append(got, string(diag.Code)+":"+src[at.Start:at.End])
		}
		want := tc.before + "BODY_LOOP_SHAPE:" + tc.step + tc.after
		if !ok || !p.Valid() || f.loop != nil || len(p.Calls) != 0 || strings.Join(got, ";") != want {
			t.Errorf("%s: calls=%d diagnostics=%v, want %s", tc.step, len(p.Calls), got, want)
		}
	}
}

func TestMixedLoopUpdateChainReplay(t *testing.T) {
	for _, tc := range []struct{ rest, want string }{
		{"(j, next)", ""},
		{"(j, temp)", ""},
		{"(j, shl(next,b))", ""},
		{"fork = shl(temp,b)\n        (j, fork)", ""},
		{"(missing(j), last)", "BODY_CALL_UNRESOLVED:missing(j)"},
		{"(missing(j), shl(last,b))", "BODY_CALL_UNRESOLVED:missing(j)"},
		{"(last, last)", "BODY_LOOP_SHAPE:last"},
		{"last = shl(last,b)\n        (j, last)", "BODY_DUPLICATE_BINDING:last"},
		{"bad = shl(last,wrong: b)\n        (missing(j), last)", "ARRAY_SHIFT_MISMATCH:shl(last,wrong: b);BODY_CALL_UNRESOLVED:missing(j)"},
	} {
		src := loopIndexTypes + strings.Replace(forwardCopy, "(j + 1, out << b)", "next = shl(out,b)\n        temp = next\n        last = shl(temp,b)\n        "+tc.rest, 1)
		p, d := buildSelectiveFunctions(t, "lib", "", src)
		f, ok := functionByName(p, "copy")
		var got []string
		for _, diag := range d.Diagnostics {
			s := diag.Origin.Primary
			got = append(got, string(diag.Code)+":"+src[s.Start:s.End])
		}
		if !ok || !p.Valid() || f.loop != nil || len(p.Calls) != 0 || strings.Join(got, ";") != tc.want {
			t.Errorf("%s: published=%v calls=%d diagnostics=%v", tc.rest, f.loop != nil, len(p.Calls), d.Formatted)
		}
	}
}

func TestMixedLoopUpdateChainOwner(t *testing.T) {
	const body = "next = shl(out,b)\n        temp = next\n        last = shl(temp,b)\n        (j, last)"
	build := func(body string) (IndexedProgram, Function) {
		p, d := buildSelectiveFunctions(t, "lib", "", loopIndexTypes+strings.Replace(forwardCopy, "(j + 1, out << b)", body, 1))
		f, ok := functionByName(p, "copy")
		if !ok || !p.Valid() || f.loop == nil || len(d.Diagnostics) != 0 {
			t.Fatal(d.Formatted)
		}
		return p, f
	}
	_, other := build(strings.Replace(body, "shl(temp,b)", "shl(next,b)", 1))
	for _, change := range []string{"replace", "swap", "truncate", "extra", "plan"} {
		p, f := build(body)
		l := f.loop
		clone, ok := p.LoopBody(f.ID, f.Parameters[0].Type)
		if !ok || len(clone.shifts) != 2 {
			t.Fatal("missing proofs")
		}
		clone.shifts[1].head = ""
		if !p.Valid() {
			t.Fatal("shared source proof")
		}
		switch change {
		case "replace":
			l.Locals[4].Value = other.loop.Locals[4].Value
		case "swap":
			l.shifts[0], l.shifts[1] = l.shifts[1], l.shifts[0]
		case "truncate":
			l.shifts = l.shifts[:1]
		case "extra":
			l.shifts = append(l.shifts, l.shifts[1])
		case "plan":
			l.Locals[4].Value.Operations[0].Plan.Arguments[0].Parameter = 1
		}
		l.operands, l.parameters = l.stageReads()
		_, ok = p.LoopBody(f.ID, f.Parameters[0].Type)
		if valid := p.Valid(); ok || valid {
			t.Errorf("%s: query=%v valid=%v", change, ok, valid)
		}
	}
}

func TestMixedLoopUpdateChainTypes(t *testing.T) {
	const push = "push = fn(xs: []Byte, item: Byte) []Byte { xs }\n"
	const body = "next = push(out,b)\n        temp = next\n        (j, push(item: b, xs: temp))"
	src := loopIndexTypes + push + strings.Replace(forwardCopyBody, "(j + 1, out << b)", body, 1)
	p, d := buildSelectiveFunctions(t, "lib", "", src)
	f, _ := functionByName(p, "copy")
	provider, _ := functionByName(p, "push")
	l, ok := p.LoopBody(f.ID, f.Parameters[0].Type)
	if !ok || !p.Valid() || len(d.Diagnostics) != 0 {
		t.Fatal(d.Formatted)
	}
	first, last := l.Locals[2].Value.Operations[0], l.Step[1].Operations[0]
	if first.Shift.Input != l.slotType(1, 0) || first.Shift.Input == provider.Result || first.Result != provider.Result ||
		last.Shift.Input != provider.Result || last.Result != provider.Result || last.Plan.Function != provider.ID ||
		last.Uses[0].Parameter != 6 || last.Uses[1].Parameter != 8 || last.Plan.Arguments[1].Source.Type != provider.Result {
		t.Fatal(first, last)
	}
	f.loop.Step[1].Operations[0].Shift.Input = first.Shift.Input
	if _, ok := p.LoopBody(f.ID, f.Parameters[0].Type); ok || p.Valid() {
		t.Fatal("accepted reservation as provider result")
	}
}

func TestMixedLoopUpdateChain(t *testing.T) {
	const push = "push[a] = fn(xs: []a, item: a) []a { shl(x: item, xs: xs) }\n"
	for _, tc := range []struct{ first, rest, last string }{
		{"shl(out,b)", "alias = shl(next,b)\n        (j + 1, alias)", "shl(next,b)"},
		{"push(item: b, xs: out)", "twice = push(next, b)\n        (j + 1, twice)", "push(next, b)"},
		{"push(out,b)", "temp = next\n        (j + 1, push(item: b, xs: temp))", "push(item: b, xs: temp)"},
		{"out << b", "temp = next\n        twice = temp << b\n        (j + 1, twice.push(b))", "twice.push(b)"},
	} {
		t.Run(tc.last, func(t *testing.T) {
			src := loopIndexTypes + push + strings.Replace(forwardCopy, "(j + 1, out << b)", "next = "+tc.first+"\n        "+tc.rest, 1)
			p, d := buildSelectiveFunctions(t, "lib", "", src)
			f, _ := functionByName(p, "copy")
			l, ok := p.LoopBody(f.ID, f.Parameters[0].Type)
			if !ok || !p.Valid() || len(d.Diagnostics) != 0 {
				t.Fatalf("missing chain: %v", d.Formatted)
			}
			typ := l.slotType(1, 0)
			var last string
			check := func(r CheckedRegion) {
				op := r.Operations[0]
				if op.Shift == nil {
					return
				}
				if op.Shift.Input != typ || op.Shift.Result != op.Result || op.Plan.Function != op.Shift.Callee {
					t.Fatal(op)
				}
				last = src[op.Origin.Start:op.Origin.End]
				typ = op.Result
			}
			for _, local := range l.Locals {
				check(local.Value)
			}
			check(l.Step[1])
			if last != tc.last {
				t.Fatal(last)
			}
		})
	}
}
