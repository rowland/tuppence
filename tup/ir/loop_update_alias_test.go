package ir

import (
	"strings"
	"testing"
)

func TestMixedLoopUpdateAliasOwner(t *testing.T) {
	const push = "push = fn(xs: []Byte, item: Byte) []Byte { shl(xs, item) }\n"
	src := loopIndexTypes + push + strings.Replace(forwardCopy, "(j + 1, out << b)", "next = push(out,b)\n        temp = next\n        last = temp\n        (j, last)", 1)
	build := func(text string) (IndexedProgram, Function) {
		p, d := buildSelectiveFunctions(t, "lib", "", text)
		f, ok := functionByName(p, "copy")
		if !ok || !p.Valid() || len(d.Diagnostics) != 0 || f.loop == nil {
			t.Fatal(d.Formatted)
		}
		return p, f
	}
	_, other := build(strings.Replace(src, "last = temp", "last = next", 1))
	_, carry := build(strings.Replace(src, "(j, last)", "(j, temp)", 1))
	for _, change := range []string{"region", "delete", "definition", "step"} {
		p, f := build(src)
		l := f.loop
		switch change {
		case "region":
			l.Locals[4].Value = other.loop.Locals[4].Value
		case "delete":
			l.Locals[3] = l.Locals[4]
			l.Locals = l.Locals[:4]
			l.Locals[3].Value = other.loop.Locals[4].Value
			l.Step[1].Operations[0].Uses[0].Parameter--
		case "definition":
			l.Locals[4].Definition.Start++
			l.Locals[4].Definition.End++
		case "step":
			l.Step[1] = carry.loop.Step[1]
		}
		l.operands, l.parameters = l.stageReads()
		_, ok := p.LoopBody(f.ID, f.Parameters[0].Type)
		if valid := p.Valid(); ok || valid {
			t.Errorf("%s: query=%v valid=%v", change, ok, valid)
		}
	}
}

func TestMixedLoopUpdateAliasBoundary(t *testing.T) {
	for _, rhs := range []string{"mut next", "shl(next,b)", "out"} {
		src := loopIndexTypes + strings.Replace(forwardCopy, "(j + 1, out << b)", "next = shl(out,b)\n        alias = "+rhs+"\n        (j + 1, alias)", 1)
		p, d := buildSelectiveFunctions(t, "lib", "", src)
		f, ok := functionByName(p, "copy")
		if !ok || !p.Valid() || f.loop != nil || len(p.Calls) != 0 {
			t.Errorf("%s: unexpected publication: %v", rhs, d.Formatted)
		}
	}
}

func TestMixedLoopUpdateAliasReplay(t *testing.T) {
	const push = "push = fn(xs: []Byte, item: Byte) []Byte { shl(xs, item) }\n"
	for _, tc := range []struct{ step, codes string }{
		{"(missing(j), last)", "BODY_CALL_UNRESOLVED"},
		{"(last, last)", "BODY_LOOP_SHAPE"},
		{"(j, last, j)", "BODY_LOOP_SHAPE"},
		{"last = out\n        (j, last)", "BODY_DUPLICATE_BINDING"},
		{"last = missing(last)\n        (unknown(j), last)", "BODY_DUPLICATE_BINDING BODY_CALL_UNRESOLVED BODY_CALL_UNRESOLVED"},
		{"(j, out)", ""},
	} {
		src := loopIndexTypes + push + strings.Replace(forwardCopy, "(j + 1, out << b)", "next = push(out,b)\n        temp = next\n        last = temp\n        "+tc.step, 1)
		p, d := buildSelectiveFunctions(t, "lib", "", src)
		f, ok := functionByName(p, "copy")
		var codes []string
		for _, diag := range d.Diagnostics {
			codes = append(codes, string(diag.Code))
		}
		// Only the independent provider body survives rollback.
		if !ok || !p.Valid() || f.loop != nil || len(p.Calls) != 1 || p.Calls[0].Name != "shl" || strings.Join(codes, " ") != tc.codes {
			t.Errorf("%s: calls=%v, diagnostics=%v", tc.step, p.Calls, d.Formatted)
		}
		if strings.Contains(tc.step, "unknown") && len(d.Diagnostics) == 3 {
			for i, want := range []string{"last", "missing(last)", "unknown(j)"} {
				at := d.Diagnostics[i].Origin.Primary
				if src[at.Start:at.End] != want {
					t.Errorf("%s: got %q", want, src[at.Start:at.End])
				}
			}
		}
	}
}

func TestMixedLoopUpdateAlias(t *testing.T) {
	const push = "push[a] = fn(xs: []a, item: a) []a { shl(x: item, xs: xs) }\n"
	for _, tc := range []struct {
		body  string
		names []string
	}{
		{"copy = next\n        (j + 1, copy)", []string{"next", "copy"}},
		{"copy = next\n        out = copy\n        (j + 1, out)", []string{"next", "copy", "out"}},
	} {
		src := loopIndexTypes + push + strings.Replace(forwardCopy, "(j + 1, out << b)", "next = push(item: b, xs: out)\n        "+tc.body, 1)
		p, d := buildSelectiveFunctions(t, "lib", "", src)
		f, _ := functionByName(p, "copy")
		l, ok := p.LoopBody(f.ID, f.Parameters[0].Type)
		if !ok || !p.Valid() || len(d.Diagnostics) != 0 || len(l.Locals) != 2+len(tc.names) {
			t.Errorf("%s: missing alias loop: %v", tc.body, d.Formatted)
			continue
		}
		producer := l.Locals[2].Value.Operations[0]
		if producer.Shift == nil || producer.Uses[0].Parameter != 6 || producer.Uses[1].Parameter != 4 {
			t.Fatal(producer)
		}
		for i, name := range tc.names {
			local := l.Locals[i+2]
			ref := l.Step[1]
			if i+1 < len(tc.names) {
				ref = l.Locals[i+3].Value
			}
			op := ref.Operations[0]
			if local.Name != name || src[local.Definition.Start:local.Definition.End] != name ||
				len(ref.Operations) != 1 || op.Shift != nil || op.Call.Valid() || op.Result != producer.Result ||
				len(op.Uses) != 1 || op.Uses[0].Parameter != 7+i || op.Uses[0].Name != name ||
				op.Uses[0].Origin != ref.Origin || src[ref.Origin.Start:ref.Origin.End] != name {
				t.Fatal(name, op)
			}
		}
		if len(tc.names) == 2 {
			alias := &f.loop.Locals[3].Value
			alias.Origin.Start++
			alias.Origin.End++
			alias.Operations[0].Origin = alias.Origin
			alias.Operations[0].Uses[0].Origin = alias.Origin
			f.loop.operands, f.loop.parameters = f.loop.stageReads()
			if _, ok := p.LoopBody(f.ID, f.Parameters[0].Type); ok || p.Valid() {
				t.Fatal("accepted moved alias read")
			}
		} else {
			// An equal-width earlier array has the same type, but was not written here.
			u := &f.loop.Locals[4].Value.Operations[0].Uses[0]
			u.Name, u.Parameter = "next", 7
			f.loop.operands, f.loop.parameters = f.loop.stageReads()
			if _, ok := p.LoopBody(f.ID, f.Parameters[0].Type); ok || p.Valid() {
				t.Fatal("accepted retargeted alias")
			}
		}
	}
}
