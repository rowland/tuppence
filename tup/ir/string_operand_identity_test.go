package ir

import "testing"

func TestStringParameterResultIdentity(t *testing.T) {
	const src = loopIndexTypes + `Text = String
Other = type([]Byte)
choose = fn(a: Text, b: String) Text { b }
wrong = fn(a: Other) Other { a }
`
	p, d := buildSelectiveFunctions(t, "lib", "answer: 1\n", src)
	fn, _ := functionByName(p, "choose")
	other, _ := functionByName(p, "wrong")
	b := fn.StraightLine
	if !p.Valid() || len(d.Diagnostics) != 0 || b == nil || b.Result != 1 || len(b.Operations[0].Uses) != 1 || other.StraightLine != nil {
		t.Fatalf("%v choose=%+v wrong=%+v", d.Formatted, b, other.StraightLine)
	}
	op := b.Operations[0]
	use := &op.Uses[0]
	if op.Result != fn.Result || use.Parameter != 2 || use.Name != "b" || use.Definition != 0 {
		t.Fatal(op)
	}
	use.Name, use.Parameter = "a", 1
	if p.Valid() || p.validCheckedBody(fn) {
		t.Fatal("accepted retargeted String result")
	}
}

func TestStringForwardOperandIdentity(t *testing.T) {
	const lib = `Byte: type(internal.U8)
String: type([]Byte)
add: fn(a: String, b: String) String { a }
`
	const prefix = `(String) = import("lib")
Int = type(internal.I64)
add = fn(a: String, b: String) String { b }
get = fn(s: String) String { s }
run = fn(x: String, y: String) String {
`
	for _, tc := range []struct {
		bindings, left, right string
		calls                 []string
	}{
		{"", "x", "y", []string{"x.add(y)", "add(x, y)", "x + y"}},
		{"b = get(y)\na = get(b)\n", "a", "b", []string{"a.add(b)", "add(a, b)", "a + b"}},
	} {
		for _, expr := range tc.calls {
			t.Run(expr, func(t *testing.T) {
				p, d := buildSelectiveFunctions(t, "lib", lib, prefix+tc.bindings+expr+"\n}")
				fn, ok := functionByName(p, "run")
				if !ok || len(d.Formatted) != 0 || !p.Valid() || !p.StringForward(fn.ID) {
					t.Fatalf("invalid control: %v", d.Formatted)
				}
				b := fn.StraightLine
				uses := b.Operations[b.Result-1].Uses
				if len(uses) != 2 || uses[0].Name != tc.left || uses[1].Name != tc.right {
					t.Fatalf("unexpected operands: %+v", uses)
				}
				// Keep the RHS span and both locals live; a's initializer still reads b.
				uses[1].Name, uses[1].Definition, uses[1].Parameter = uses[0].Name, uses[0].Definition, uses[0].Parameter
				if p.Valid() {
					t.Error("Valid accepted retargeted RHS")
				}
				if p.StringForward(fn.ID) {
					t.Error("StringForward accepted retargeted RHS")
				}
			})
		}
	}
}
