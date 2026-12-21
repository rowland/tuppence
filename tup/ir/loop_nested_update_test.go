package ir

import (
	"strings"
	"testing"
)

const nestedPush = arrayShr + `push[a] = fn(xs: []a, item: a) []a { shl(x: item, xs: xs) }
front[a] = fn(xs: []a, item: a) []a { shr(x: item, xs: xs) }
`

func TestMixedLoopNestedUpdate(t *testing.T) {
	for _, tc := range []struct {
		expr, heads string
		index       int
	}{
		{"push(push(item: b, xs: out), b)", "push push", 0},
		{"out.front(item: b).front(item: b)", "front front", 0},
		{"push(xs: out, item: b).front(item: b)", "push front", 0},
		{"push(item: b, xs: out.front(b))", "front push", 1},
		{"push(1: b, 0: push(out,b).front(b))", "push front push", 1},
		{"push(out,b) >> b", "push shr", 0},
		{"(out << b) >> b", "shl shr", 0},
	} {
		for _, named := range []bool{true, false} {
			body := "(j + 1, " + tc.expr + ")"
			if named {
				body = "twice = " + tc.expr + "\n        (j + 1, twice)"
			}
			src := loopIndexTypes + nestedPush + strings.Replace(forwardCopy, "(j + 1, out << b)", body, 1)
			p, d := buildSelectiveFunctions(t, "lib", "", src)
			f, _ := functionByName(p, "copy")
			l, ok := p.LoopBody(f.ID, f.Parameters[0].Type)
			if !ok || !p.Valid() || len(d.Diagnostics) != 0 {
				t.Errorf("%s: missing chain %v", body, d.Formatted)
				continue
			}
			r := l.Step[1]
			if named {
				r = l.Locals[2].Value
			}
			heads := strings.Fields(tc.heads)
			if len(r.Operations) != len(heads) || len(l.shifts) != len(heads) || src[r.Origin.Start:r.Origin.End] != tc.expr {
				t.Fatal(body, r)
			}
			typ := l.slotType(1, 0)
			for i, op := range r.Operations {
				provider, _ := functionByName(p, heads[i])
				if op.Name != "" || op.Shift == nil || op.Shift.Input != typ || op.Plan.Function != provider.ID || op.Shift.Result != op.Result {
					t.Fatal(body, op)
				}
				if i > 0 {
					k := 0
					if i == len(heads)-1 {
						k = tc.index
					}
					if op.Uses[k] != (BodyUse{Origin: r.Operations[i-1].Origin, Definition: i}) || op.Uses[1-k].Name != "b" || op.Plan.Arguments[k].Parameter != 0 || op.Plan.Arguments[k].Source.Type != typ {
						t.Fatal(body, op)
					}
				}
				typ = op.Result
			}
		}
	}
}

func TestMixedLoopNestedUpdateTypes(t *testing.T) {
	const providers = `push = fn(xs: []Byte, item: Byte) []Byte { xs }
front = fn(xs: []Byte, item: Byte) []Byte { xs }
`
	const body = "twice = front(item: b, xs: push(out,b))\n        alias = twice\n        (j, push(alias,b))"
	src := loopIndexTypes + providers + strings.Replace(forwardCopyBody, "(j + 1, out << b)", body, 1)
	p, d := buildSelectiveFunctions(t, "lib", "", src)
	f, _ := functionByName(p, "copy")
	l, ok := p.LoopBody(f.ID, f.Parameters[0].Type)
	if !ok || !p.Valid() || len(d.Diagnostics) != 0 {
		t.Fatal(d.Formatted)
	}
	push, _ := functionByName(p, "push")
	front, _ := functionByName(p, "front")
	ops := l.Locals[2].Value.Operations
	if push.Result == front.Result || push.Result == l.slotType(1, 0) || ops[0].Result != push.Result || ops[1].Shift.Input != push.Result || ops[1].Result != front.Result || l.Locals[3].Value.Operations[0].Result != front.Result || l.Step[1].Operations[0].Shift.Input != front.Result {
		t.Fatal(push.Result, front.Result, ops)
	}
	f.loop.Locals[2].Value.Operations[1].Shift.Input = l.slotType(1, 0)
	if _, ok := p.LoopBody(f.ID, f.Parameters[0].Type); ok || p.Valid() {
		t.Fatal("accepted reservation as inner result")
	}
}

func TestMixedLoopNestedUpdateRecovery(t *testing.T) {
	const expr = "shl(shl(out,b),b)"
	const aliases = "src = out\n        x = b\n        arr = src\n        y = x\n        "
	for _, tc := range []struct{ body, want string }{
		{aliases + "(bad(j),shl(arr,y))", "BODY_CALL_UNRESOLVED:bad(j)"},
		{aliases + "(bad(j),shl(shl(arr,y),x))", "BODY_CALL_UNRESOLVED:bad(j)"},
		{aliases + "next = shl(arr,y)\n        (bad(j),shl(next,x))", "BODY_CALL_UNRESOLVED:bad(j)"},
		{aliases + "(y,missing(j))", "BODY_LOOP_SHAPE:y;BODY_CALL_UNRESOLVED:missing(j)"},
		{aliases + "(arr,missing(j))", "BODY_LOOP_SHAPE:arr;BODY_CALL_UNRESOLVED:missing(j)"},
		{aliases + "y = missing(x)\n        (bad(j),shl(arr,y))", "BODY_DUPLICATE_BINDING:y;BODY_CALL_UNRESOLVED:missing(x);BODY_CALL_UNRESOLVED:bad(j)"},
		{aliases + "next = shl(shl(arr,wrong: y),x)\n        (bad(j),arr)", "ARRAY_SHIFT_MISMATCH:shl(arr,wrong: y);BODY_CALL_UNRESOLVED:bad(j)"},
		{aliases + "next = shl(arr,y)\n        (j,shl(src,x))", ""},
		{aliases + "next = shl(arr,y)\n        (j,arr)", ""},
		{"y = out\n        (bad(j),shl(y,b))", "BODY_CALL_UNRESOLVED:bad(j)"},
		{"y = out\n        (bad(j),y.shl(b))", "BODY_CALL_UNRESOLVED:bad(j)"},
		{"y = out\n        (bad(j),shl(x: b, xs: y))", "BODY_CALL_UNRESOLVED:bad(j)"},
		{"y = out\n        (bad(j),shl(shl(y,b),b))", "BODY_CALL_UNRESOLVED:bad(j)"},
		{"y = out\n        next = shl(y,b)\n        (bad(j),next)", "BODY_CALL_UNRESOLVED:bad(j)"},
		{"(bad(j), add(missing(out,j),j))", "BODY_CALL_UNRESOLVED:bad(j);BODY_CALL_UNRESOLVED:missing(out,j)"},
		{"(j, take(shl(out,b),j))", "PARSED_CALL_ARGS_UNSUPPORTED:shl(out,b)"},
		{"(bad(j), take(shl(out,b),j))", "PARSED_CALL_ARGS_UNSUPPORTED:shl(out,b);BODY_CALL_UNRESOLVED:bad(j)"},
		{"(" + expr + ",missing(j))", "BODY_LOOP_SHAPE:" + expr + ";BODY_CALL_UNRESOLVED:missing(j)"},
		{"(missing(j)," + expr + ")", "BODY_CALL_UNRESOLVED:missing(j)"},
		{"(j,out," + expr + ")", "BODY_LOOP_SHAPE:(j,out," + expr + ")"},
		{"twice = " + expr + "\n        (twice,missing(j))", "BODY_LOOP_SHAPE:twice;BODY_CALL_UNRESOLVED:missing(j)"},
		{"twice = " + expr + "\n        (j,out)", ""},
		{"twice = " + expr + "\n        (j,shl(out,b))", ""},
		{"twice = shl(shl(out,wrong: b),b)\n        (missing(j),out)", "ARRAY_SHIFT_MISMATCH:shl(out,wrong: b);BODY_CALL_UNRESOLVED:missing(j)"},
		{"(missing(j),shl(shl(out,b),wrong: b))", "ARRAY_SHIFT_MISMATCH:shl(shl(out,b),wrong: b);BODY_CALL_UNRESOLVED:missing(j)"},
	} {
		src := loopIndexTypes + "take = fn(xs: []Byte, i: Int) []Byte { xs }\n" + strings.Replace(forwardCopy, "(j + 1, out << b)", tc.body, 1)
		p, d := buildSelectiveFunctions(t, "lib", "", src)
		f, ok := functionByName(p, "copy")
		var got []string
		for _, diag := range d.Diagnostics {
			at := diag.Origin.Primary
			got = append(got, string(diag.Code)+":"+src[at.Start:at.End])
		}
		if !ok || !p.Valid() || f.loop != nil || len(p.Calls) != 0 || strings.Join(got, ";") != tc.want {
			t.Errorf("%s: published=%v calls=%d got %v, want %s", tc.body, f.loop != nil, len(p.Calls), got, tc.want)
		}
	}
}

func TestMixedLoopNestedUpdateOwner(t *testing.T) {
	build := func(inner string) (IndexedProgram, Function) {
		src := loopIndexTypes + arrayShr + strings.Replace(forwardCopy, "out << b", "shl(x: b, xs: shr("+inner+"(out,b),b))", 1)
		p, d := buildSelectiveFunctions(t, "lib", "", src)
		f, ok := functionByName(p, "copy")
		if !ok || !p.Valid() || f.loop == nil || len(d.Diagnostics) != 0 {
			t.Fatal(d.Formatted)
		}
		return p, f
	}
	_, other := build("shr")
	for _, change := range []string{"source", "skip", "payload", "plan", "span", "name", "slot", "truncate"} {
		p, f := build("shl")
		l := f.loop
		r := &l.Step[1]
		last := &r.Operations[2]
		switch change {
		case "source":
			*r = other.loop.Step[1]
		case "skip":
			last.Uses[1].Definition = 1
		case "payload":
			last.Uses[0].Definition = 2
		case "plan":
			last.Plan.Arguments[1].Parameter = 1
		case "span":
			last.Uses[1].Origin = r.Operations[0].Origin
		case "name":
			last.Uses[1].Name = "out"
		case "slot":
			last.Uses[1].Parameter = 4
		case "truncate":
			r.Operations = r.Operations[:2]
		}
		l.operands, l.parameters = l.stageReads()
		if _, ok := p.LoopBody(f.ID, f.Parameters[0].Type); ok || p.Valid() {
			t.Error("accepted", change)
		}
	}
}
