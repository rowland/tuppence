package ir

import "testing"

func TestCheckedNestedDeletedEffect(t *testing.T) {
	p := buildParsedSignatureTestProgram(t, `Int = type(internal.I64)
trace = fx(x: Int) Int { x }
id = fn(x: Int) Int { x }
run = fx(abcdefgh: Int) Int { id(trace(1)) }`)
	b := p.Functions[2].StraightLine
	if !p.Valid() || b == nil || b.Result != 2 {
		t.Fatal(p.Dump())
	}
	// Same type and span width: only the recorded child distinguishes this
	// substitution from an ordinary parameter read.
	b.Operations = b.Operations[1:]
	b.Result = 1
	u := &b.Operations[0].Uses[0]
	u.Name, u.Parameter, u.Definition = "abcdefgh", 1, 0
	if p.Valid() {
		t.Fatal("accepted deletion of trace(1)")
	}
}

func TestCheckedNestedEffectAfterRest(t *testing.T) {
	const src = `Int = type(internal.I64)
value = fn() Int { 1 }
id = fn(x: Int) Int { x }
trace = fx(x: Int) Int { x }
log = fn(args: ...Int) Int { 0 }
run = fn() Int {
 log(1, 2)
 a = value()
 id(trace(a))
}`
	p, r := buildSelectiveFunctions(t, "lib", "", src)
	if !p.Valid() || len(r.Diagnostics) != 1 || r.Diagnostics[0].Code != "BODY_EFFECT" {
		t.Fatal(r.Formatted)
	}
	if span := r.Diagnostics[0].Origin.Primary; src[span.Start:span.End] != "trace(a)" {
		t.Fatal(span)
	}
}

func TestCheckedNestedTemplateMismatch(t *testing.T) {
	for _, prefix := range []string{"", "log(1, 2)\n"} {
		for _, call := range []string{"other(id(a))", "other(id(id(a)))", "pair(x, id(a))", "pair(id(a), x)"} {
			src := `Int = type(internal.I64)
Other = type(internal.I64)
id = fn(x: Int) Int { x }
other = fn(x: Other) Other { x }
pair = fn(x: Int, y: Other) Other { y }
log = fn(args: ...Int) Int { 0 }
run = fn(x: Int) Other {
 ` + prefix + `a = 1
 ` + call + `
}`
			p, r := buildSelectiveFunctions(t, "lib", "", src)
			if !p.Valid() || len(r.Diagnostics) != 1 || r.Diagnostics[0].Code != "BODY_CALL_UNRESOLVED" {
				t.Errorf("prefix %q, %s: %v", prefix, call, r.Formatted)
			} else if span := r.Diagnostics[0].Origin.Primary; src[span.Start:span.End] != call {
				t.Errorf("want diagnostic on %s, got %v", call, span)
			}
		}
	}
}

func TestCheckedNestedComputedMismatch(t *testing.T) {
	for _, prefix := range []string{"", "log(1, 2)\n"} {
		src := `Int = type(internal.I64)
Other = type(internal.I64)
value = fn() Int { 1 }
id = fn(x: Int) Int { x }
other = fn(x: Other) Other { x }
log = fx(args: ...Int) Int { 0 }
run = fx() Other {
 ` + prefix + ` a = value()
 other(id(a))
}`
		p, r := buildSelectiveFunctions(t, "lib", "", src)
		if !p.Valid() || len(r.Diagnostics) != 1 || r.Diagnostics[0].Code != "BODY_CALL_UNRESOLVED" || r.Diagnostics[0].Origin.Primary != p.Calls[len(p.Calls)-1].Origin.Primary {
			t.Errorf("prefix %q: %v", prefix, r.Formatted)
		}
	}
}
