package ir

import "testing"

const appendTypes = `Byte = type(internal.U8)
Other = type(internal.U8)
`

func TestIntrinsicAppend(t *testing.T) {
	for _, src := range []string{
		"shl = fn(xs: []Byte, x: Byte) []Byte { internal.append(xs, x) }",
		"grow = fn(items: []Other, item: Other) []Other { internal.append(items, item) }",
	} {
		p, report := buildSelectiveFunctions(t, "lib", "", appendTypes+src+"\n")
		if len(report.Diagnostics) != 0 || len(p.Intrinsics) != 1 || len(p.Calls) != 0 || !p.Valid() {
			t.Fatalf("%s: %v; intrinsics=%v", src, report.Formatted, p.Intrinsics)
		}
		call := p.Intrinsics[0]
		fn, ok := p.Functions.Find(call.Owner)
		if !ok || len(fn.Parameters) != 2 {
			t.Fatal(fn)
		}
		input, _ := p.Types.Find(fn.Parameters[0].Type)
		result, _ := p.Types.Find(fn.Result)
		if call.Signature != (IntrinsicSignature{Name: "append"}) || call.Operands != [3]int{0, 1} || input.Element != fn.Parameters[1].Type || result.Element != input.Element {
			t.Fatalf("%+v: %+v", call, fn)
		}
	}
}

func TestIntrinsicAppendGeneric(t *testing.T) {
	p, report := buildSelectiveFunctions(t, "lib", "", appendTypes+`shl[[]Byte]: fn(xs: []Byte, x: Byte) []Byte { internal.append(xs, x) }
shl[a]: fn(xs: []a, x: a) []a { internal.append(xs, x) }
bytes = fn(xs: []Byte, x: Byte) []Byte { shl(xs, x) }
others = fn(xs: []Other, x: Other) []Other { shl(xs, x) }
grow[a]: fn(items: []a, item: a) []a { internal.append(items, item) }`)
	if len(report.Diagnostics) != 0 || !p.Valid() || len(p.Calls) != 2 || len(p.Functions) != 5 || len(p.Intrinsics) != 3 {
		t.Fatalf("%v\n%s", report.Formatted, p.Dump())
	}
	for i, call := range p.Calls {
		want := p.Functions[i]
		selected := p.FindCallCandidatesWithResolution(call)
		body, ok := p.IntrinsicImplementation(want.ID)
		if len(selected.Functions) != 1 || selected.Functions[0] != want.ID || want.Generic != (i == 1) || !ok || !body.Signature.IsAppend() {
			t.Fatalf("%+v: %+v, %+v", call, selected, body)
		}
	}
	// Both signatures use the spelling a, but each declaration owns its binder.
	generic, grow := &p.Functions[1], p.Functions[4]
	if _, ok := p.IntrinsicImplementation(grow.ID); !ok {
		t.Fatal("missing renamed append")
	}
	generic.Parameters, generic.Result = grow.Parameters, grow.Result
	if _, ok := p.IntrinsicImplementation(generic.ID); ok || p.Valid() {
		t.Fatal("accepted another declaration's binder")
	}
}

func TestIntrinsicAppendRequiresInternalNamespace(t *testing.T) {
	p, report := buildSelectiveFunctions(t, "lib", "", appendTypes+"shl = fn(internal: []Byte, x: Byte) []Byte { internal.append(internal, x) }\n")
	if len(p.Intrinsics) != 0 {
		t.Fatal(p.Intrinsics)
	}
	for _, diag := range report.Diagnostics {
		if diag.Code == "INVALID_INTRINSIC" {
			t.Fatal(report.Formatted)
		}
	}
}

func TestIntrinsicAppendEnclosingShadow(t *testing.T) {
	for _, outer := range []string{"outer = fn(internal: Byte) Byte {\n", "outer = fn(b: Byte) Byte {\n internal = b\n"} {
		p, d := buildSelectiveFunctions(t, "lib", "", appendTypes+outer+` shl = fn(xs: []Byte, x: Byte) []Byte { internal.append(xs, x) }
 internal
}`)
		if len(p.Intrinsics) != 0 || !p.Valid() {
			t.Errorf("shadowed intrinsic: %s %v %v", outer, p.Intrinsics, d.Formatted)
		}
	}
}

func TestIntrinsicAppendNamedBindings(t *testing.T) {
	for stmt, want := range map[string]int{
		"(internal, y) = (internal: b, y: b)":    0,
		"(internal: x, y) = (x: b, y: b)":        0,
		"(x: internal, y) = (internal: b, y: b)": 1,
		"(x, y) = (x: b, y: b)":                  1,
	} {
		src := appendTypes + "outer = fn(b: Byte) Byte {\n " + stmt + `
 grow = fn(xs: []Byte, x: Byte) []Byte { internal.append(xs, x) }
 b
}`
		p, d := buildSelectiveFunctions(t, "lib", "", src)
		if len(p.Intrinsics) != want || !p.Valid() {
			t.Errorf("%s: got %v diagnostics %v", stmt, p.Intrinsics, d.Formatted)
		}
	}
}

func TestIntrinsicAppendRejects(t *testing.T) {
	for _, src := range []string{
		"fx(xs: []Byte, x: Byte) []Byte { internal.append(xs, x) }",
		"fn(xs: []Byte, x: Other) []Byte { internal.append(xs, x) }",
		"fn(xs: []Byte, x: Byte) []Other { internal.append(xs, x) }",
		"fn(xs: [4]Byte, x: Byte) []Byte { internal.append(xs, x) }",
		"fn(xs: []Byte, x: Byte) [4]Byte { internal.append(xs, x) }",
		"fn(xs: []Byte, x: Byte) []Byte { internal.append(xs, x.0) }",
		"fn(xs: []Byte, x: Byte) []Byte { internal.append(xs.0, x) }",
		"fn(xs: []Byte, x: Byte) []Byte { internal.append(x, xs) }",
		"fn(xs: []Byte, x: Byte) []Byte { internal.append(xs) }",
		"fn(xs: []Byte, x: Byte) []Byte { internal.append[Byte](xs, x) }",
		"fn(xs: []Byte, x: Byte, y: Byte) []Byte { internal.append(xs, x) }",
	} {
		p, report := buildSelectiveFunctions(t, "lib", "", appendTypes+"shl = "+src+"\n")
		if len(report.Diagnostics) != 1 || report.Diagnostics[0].Code != "INVALID_INTRINSIC" || len(p.Intrinsics) != 0 || len(p.Calls) != 0 {
			t.Errorf("%s: %v; intrinsics=%v", src, report.Formatted, p.Intrinsics)
		}
	}
}

func TestIntrinsicAppendGenericRejects(t *testing.T) {
	for _, src := range []string{
		"[a]: fx(xs: []a, x: a) []a { internal.append(xs, x) }",
		"[a]: fn(xs: []a, x: a) []a { internal.append(x, xs) }",
		"[a]: fn(xs: []a, x: a) []a { internal.append(xs, x.0) }",
		"[a]: fn(xs: []a, x: Byte) []a { internal.append(xs, x) }",
		"[a]: fn(xs: []a, x: a) []Byte { internal.append(xs, x) }",
		"[a, b]: fn(xs: []a, x: b) []a { internal.append(xs, x) }",
		"[a]: fn(xs: []Byte, x: Byte) []Byte { internal.append(xs, x) }",
	} {
		p, report := buildSelectiveFunctions(t, "lib", "", appendTypes+"shl"+src+"\n")
		if len(report.Diagnostics) != 1 || report.Diagnostics[0].Code != "INVALID_INTRINSIC" || len(p.Intrinsics) != 0 || len(p.Calls) != 0 {
			t.Errorf("%s: %v; intrinsics=%v", src, report.Formatted, p.Intrinsics)
		}
	}
}

func TestIntrinsicAppendVerification(t *testing.T) {
	p, report := buildSelectiveFunctions(t, "lib", "", appendTypes+"shl = fn(xs: []Byte, x: Byte) []Byte { internal.append(xs, x) }\n")
	if len(p.Intrinsics) != 1 || !p.Valid() {
		t.Fatal(report.Formatted)
	}
	c := &p.Intrinsics[0]
	c.Signature.Checked = true
	if p.Valid() {
		t.Error("accepted fallible append")
	}
	c.Signature.Checked = false
	c.Operands[1] = 0
	if p.Valid() {
		t.Error("accepted repeated operand")
	}
	c.Operands[1] = 1
	for j := range p.Functions {
		if p.Functions[j].ID == c.Owner {
			p.Functions[j].Effect = Effectful
		}
	}
	if p.Valid() {
		t.Error("accepted effectful append")
	}
}
