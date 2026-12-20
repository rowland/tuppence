package ir

import (
	"strings"
	"testing"
)

const loopTypes = conditionalTypes + `gt? = fn(a: Int,b: Int) Bool { internal.gt?(a.0,b.0) }
sub = fn(a: Int,b: Int) Int { internal.sub(a.0,b.0) }
`
const loopDown = loopTypes + `down = fn(x: Int) Int { for n = x; n > 0 { n - 1 } }`

func TestCheckedLoop(t *testing.T) {
	p := buildParsedSignatureTestProgram(t, loopDown)
	if !p.Valid() || !strings.Contains(p.Dump(), "loop owner=") || len(p.Calls) != 2 {
		t.Fatalf("no checked loop: %d calls", len(p.Calls))
	}
	fn, _ := functionByName(p, "down")
	l, ok := p.LoopBody(fn.ID, fn.Result)
	gt, _ := functionByName(p, "gt?")
	sub, _ := functionByName(p, "sub")
	truth, _ := functionByName(p, "true?")
	if !ok || l.Result != 0 || len(l.Initial) != 1 || l.Initial[0].Operations[0].Uses[0].Parameter != 1 || l.Truth.Predicate != truth.ID {
		t.Fatal(l)
	}
	cond, step := l.Condition.Operations[0], l.Step[0].Operations[0]
	if cond.Plan.Function != gt.ID || cond.Uses[0].Parameter != 2 || cond.Plan.Arguments[1].Source.IntegerLiteral.Text != "0" || step.Plan.Function != sub.ID || step.Uses[0].Parameter != 2 || step.Plan.Arguments[1].Source.IntegerLiteral.Text != "1" {
		t.Fatal(l)
	}
}

const loopRotate = loopTypes + `rotate = fn(x: Int, y: Int, k: Int) Int {
 first, _, _ = for a, b, n = (x, y, k); n > 0 { (b, a, n - 1) }
 first
}`

func TestCheckedLoopOutputSlot(t *testing.T) {
	p := buildParsedSignatureTestProgram(t, loopRotate)
	fn, _ := functionByName(p, "rotate")
	if fn.loop == nil || !p.Valid() {
		t.Fatal("missing valid projection")
	}
	for name, change := range map[string]func(*CheckedLoop){
		"discarded result": func(l *CheckedLoop) { l.Result = 1 },
		"swapped outputs":  func(l *CheckedLoop) { l.Outputs[0], l.Outputs[1] = l.Outputs[1], l.Outputs[0]; l.Result = 1 },
		"missing":          func(l *CheckedLoop) { l.Outputs = nil },
		"extra binding":    func(l *CheckedLoop) { l.Outputs[2].Name = "x" },
		"renamed":          func(l *CheckedLoop) { l.Outputs[0].Name = "other" },
		"discard site":     func(l *CheckedLoop) { l.Outputs[1].Definition.Start++; l.Outputs[1].Definition.End++ },
		"use":              func(l *CheckedLoop) { l.Outputs[0].Use.Start++; l.Outputs[0].Use.End++ },
		"evidence":         func(l *CheckedLoop) { l.outputs[0].Name = "other" },
	} {
		t.Run(name, func(t *testing.T) {
			bad, ok := p.LoopBody(fn.ID, fn.Result)
			if !ok {
				t.Fatal("missing original loop")
			}
			change(bad)
			if !p.Valid() {
				t.Fatal("query aliases stored evidence")
			}
			original := *fn.loop
			defer func() { *fn.loop = original }()
			*fn.loop = *bad
			if _, ok := p.LoopBody(fn.ID, fn.Result); ok {
				t.Error("query accepted corrupted output")
			}
			if p.Valid() {
				t.Error("snapshot accepted corrupted output")
			}
		})
	}
}

func TestCheckedLoopTuple(t *testing.T) {
	for i, names := range []string{"first, _, _", "_, first, _", "_, _, first"} {
		src := strings.Replace(loopRotate, "first, _, _", names, 1)
		p := buildParsedSignatureTestProgram(t, src)
		fn, _ := functionByName(p, "rotate")
		l, ok := p.LoopBody(fn.ID, fn.Result)
		if !ok || !p.Valid() || l.Result != i || len(l.Initial) != 3 || l.Condition.Operations[0].Uses[0].Parameter != 6 {
			t.Fatalf("missing or wrong projected loop: %+v", l)
		}
		if len(l.Outputs) != 3 {
			t.Fatal(l.Outputs)
		}
		for j, name := range strings.Split(names, ", ") {
			o := l.Outputs[j]
			if o.Name != name || src[o.Definition.Start:o.Definition.End] != name || (j != i && o.Use != (Span{})) || (j == i && src[o.Use.Start:o.Use.End] != name) {
				t.Fatal(o)
			}
		}
		for j, want := range []int{5, 4, 6} {
			if l.Initial[j].Operations[0].Uses[0].Parameter != j+1 || l.Step[j].Operations[0].Uses[0].Parameter != want {
				t.Fatal(l)
			}
		}
	}
}
func TestCheckedLoopZeroAndShadow(t *testing.T) {
	src := strings.Replace(loopDown, "n = x; n > 0 { n - 1 }", "x = x; x > 0; x - 1 {}", 1)
	p := buildParsedSignatureTestProgram(t, src)
	fn, _ := functionByName(p, "down")
	l, ok := p.LoopBody(fn.ID, fn.Result)
	if !ok || len(fn.Parameters) != 1 || l.Initial[0].Operations[0].Uses[0].Parameter != 1 || l.Condition.Operations[0].Uses[0].Parameter != 2 || l.Step[0].Operations[0].Uses[0].Parameter != 2 {
		t.Fatal(l)
	}
	src = strings.Replace(loopDown, "n = x", "n = 0", 1)
	p = buildParsedSignatureTestProgram(t, src)
	fn, _ = functionByName(p, "down")
	l, ok = p.LoopBody(fn.ID, fn.Result)
	if !ok || l.Initial[l.Result].Operations[0].Integer.IntegerLiteral.Text != "0" || !l.Initial[0].constructor.Valid() {
		t.Fatal(l)
	}
}

func TestCheckedLoopLocal(t *testing.T) {
	src := strings.Replace(loopRotate, "{ (b, a, n - 1) }", "{ z = n - 1\n (b, a, z) }", 1)
	p := buildParsedSignatureTestProgram(t, src)
	fn, _ := functionByName(p, "rotate")
	l, ok := p.LoopBody(fn.ID, fn.Result)
	if !ok || !p.Valid() || len(p.Calls) != 2 || l.Step[2].Operations[0].Uses[0].Parameter != 7 {
		t.Fatal(l)
	}
}

func TestCheckedLoopLocalEvidence(t *testing.T) {
	src := strings.Replace(loopRotate, "(b, a, n - 1)", "n = n - 1\n x = sub(x, n)\n (x, n, n)", 1)
	p := buildParsedSignatureTestProgram(t, src)
	fn, _ := functionByName(p, "rotate")
	l, ok := p.LoopBody(fn.ID, fn.Result)
	if !ok || !p.Valid() || len(l.Locals) != 2 || len(p.Calls) != 3 || !strings.Contains(p.Dump(), "local n definition=") {
		t.Fatal(l)
	}
	for _, local := range l.Locals {
		d := local.Definition
		if src[d.Start:d.End] != local.Name {
			t.Fatal(local)
		}
	}
	first, second := l.Locals[0].Value.Operations[0], l.Locals[1].Value.Operations[0]
	if first.Uses[0].Parameter != 6 || second.Uses[0].Parameter != 1 || second.Uses[1].Parameter != 7 || l.Step[0].Operations[0].Uses[0].Parameter != 8 || l.Step[1].Operations[0].Uses[0].Parameter != 7 || l.Step[2].Operations[0].Uses[0].Parameter != 7 {
		t.Fatal(l)
	}
	first.Plan.Arguments[1].Source.IntegerLiteral.Magnitude[0]++
	second.Uses[0].Parameter = 0
	l.Locals[0].Name = "bad"
	if !p.Valid() {
		t.Fatal("aliased locals")
	}
	for name, corrupt := range map[string]func(*CheckedLoop){
		"file":      func(l *CheckedLoop) { l.Locals[0].Definition.File++ },
		"length":    func(l *CheckedLoop) { l.Locals[0].Definition.End++ },
		"order":     func(l *CheckedLoop) { l.Locals[1].Definition = l.Locals[0].Definition },
		"rhs":       func(l *CheckedLoop) { l.Locals[0].Definition = l.Locals[0].Value.Operations[0].Uses[0].Origin },
		"forward":   func(l *CheckedLoop) { l.Locals[0].Value.Operations[0].Uses[0].Parameter = 7 },
		"shadow":    func(l *CheckedLoop) { l.Step[1].Operations[0].Uses[0].Parameter = 6 },
		"condition": func(l *CheckedLoop) { l.Condition.Operations[0].Uses[0].Parameter = 7 },
		"plan":      func(l *CheckedLoop) { l.Locals[0].Value.Operations[0].Plan.Function = 0 },
	} {
		t.Run(name, func(t *testing.T) {
			p := buildParsedSignatureTestProgram(t, src)
			fn, _ := functionByName(p, "rotate")
			corrupt(fn.loop)
			if _, ok := p.LoopBody(fn.ID, fn.Result); ok || p.Valid() {
				t.Fatal("accepted forged local")
			}
		})
	}
}

func TestCheckedLoopLocalDeniedWrites(t *testing.T) {
	for _, name := range []string{"z", "n", "x"} {
		for _, rhs := range []string{"n - 1", "sub(n, n)", "1", "missing", "1 / 0", "sub(n, missing)", "sub(sub(missing, n), n)", "sub(n, 1 / 0)", "missing > 0", "n > missing", "gt?(missing, 0)"} {
			src := strings.Replace(loopDown, "{ n - 1 }", "{ "+name+" = n - 1\n "+name+" = "+rhs+"\n "+name+" }", 1)
			p, r := buildSelectiveFunctions(t, "lib", "", src)
			want := map[string]int{"BODY_DUPLICATE_BINDING": 1}
			if strings.Contains(rhs, "missing") {
				want["BODY_UNDEFINED_IDENTIFIER"] = 1
			}
			if strings.Contains(rhs, "1 / 0") {
				want["INTEGER_DIVISION_BY_ZERO"] = 1
			}
			for _, d := range r.Diagnostics {
				want[string(d.Code)]--
			}
			for _, n := range want {
				if n != 0 {
					t.Errorf("%s = %s: %v", name, rhs, r.Formatted)
					break
				}
			}
			fn, _ := functionByName(p, "down")
			if fn.loop != nil || len(p.Calls) != 0 {
				t.Fatal("published rejected write")
			}
		}
	}
}

func TestCheckedLoopPrefixEvidence(t *testing.T) {
	src := loopTypes + `down = fn(x: Int) Int {
 x = x - 1
 k = x.sub(1)
 z = Int(0)
 for k = k.sub(1); k > z {
  z = k - z
  z - 1
 }
}`
	p := buildParsedSignatureTestProgram(t, src)
	fn, _ := functionByName(p, "down")
	l, ok := p.LoopBody(fn.ID, fn.Result)
	if !ok || !p.Valid() || len(l.Prefix) != 3 || len(fn.Parameters) != 1 || fn.Parameters[0].Name != "x" || !strings.Contains(p.Dump(), "prefix z definition=") {
		t.Fatal(l)
	}
	for i, region := range []CheckedRegion{l.Prefix[0].Value, l.Prefix[1].Value, l.Initial[0], l.Condition, l.Locals[0].Value, l.Step[0]} {
		want := [][]int{{1}, {2}, {3}, {5, 4}, {5, 4}, {6}}[i]
		for j, slot := range want {
			if region.Operations[0].Uses[j].Parameter != slot {
				t.Fatal(i, region)
			}
		}
	}
	l.Prefix[0].Name = "bad"
	l.Prefix[1].Value.Operations[0].Uses[0].Parameter = 0
	l.Prefix[2].Value.Operations[0].Plan.Arguments[0].Source.IntegerLiteral.Text = "99"
	if !p.Valid() {
		t.Fatal("aliased prefix")
	}
	for name, corrupt := range map[string]func(*CheckedLoop){
		"file":   func(l *CheckedLoop) { l.Prefix[0].Definition.File++ },
		"order":  func(l *CheckedLoop) { l.Prefix[0].Definition = l.Prefix[1].Definition },
		"self":   func(l *CheckedLoop) { l.Prefix[0].Value.Operations[0].Uses[0].Parameter = 2 },
		"hidden": func(l *CheckedLoop) { l.Prefix[1].Value.Operations[0].Uses[0].Parameter = 1 },
		"header": func(l *CheckedLoop) { l.Initial[0].Operations[0].Uses[0].Parameter = 5 },
		"plan":   func(l *CheckedLoop) { l.Prefix[2].Value.Operations[0].Plan.Function = 0 },
	} {
		t.Run(name, func(t *testing.T) {
			saved, _ := p.LoopBody(fn.ID, fn.Result)
			corrupt(fn.loop)
			if _, ok := p.LoopBody(fn.ID, fn.Result); ok || p.Valid() {
				t.Fatal("accepted corrupt prefix")
			}
			*fn.loop = *saved
		})
	}
}

func TestCheckedLoopPrefixRollback(t *testing.T) {
	for _, tc := range []struct{ body, want string }{
		{"z = Int(0)\n for n = x; n { n - 1 }", ""},
		{"z = Int(0)\n a = 1\n for n = x; n > z { n - a }", ""},
		{"z = Int(0)\n a = gt?(x, z)\n for n = x; n > z { n - 1 }", ""},
		{"z = Int(0)\n for n = x; n > later { later = n - z\n later - 1 }", "BODY_UNDEFINED_IDENTIFIER"},
		{"z = Int(0)\n for n = x; n > z { a = mut n - 1\n a }", ""},
		{"z = Int(0)\n z, _ = for n, k = (x, z); n > z { (n - 1,k) }\n z", "BODY_DUPLICATE_BINDING"},
		{"z = Int(0)\n bad = Int(missing)\n for n = bad; n > z { n - other }", "BODY_UNDEFINED_IDENTIFIER,BODY_UNDEFINED_IDENTIFIER"},
		{"z = Int(0)\n for n = x; n > z { missing - n }", "BODY_UNDEFINED_IDENTIFIER"},
		{"z = Int(0)\n z = x - 1\n for n = x; n > z { n - 1 }", "BODY_DUPLICATE_BINDING"},
		{"z = Int(0)\n for n = x; n > z { a = 1\n n - a }", ""},
		{"z = Int(0)\n for n = x; n > z { (n, n) }", "BODY_LOOP_SHAPE"},
	} {
		p, r := buildSelectiveFunctions(t, "lib", "", loopTypes+"down = fn(x: Int) Int { "+tc.body+" }")
		fn, _ := functionByName(p, "down")
		var codes []string
		for _, d := range r.Diagnostics {
			codes = append(codes, string(d.Code))
		}
		if !p.Valid() || fn.loop != nil || len(p.Calls) != 0 || strings.Join(codes, ",") != tc.want {
			t.Errorf("%s: calls=%d %v", tc.body, len(p.Calls), r.Formatted)
		}
		for _, f := range p.Functions {
			if f.Storage.Valid() {
				t.Errorf("%s: leaked constructor", tc.body)
			}
		}
	}
}

func TestCheckedLoopPrefixErrors(t *testing.T) {
	for _, tc := range []struct{ prefix, want string }{
		{"good = x - 1\n bad = n - 1\n dep = bad - 1", "n"},
		{"good = x - 1\n bad = missing - 1\n dep = bad - 1", "missing"},
	} {
		src := strings.Replace(loopDown, "for n = x; n > 0 { n - 1 }", tc.prefix+"\n for n = dep; n > bad { n - other }", 1)
		p, r := buildSelectiveFunctions(t, "lib", "", src)
		fn, _ := functionByName(p, "down")
		if !p.Valid() || fn.loop != nil || len(p.Calls) != 0 || len(r.Diagnostics) != 2 {
			t.Fatalf("calls=%d errors=%v", len(p.Calls), r.Formatted)
		}
		for i, name := range []string{tc.want, "other"} {
			if r.Diagnostics[i].Code != "BODY_UNDEFINED_IDENTIFIER" || !strings.HasSuffix(r.Formatted[i], "identifier "+name) {
				t.Fatal(r.Formatted)
			}
		}
		for _, f := range p.Functions {
			if f.Storage.Valid() {
				t.Fatal("leaked constructor")
			}
		}
	}
}

func TestCheckedLoopPrefixRecovery(t *testing.T) {
	const valid = `for n = x; n > z { n - 1 }`
	const mismatch = `for n,k = (x,z,x); n > z { (n - 1,k) }`
	const projected = "total, _ = for n,k = (x,z); n > z { (n - 1,k) }\n "
	const denied = "z = for n = x; n > 0 { n - 1 }\n "
	for _, tc := range []struct{ prefix, loop, want string }{
		{"", denied + "x", "BODY_DUPLICATE_BINDING"},
		{"", denied + "missing", "BODY_DUPLICATE_BINDING;BODY_UNDEFINED_IDENTIFIER"},
		{"", denied + "1 / 0", "BODY_DUPLICATE_BINDING;INTEGER_DIVISION_BY_ZERO"},
		{"", denied + "sub[Missing](x,z)", "BODY_DUPLICATE_BINDING;TYPE_NOT_FOUND"},
		{"", denied + "sub[Missing](Int(1),x)", "BODY_DUPLICATE_BINDING;TYPE_NOT_FOUND"},
		{"", denied + "sub[Bool](x,Int(1))", "BODY_DUPLICATE_BINDING;OVERLOAD_CALL_UNRESOLVED"},
		{"a = sub[Missing](Int(1),x)", valid, "TYPE_NOT_FOUND"},
		{"a = sub[Missing](x,Int(1))", valid, "TYPE_NOT_FOUND"},
		{"a = sub[Bool](Int(1),x)", valid, "OVERLOAD_CALL_UNRESOLVED"},
		{"a = sub[Bool](x,Int(1))", valid, "OVERLOAD_CALL_UNRESOLVED"},
		{"a = sub(Int(1),x)", valid, ""},
		{"a = sub(x,Int(1))", valid, ""},
		{"a = x - Int(1)", valid, ""},
		{"a = Int(1) - x", valid, ""},
		{"a = x > z\n c = a - Int(1)", valid, "BODY_CALL_UNRESOLVED"},
		{"a = x > z\n c = a > z", valid, "BODY_CALL_UNRESOLVED"},
		{"a = x > z\n c = sub[Missing](a,Int(1))", valid, "TYPE_NOT_FOUND"},
		{"a = x > z\n c = sub[Bool](Int(1),a)", valid, "OVERLOAD_CALL_UNRESOLVED"},
		{"a = gt?(x,z)\n c = sub[Missing](a,Int(1))", valid, "TYPE_NOT_FOUND"},
		{"a = x > z\n b = a\n c = sub[Bool](Int(1),b)", valid, "OVERLOAD_CALL_UNRESOLVED"},
		{"a = x > z\n c = sub(a,other)", valid, "BODY_UNDEFINED_IDENTIFIER"},
		{"a = x > z", valid, ""},
		{"a = x > 9223372036854775808", valid, "BODY_INTEGER_RANGE"},
		{"a = 9223372036854775808 > x", valid, "BODY_INTEGER_RANGE"},
		{"big = 9223372036854775808\n a = x > big", valid, "BODY_INTEGER_RANGE"},
		{"a = x > z\n a = a > z", valid, "BODY_DUPLICATE_BINDING;BODY_CALL_UNRESOLVED"},
		{"a = x > z\n a = a - z", valid, "BODY_DUPLICATE_BINDING;BODY_CALL_UNRESOLVED"},
		{"a = x > z\n b = a > z\n c = sub[Missing](b,x)", valid, "TYPE_NOT_FOUND;BODY_CALL_UNRESOLVED"},
		{"a = x > z\n b = a > z\n c = sub[Missing](x,b)", valid, "TYPE_NOT_FOUND;BODY_CALL_UNRESOLVED"},
		{"a = x > z\n b = a > z\n c = sub[Missing](x,x)", valid, "TYPE_NOT_FOUND;BODY_CALL_UNRESOLVED"},
		{"a = x > z\n a = a - z\n b = other", valid, "BODY_DUPLICATE_BINDING;BODY_UNDEFINED_IDENTIFIER;BODY_CALL_UNRESOLVED"},
		{"a = x > z\n a = a - z\n a = a > z", valid, "BODY_DUPLICATE_BINDING;BODY_DUPLICATE_BINDING;BODY_CALL_UNRESOLVED;BODY_CALL_UNRESOLVED"},
		{"a = x > z\n a = x > 9223372036854775808", valid, "BODY_INTEGER_RANGE;BODY_DUPLICATE_BINDING"},
		{"a = x > z\n a = missing > z", valid, "BODY_UNDEFINED_IDENTIFIER;BODY_DUPLICATE_BINDING"},
		{"", "z, _ = for n,k = (x,z); n > z { (n - 1,k) }\n sub[Missing](x,z)", "BODY_DUPLICATE_BINDING;TYPE_NOT_FOUND"},
		{"a = mut x", "a = for n = x; n > 0 { n - 1 }\n x", ""},
		{"a = 1", "a = for n = x; n > 0 { n - 1 }\n x", "BODY_DUPLICATE_BINDING"},
		{"", "z = for n = absent; n > 0 { n - 1 }\n missing", "BODY_UNDEFINED_IDENTIFIER;BODY_DUPLICATE_BINDING;BODY_UNDEFINED_IDENTIFIER"},
		{"", projected + "missing", "BODY_UNDEFINED_IDENTIFIER"},
		{"", projected + "sub[Missing](x,z)", "TYPE_NOT_FOUND"},
		{"", projected + "1 / 0", "INTEGER_DIVISION_BY_ZERO"},
		{"", projected + "total - other", "BODY_UNDEFINED_IDENTIFIER"},
		{"", projected + "(total,n,k)", "BODY_UNDEFINED_IDENTIFIER;BODY_UNDEFINED_IDENTIFIER"},
		{"", projected + "sub(x,z)", ""},
		{"", "total, _ = for n,k = (initbad,z); n > z { (n - stepbad,k) }\n total - other", "BODY_UNDEFINED_IDENTIFIER;BODY_UNDEFINED_IDENTIFIER;BODY_UNDEFINED_IDENTIFIER"},
		{"", "total = for n = x; n > z { n - 1 }\n total - other", "BODY_UNDEFINED_IDENTIFIER"},
		{"", "total = for n = initbad; n > testbad { n - stepbad }\n total - other", "BODY_UNDEFINED_IDENTIFIER;BODY_UNDEFINED_IDENTIFIER;BODY_UNDEFINED_IDENTIFIER;BODY_UNDEFINED_IDENTIFIER"},
		{"a = 1\n bad = missing - 1", valid, "BODY_UNDEFINED_IDENTIFIER"},
		{"a = (sub[Missing](x,z),x)", valid, "TYPE_NOT_FOUND"},
		{"a = (sub[Missing](x,z),other)", valid, "TYPE_NOT_FOUND;BODY_UNDEFINED_IDENTIFIER"},
		{"a = (sub[Bool](x,z),x)", valid, "OVERLOAD_CALL_UNRESOLVED"},
		{"a = (sub[Bool](x,z),other)", valid, "BODY_UNDEFINED_IDENTIFIER;OVERLOAD_CALL_UNRESOLVED"},
		{"a = (other,sub[Bool](x,z))", valid, "BODY_UNDEFINED_IDENTIFIER;OVERLOAD_CALL_UNRESOLVED"},
		{"a = (sub[Int](x,z),x)", valid, ""},
		{"a = (sub[Bool](x,*),x)", valid, "OVERLOAD_CALL_UNRESOLVED"},
		{"a = (sub[Bool](x,*),other)", valid, "BODY_UNDEFINED_IDENTIFIER;OVERLOAD_CALL_UNRESOLVED"},
		{"a = (sub[Missing](x,*),other)", valid, "TYPE_NOT_FOUND;BODY_UNDEFINED_IDENTIFIER"},
		{"a = (sub[Int](x,*),x)", valid, ""},
		{"sub = x - 1\n a = (sub[Bool](x,z),x)", valid, "PARSED_CALL_LOCAL_UNSUPPORTED"},
		{"sub = (x,z)\n a = (sub[Bool](x,*),other)", valid, "PARSED_CALL_LOCAL_UNSUPPORTED;BODY_UNDEFINED_IDENTIFIER"},
		{"sub = gt?(x,z)\n a = sub(x,z)", valid, "PARSED_CALL_LOCAL_UNSUPPORTED"},
		{"sub = x > z\n a = sub[Missing](x,z)", valid, "PARSED_CALL_LOCAL_UNSUPPORTED"},
		{"sub = sub[Int](x,*)\n a = sub(x,z)", valid, "PARSED_CALL_LOCAL_UNSUPPORTED"},
		{"sub = if x { x } else { z }\n a = sub(x,z)", valid, "PARSED_CALL_LOCAL_UNSUPPORTED"},
		{"sub = missing\n a = (sub(x,z),other)", valid, "BODY_UNDEFINED_IDENTIFIER;BODY_UNDEFINED_IDENTIFIER"},
		{"bad = missing\n sub = bad - 1\n a = (sub(x,z),other)", valid, "BODY_UNDEFINED_IDENTIFIER;BODY_UNDEFINED_IDENTIFIER"},
		{"bad = missing\n sub = (x,z)\n a = sub(x,z)", valid, "BODY_UNDEFINED_IDENTIFIER;PARSED_CALL_LOCAL_UNSUPPORTED"},
		{"sub = x - 1\n a = x - z", valid, "PARSED_CALL_LOCAL_UNSUPPORTED"},
		{"sub = x - 1\n x - z", valid, "PARSED_CALL_LOCAL_UNSUPPORTED"},
		{"sub = x - 1\n a = (x - z,other)", valid, "PARSED_CALL_LOCAL_UNSUPPORTED;BODY_UNDEFINED_IDENTIFIER"},
		{"sub = x - 1\n a = (x - z,x)", valid, "PARSED_CALL_LOCAL_UNSUPPORTED"},
		{"sub = mut missing\n b = sub\n a = b(x,z)", valid, "BODY_UNDEFINED_IDENTIFIER"},
		{"sub = missing\n b = sub\n a = (b(x,z),other)", valid, "BODY_UNDEFINED_IDENTIFIER;BODY_UNDEFINED_IDENTIFIER"},
		{"sub,c = (missing,x)\n b = sub\n a = b(x,z)", valid, "BODY_UNDEFINED_IDENTIFIER"},
		{"sub,b = (missing,x)", `for n = initbad; n > testbad { n - stepbad }`, "BODY_UNDEFINED_IDENTIFIER;BODY_UNDEFINED_IDENTIFIER;BODY_UNDEFINED_IDENTIFIER;BODY_UNDEFINED_IDENTIFIER"},
		{"a = (x,z)", `for n = initbad; n > testbad { n - stepbad }`, "BODY_UNDEFINED_IDENTIFIER;BODY_UNDEFINED_IDENTIFIER;BODY_UNDEFINED_IDENTIFIER"},
		{"sub = mut missing\n a = sub(x,z)", valid, "BODY_UNDEFINED_IDENTIFIER"},
		{"bad = missing\n sub = mut bad\n a = (sub(x,z),other)", valid, "BODY_UNDEFINED_IDENTIFIER;BODY_UNDEFINED_IDENTIFIER"},
		{"sub,b = (missing,x)\n a = sub(x,z)", valid, "BODY_UNDEFINED_IDENTIFIER"},
		{"bad = missing\n b,sub = (x,bad)\n a = (other,sub(x,z))", valid, "BODY_UNDEFINED_IDENTIFIER;BODY_UNDEFINED_IDENTIFIER"},
		{"sub,b = (x,missing)\n a = sub(x,z)", valid, "BODY_UNDEFINED_IDENTIFIER;PARSED_CALL_LOCAL_UNSUPPORTED"},
		{"sub,b = (x,1 / 0)\n a = sub(x,z)", valid, "INTEGER_DIVISION_BY_ZERO;PARSED_CALL_LOCAL_UNSUPPORTED"},
		{"sub,b = (1 / 0,x)\n a = sub(x,z)", valid, "INTEGER_DIVISION_BY_ZERO"},
		{"sub = mut x\n sub = missing\n a = sub(x,z)", valid, "BODY_UNDEFINED_IDENTIFIER;PARSED_CALL_LOCAL_UNSUPPORTED"},
		{"sub = x - 1\n a = gt?(x - z,z)", valid, "PARSED_CALL_LOCAL_UNSUPPORTED"},
		{"sub = x - 1\n a = (sub[Missing](x,z),other)", valid, "PARSED_CALL_LOCAL_UNSUPPORTED;BODY_UNDEFINED_IDENTIFIER"},
		{"sub = x - 1\n a = (sub(x,z),other)", valid, "PARSED_CALL_LOCAL_UNSUPPORTED;BODY_UNDEFINED_IDENTIFIER"},
		{"a = (Int[Bool](x),x)", valid, "OVERLOAD_CALL_UNRESOLVED"},
		{"a = (Int[Missing](x),other)", valid, "TYPE_NOT_FOUND;BODY_UNDEFINED_IDENTIFIER"},
		{"a = (sub[Bool](x,z) { it },x)", valid, "OVERLOAD_CALL_UNRESOLVED"},
		{"a = (sub[Missing](x,z) { it },other)", valid, "TYPE_NOT_FOUND;BODY_UNDEFINED_IDENTIFIER"},
		{"a = if x > z { sub[Bool](x,z) } else { z }", valid, "OVERLOAD_CALL_UNRESOLVED"},
		{"a = if x > z { sub[Missing](x,z) } else { other }", valid, "TYPE_NOT_FOUND;BODY_UNDEFINED_IDENTIFIER"},
		{"a = if missing { x } else { other }", valid, "BODY_UNDEFINED_IDENTIFIER;BODY_UNDEFINED_IDENTIFIER"},
		{"a = 1\n b = if x { 1 / 0 } else { x }", valid, "INTEGER_DIVISION_BY_ZERO"},
		{"a = if missing { left } else { right }", valid, "BODY_UNDEFINED_IDENTIFIER;BODY_UNDEFINED_IDENTIFIER;BODY_UNDEFINED_IDENTIFIER"},
		{"a = if x { y = sub(x,z)\n y } else { y }", valid, "BODY_UNDEFINED_IDENTIFIER"},
		{"a = (if missing { x } else { other },1 / 0)", valid, "BODY_UNDEFINED_IDENTIFIER;BODY_UNDEFINED_IDENTIFIER;INTEGER_DIVISION_BY_ZERO"},
		{"a = 1\n bad = missing > x", valid, "BODY_UNDEFINED_IDENTIFIER"},
		{"a = 1\n bad = (missing,other)", valid, "BODY_UNDEFINED_IDENTIFIER;BODY_UNDEFINED_IDENTIFIER"},
		{"a0 = 1\n a,b = (sub(missing,x),other)", valid, "BODY_UNDEFINED_IDENTIFIER;BODY_UNDEFINED_IDENTIFIER"},
		{"a0 = 1\n a,b = (Int(missing),other)", valid, "BODY_UNDEFINED_IDENTIFIER;BODY_UNDEFINED_IDENTIFIER"},
		{"a0 = 1\n b = x(missing)", valid, "BODY_UNDEFINED_IDENTIFIER"},
		{"a0 = 1\n b = (x(missing),other)", valid, "BODY_UNDEFINED_IDENTIFIER;BODY_UNDEFINED_IDENTIFIER"},
		{"a0 = 1\n b = (1 / 0 + missing, other)", valid, "INTEGER_DIVISION_BY_ZERO;BODY_UNDEFINED_IDENTIFIER;BODY_UNDEFINED_IDENTIFIER"},
		{"a0 = 1\n a,b = (x(1 / 0 + missing),other)", valid, "INTEGER_DIVISION_BY_ZERO;BODY_UNDEFINED_IDENTIFIER;BODY_UNDEFINED_IDENTIFIER"},
		{"a = 1\n bad = (x[1 / 0],other)", valid, "INTEGER_DIVISION_BY_ZERO;BODY_UNDEFINED_IDENTIFIER"},
		{"a = 1\n bad = Int(missing) > x", valid, "BODY_UNDEFINED_IDENTIFIER"},
		{"a = 1\n bad = (Int(missing), (other, 1 / 0))", valid, "BODY_UNDEFINED_IDENTIFIER;BODY_UNDEFINED_IDENTIFIER;INTEGER_DIVISION_BY_ZERO"},
		{"a = 1\n bad = sub(Int(missing), other)", valid, "BODY_UNDEFINED_IDENTIFIER;BODY_UNDEFINED_IDENTIFIER"},
		{"a = 1\n bad = (missing > x, Int(other))", valid, "BODY_UNDEFINED_IDENTIFIER;BODY_UNDEFINED_IDENTIFIER"},
		{"a = mut x\n bad = x > sub(missing,x)", valid, "BODY_UNDEFINED_IDENTIFIER"},
		{"a = x - 1\n a = Int(missing)", valid, "BODY_UNDEFINED_IDENTIFIER;BODY_DUPLICATE_BINDING"},
		{"a = mut Int(missing)", valid, "BODY_UNDEFINED_IDENTIFIER"},
		{"a = 1\n bad = missing > x", mismatch, "BODY_UNDEFINED_IDENTIFIER;BODY_LOOP_SHAPE"},
		{"a, b = (1,2)\n bad = missing - 1", valid, "BODY_UNDEFINED_IDENTIFIER"},
		{"sub(x,z)\n bad = missing - 1", valid, "BODY_UNDEFINED_IDENTIFIER"},
		{"a = 0\n bad = 1 / a", valid, "INTEGER_DIVISION_BY_ZERO"},
		{"a = mut x\n bad = missing - 1", valid, "BODY_UNDEFINED_IDENTIFIER"},
		{"a = 1\n z = x - 1", valid, "BODY_DUPLICATE_BINDING"},
		{"bad = missing - 1", mismatch, "BODY_UNDEFINED_IDENTIFIER;BODY_LOOP_SHAPE"},
		{"a = 1\n bad = missing - 1", mismatch, "BODY_UNDEFINED_IDENTIFIER;BODY_LOOP_SHAPE"},
	} {
		src := loopTypes + "\ndown = fn(x: Int) Int {\n z = x - 1\n " + tc.prefix + "\n " + tc.loop + "\n}"
		p, r := buildSelectiveFunctions(t, "lib", "", src)
		f, ok := functionByName(p, "down")
		var codes []string
		for _, d := range r.Diagnostics {
			codes = append(codes, d.Code)
		}
		if !ok || !p.Valid() || f.loop != nil || len(p.Calls) != 0 || strings.Join(codes, ";") != tc.want {
			t.Errorf("%s: want %s, got %v, calls=%d", src, tc.want, r.Formatted, len(p.Calls))
		}
		for _, fn := range p.Functions {
			if fn.Storage.Valid() {
				t.Error("leaked constructor")
			}
		}
	}
}

func TestCheckedLoopLocalErrors(t *testing.T) {
	src := strings.Replace(loopRotate, "n > 0 { (b, a, n - 1) }", `later > 0 {
  z = absent - 1
  later = z - 1
  k = other - 1
  (later, missing, k)
 }`, 1)
	p, r := buildSelectiveFunctions(t, "lib", "", src)
	fn, _ := functionByName(p, "rotate")
	want := []string{"later", "absent", "other", "missing"}
	if len(r.Diagnostics) != len(want) || fn.loop != nil || len(p.Calls) != 0 || !p.Valid() {
		t.Fatal(r.Formatted)
	}
	for i, s := range want {
		if r.Diagnostics[i].Code != "BODY_UNDEFINED_IDENTIFIER" || !strings.Contains(r.Formatted[i], s) {
			t.Fatal(r.Formatted)
		}
	}
	for _, f := range p.Functions {
		if f.Storage.Valid() {
			t.Fatal("leaked constructor")
		}
	}
}

func TestCheckedLoopIndependentErrors(t *testing.T) {
	src := strings.Replace(loopDown, "n > 0 { n - 1 }", "absent > 0 { n - missing }", 1)
	p, r := buildSelectiveFunctions(t, "lib", "", src)
	if len(p.Calls) != 0 || len(r.Diagnostics) != 2 || !strings.Contains(r.Formatted[0], "absent") || !strings.Contains(r.Formatted[1], "missing") {
		t.Fatal(r.Formatted)
	}
}

func TestCheckedLoopProjectedStep(t *testing.T) {
	const src = loopRotate + `
triple = fn(a: Int,b: Int,n: Int) (Int, Int, Int) { (a,b,n) }`
	for _, tc := range []struct{ condition, step, want string }{
		{"n > 0", "a - 1", "BODY_LOOP_SHAPE"},
		{"n > 0", "bad = n / (1 / 0)\n bad.abs(1)", "INTEGER_DIVISION_BY_ZERO"},
		{"n > 0", "bad = n / (1 / 0)\n bad.abs().missing()", "INTEGER_DIVISION_BY_ZERO"},
		{"n > 0", "bad = n / (1 / 0)\n bad.abs(missing)", "INTEGER_DIVISION_BY_ZERO;BODY_UNDEFINED_IDENTIFIER"},
		{"n > 0", "sub(a,b)", "BODY_LOOP_SHAPE"},
		{"bad > 0", "a - 1", "BODY_UNDEFINED_IDENTIFIER;BODY_LOOP_SHAPE"},
		{"n > 0", "missing", "BODY_UNDEFINED_IDENTIFIER"},
		{"n > 0", "1 / 0", "INTEGER_DIVISION_BY_ZERO"},
		{"n > 0", "triple(a,b,n)", ""},
		{"n > 0", "n > 1", "BODY_LOOP_SHAPE"},
		{"n > 0", "z = n - 1\n z > 0", "BODY_LOOP_SHAPE"},
		{"n > 0", "z = absent - 1\n z > 1", "BODY_UNDEFINED_IDENTIFIER"},
		{"n > 0", "z = absent - 1\n gt?(z,0)", "BODY_UNDEFINED_IDENTIFIER"},
		{"n > 0", "z = absent - 1\n z > missing", "BODY_UNDEFINED_IDENTIFIER;BODY_UNDEFINED_IDENTIFIER"},
		{"n > 0", "z = absent - 1\n n > z", "BODY_UNDEFINED_IDENTIFIER"},
		{"n > 0", "z = absent - 1\n z > sub(missing,n)", "BODY_UNDEFINED_IDENTIFIER;BODY_UNDEFINED_IDENTIFIER"},
		{"n > 0", "z = absent - 1\n z > 1 / 0", "BODY_UNDEFINED_IDENTIFIER;INTEGER_DIVISION_BY_ZERO"},
		{"n > 0", "z = absent - 1\n sub(missing,n) > z", "BODY_UNDEFINED_IDENTIFIER;BODY_UNDEFINED_IDENTIFIER"},
		{"n > 0", "z = n - 1\n z = missing > 0\n (b,a,z)", "BODY_UNDEFINED_IDENTIFIER;BODY_DUPLICATE_BINDING"},
		{"n > 0", "z = absent - 1\n (z > 0,missing,1 / 0)", "BODY_UNDEFINED_IDENTIFIER;BODY_UNDEFINED_IDENTIFIER;INTEGER_DIVISION_BY_ZERO"},
		{"n > 0", "gt?(n,0)", "BODY_LOOP_SHAPE"},
		{"n > 0", "missing > 1", "BODY_UNDEFINED_IDENTIFIER"},
		{"bad > 0", "missing > 1", "BODY_UNDEFINED_IDENTIFIER;BODY_UNDEFINED_IDENTIFIER"},
		{"n > 0", "(b,missing)", "BODY_UNDEFINED_IDENTIFIER;BODY_LOOP_SHAPE"},
		{"n > 0", "(missing,1 / 0)", "BODY_UNDEFINED_IDENTIFIER;INTEGER_DIVISION_BY_ZERO;BODY_LOOP_SHAPE"},
	} {
		t.Run(tc.condition+"/"+tc.step, func(t *testing.T) {
			replace := strings.NewReplacer("n > 0", tc.condition, "(b, a, n - 1)", tc.step)
			p, r := buildSelectiveFunctions(t, "lib", "", replace.Replace(src))
			fn, found := functionByName(p, "rotate")
			var codes []string
			for _, d := range r.Diagnostics {
				codes = append(codes, d.Code)
			}
			if !found || !p.Valid() || fn.loop != nil || len(p.Calls) != 0 || strings.Join(codes, ";") != tc.want {
				t.Fatalf("want %s and no loop or calls, got %v, loop=%v calls=%d", tc.want, r.Formatted, fn.loop, len(p.Calls))
			}
		})
	}
}

func TestCheckedLoopReject(t *testing.T) {
	for _, tc := range []struct{ src, old, repl, want string }{
		{loopRotate, "b, a, n - 1", "b, a", "BODY_LOOP_SHAPE"},
		{loopRotate, "(b, a, n - 1)", "a", "BODY_LOOP_SHAPE"},
		{loopRotate, "(x, y, k)", "(x, y)", "BODY_LOOP_SHAPE"},
		{loopDown, "n = x; n > 0 { n - 1 }", "sub = x; sub > 0 { sub - 1 }", ""},
		{loopRotate, "first, _, _", "first, _", "BODY_LOOP_SHAPE"},
		{loopRotate, "a, b, n = (x, y, k); n > 0 { (b, a, n - 1) }", "state = (x,y,k); k > 0 { state }", ""},
		{loopRotate, "b, a, n - 1", "b, a, gt?(n,0)", "BODY_LOOP_SHAPE"},
		{loopRotate, "n - 1", "missing - 1", "BODY_UNDEFINED_IDENTIFIER"},
		{loopRotate, "n > 0", "missing > 0", "BODY_UNDEFINED_IDENTIFIER"},
		{loopRotate, "x, y, k);", "x, a, k);", "BODY_UNDEFINED_IDENTIFIER"},
		{loopRotate, "a, b, n =", "a, a, n =", "BODY_UNDEFINED_IDENTIFIER"}, // b is still read in the step
		{loopRotate, "a, b, n = (x, y, k); n > 0 { (b, a, n - 1) }", "a, a, n = (x, y, k); n > 0 { (a, a, n - 1) }", ""},
		{loopRotate, "n > 0", "n", ""},
		{loopRotate, "{ (b, a, n - 1) }", "{ z = mut n - 1\n (b, a, z) }", ""},
		{loopDown, "{ n - 1 }", "; z { z = n - 1 }", ""},
		{loopDown, "{ n - 1 }", "{ sub = n - 1\n sub - 1 }", ""},
		{loopDown, "{ n - 1 }", "{ z = 1 + 2\n n - z }", ""},
		{loopDown, "{ n - 1 }", "{ z = 9223372036854775808\n n - (z - 9223372036854775807) }", ""},
		{loopDown, "{ n - 1 }", "{ z = n - 1\n missing - z }", "BODY_UNDEFINED_IDENTIFIER"},
		{loopDown, "{ n - 1 }", "{ z = n - 1\n z > 0 }", "BODY_LOOP_SHAPE"},
		{loopDown, "{ n - 1 }", "{ z = n - 1\n z = z - 1\n z }", "BODY_DUPLICATE_BINDING"},
		{loopDown, "n - 1", "(n, n)", "BODY_LOOP_SHAPE"},
		{loopDown, "n - 1", "n > 1", "BODY_LOOP_SHAPE"},
		{loopDown, "sub = fn", "sub = fx", "BODY_EFFECT"},
		{loopDown, "gt? = fn", "gt? = fx", "BODY_EFFECT"},
		{loopDown, "n = x", "n = n", "BODY_UNDEFINED_IDENTIFIER"},
	} {
		t.Run(tc.repl, func(t *testing.T) {
			src := strings.Replace(tc.src, tc.old, tc.repl, 1)
			p, r := buildSelectiveFunctions(t, "lib", "", src)
			name := "rotate"
			if tc.src == loopDown {
				name = "down"
			}
			fn, found := functionByName(p, name)
			if !found || !p.Valid() || fn.loop != nil || len(p.Calls) != 0 {
				t.Fatalf("published rejected loop: %v %v", fn.loop, p.Calls)
			}
			for _, f := range p.Functions {
				if f.Storage.Valid() {
					t.Fatal("leaked constructor")
				}
			}
			if tc.want == "" && len(r.Diagnostics) != 0 || tc.want != "" && (len(r.Diagnostics) != 1 || r.Diagnostics[0].Code != tc.want) {
				t.Fatalf("want %s, got %v", tc.want, r.Formatted)
			}
		})
	}
}

func TestCheckedLoopUnusedLocalName(t *testing.T) {
	p := buildParsedSignatureTestProgram(t, strings.Replace(loopDown, "{ n - 1 }", "{ tmp = n - 1\n n - 1 }", 1))
	fn, _ := functionByName(p, "down")
	if fn.loop == nil || !p.Valid() {
		t.Fatal("missing valid loop")
	}
	fn.loop.Locals[0].Name = "a b"
	if _, ok := p.LoopBody(fn.ID, fn.Result); ok || p.Valid() {
		t.Fatal("malformed local accepted")
	}
}

func TestCheckedLoopUnusedName(t *testing.T) {
	p := buildParsedSignatureTestProgram(t, strings.Replace(loopRotate, "b, a, n - 1", "b, b, n - 1", 1))
	fn, _ := functionByName(p, "rotate")
	if _, ok := p.LoopBody(fn.ID, fn.Result); !ok || !p.Valid() {
		t.Fatal("missing valid loop with unused a")
	}
	fn.loop.names[0] = "a b"
	if _, ok := p.LoopBody(fn.ID, fn.Result); ok {
		t.Error("LoopBody accepted malformed unused name")
	}
	if p.Valid() {
		t.Error("Valid accepted malformed unused name")
	}
}

func TestCheckedLoopEvidence(t *testing.T) {
	p := buildParsedSignatureTestProgram(t, loopRotate)
	fn, _ := functionByName(p, "rotate")
	if _, ok := p.LoopBody(fn.ID, 0); ok {
		t.Fatal("accepted wrong Int")
	}
	q, ok := p.LoopBody(fn.ID, fn.Result)
	if !ok {
		t.Fatal("loop not checked")
	}
	q.names[0] = "bad"
	q.Initial[0].Operations[0].Uses[0].Name = "bad"
	q.Condition.Operations[0].Plan.Arguments[1].Source.IntegerLiteral.Text = "1"
	q.Step[2].Operations[0].Plan.Arguments[1].Source.IntegerLiteral.Magnitude[0]++
	q.Step[0] = CheckedRegion{}
	if _, ok := p.LoopBody(fn.ID, fn.Result); !ok || !p.Valid() {
		t.Fatal("query aliases checked evidence")
	}
	for name, corrupt := range map[string]func(*CheckedLoop){
		"owner":        func(l *CheckedLoop) { l.owner++ },
		"scope":        func(l *CheckedLoop) { l.scope++ },
		"origin":       func(l *CheckedLoop) { l.Origin.File++ },
		"step arity":   func(l *CheckedLoop) { l.Step = l.Step[:2] },
		"slot":         func(l *CheckedLoop) { l.Result = 3 },
		"step order":   func(l *CheckedLoop) { l.Step[0], l.Step[1] = l.Step[1], l.Step[0] },
		"initial read": func(l *CheckedLoop) { l.Initial[0].Operations[0].Uses[0].Parameter = 4 },
		"step read":    func(l *CheckedLoop) { l.Step[0].Operations[0].Uses[0].Parameter = 4 },
		"binding":      func(l *CheckedLoop) { l.names[0] = "b" },
		"predicate":    func(l *CheckedLoop) { l.Truth.Predicate = 0 },
		"comparison":   func(l *CheckedLoop) { l.Condition.Operations[0].Plan.Function = 0 },
		"literal":      func(l *CheckedLoop) { l.Step[2].Operations[0].Plan.Arguments[1].Source.IntegerLiteral.Magnitude[0]++ },
	} {
		t.Run(name, func(t *testing.T) {
			p := buildParsedSignatureTestProgram(t, loopRotate)
			fn, _ := functionByName(p, "rotate")
			corrupt(fn.loop)
			if _, ok := p.LoopBody(fn.ID, fn.Result); ok || p.Valid() {
				t.Fatal("accepted forged loop")
			}
		})
	}
}
func TestCheckedLoopOrdinaryOperands(t *testing.T) {
	src := strings.Replace(loopDown, "n = x; n > 0 { n - 1 }", "n = sub(x,1); n > x { sub(n - x, 1 + 2) }", 1)
	p := buildParsedSignatureTestProgram(t, src)
	fn, _ := functionByName(p, "down")
	l, ok := p.LoopBody(fn.ID, fn.Result)
	if !ok || !p.Valid() || len(l.Step[0].Operations) != 2 {
		t.Fatal(l)
	}
	op := l.Step[0].Operations
	if op[0].Uses[0].Parameter != 2 || op[0].Uses[1].Parameter != 1 || op[1].Uses[0].Definition != 1 || op[1].Plan.Arguments[1].Source.FoldedSource != "1 + 2" || op[0].Plan.Function != op[1].Plan.Function || op[0].Plan.Function != l.Initial[0].Operations[0].Plan.Function {
		t.Fatal(op)
	}
}
