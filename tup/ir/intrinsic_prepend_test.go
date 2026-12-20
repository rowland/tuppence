package ir

import (
	"os"
	"testing"
)

func TestIntrinsicPrependRaw(t *testing.T) {
	p, report := buildSelectiveFunctions(t, "lib", "", appendTypes+`front[a]: fn(items: []a, item: a) []a { internal.prepend(items, item) }
shl = fn(xs: []Byte, x: Byte) []Byte { internal.prepend(xs, x) }
shr = fn(xs: []Other, x: Other) []Other { xs }`)
	if len(report.Diagnostics) != 0 || !p.Valid() || len(p.Intrinsics) != 2 || len(p.Calls) != 0 {
		t.Fatalf("%v; intrinsics=%v", report.Formatted, p.Intrinsics)
	}
	for _, name := range []string{"front", "shl", "shr"} {
		fn, found := functionByName(p, name)
		body, ok := p.IntrinsicImplementation(fn.ID)
		if !found || ok != (name != "shr") {
			t.Fatalf("%s: found=%v body=%+v", name, found, body)
		}
		if ok && (body.Signature != (IntrinsicSignature{Name: "prepend"}) || body.Signature.IsAppend() || body.Operands != [3]int{0, 1}) {
			t.Fatalf("%s: %+v", name, body)
		}
	}
}

func TestIntrinsicPrependRejects(t *testing.T) {
	for _, src := range []string{
		"fn(xs: []a, x: a) []a { internal.prepend(x, xs) }",
		"fn(xs: []a, x: a) []a { internal.prepend(xs, x.0) }",
		"fn(xs: []a, x: a) []a { internal.prepend[Byte](xs, x) }",
		"fn(xs: []a, x: Byte) []a { internal.prepend(xs, x) }",
		"fn(xs: []a, x: a) []Other { internal.prepend(xs, x) }",
	} {
		p, report := buildSelectiveFunctions(t, "lib", "", appendTypes+"front[a]: "+src+"\n")
		if len(report.Diagnostics) != 1 || report.Diagnostics[0].Code != "INVALID_INTRINSIC" || len(p.Intrinsics) != 0 || len(p.Calls) != 0 {
			t.Errorf("%s: %v; intrinsics=%v", src, report.Formatted, p.Intrinsics)
		}
	}
}

func TestIntrinsicPrependSelection(t *testing.T) {
	core, err := os.ReadFile("../../lib/core-array.tup")
	if err != nil {
		t.Fatal(err)
	}
	p, report := buildSelectiveFunctions(t, "lib", "", appendTypes+string(core)+`
bytes = fn(xs: []Byte, x: Byte) []Byte { shr(xs,x) }
others = fn(xs: []Other, x: Other) []Other { shr[Other](xs,x) }`)
	fn, found := functionByName(p, "shr")
	if len(report.Diagnostics) != 0 || !p.Valid() || !found || !fn.Generic || len(p.Calls) != 2 {
		t.Fatalf("%v; shr=%+v calls=%d", report.Formatted, fn, len(p.Calls))
	}
	for i, c := range p.Calls {
		array, _ := p.Types.Find(c.Arguments[0].Type)
		selected := p.FindCallCandidatesWithResolution(c)
		id, result, mismatch := p.resolveArrayShift(c, array)
		body, ok := p.IntrinsicImplementation(id)
		if len(c.SelectorTypes) != i || len(selected.Functions) != 1 || selected.Functions[0] != fn.ID ||
			mismatch || id != fn.ID || result != array.ID || !ok || !body.Signature.IsPrepend() || body.Signature.IsAppend() {
			t.Fatalf("%+v: %+v shift=%d -> %d body=%+v", c, selected, id, result, body)
		}
	}
	bad := p.Calls[0]
	bad.SelectorTypes = p.Calls[1].SelectorTypes
	if len(p.FindCallCandidates(bad)) != 0 {
		t.Fatal("accepted shr[Other] for []Byte and Byte")
	}
	for i := range p.Intrinsics {
		body := &p.Intrinsics[i]
		if body.Owner != fn.ID {
			continue
		}
		body.Signature.Checked = true
		if _, ok := p.IntrinsicImplementation(fn.ID); ok || p.Valid() {
			t.Fatal("accepted fallible prepend")
		}
		body.Signature.Checked = false
		body.Operands[1] = 0
		if _, ok := p.IntrinsicImplementation(fn.ID); ok || p.Valid() {
			t.Fatal("accepted repeated operand")
		}
	}
}
