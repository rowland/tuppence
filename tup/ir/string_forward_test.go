package ir

import "testing"

func TestStringForwardPlan(t *testing.T) {
	const src = loopIndexTypes + `Text = String
relay = fn(n: 10) Text { copy(n) }
` + forwardCopy
	p, d := buildSelectiveFunctions(t, "lib", "answer: 1\n", src)
	f, _ := functionByName(p, "relay")
	callee, _ := functionByName(p, "copy")
	b := f.StraightLine
	if !p.Valid() || len(d.Diagnostics) != 0 || b == nil || b.Result != 1 || len(b.Operations) != 1 {
		t.Fatalf("%v %+v", d.Formatted, b)
	}
	op := &b.Operations[0]
	if op.Plan.Function != callee.ID || op.Result != f.Result || len(op.Plan.Defaults) != 0 || len(op.Uses) != 1 || op.Uses[0].Parameter != 1 {
		t.Fatal(op)
	}
	if !p.StringForward(f.ID) {
		t.Fatal("missing lexical String forward")
	}
	b.Result = 2
	if p.Valid() || p.StringForward(f.ID) {
		t.Fatal("accepted missing terminal operation")
	}
	b.Result = 1
	op.Plan.Function = f.ID
	if p.Valid() || p.StringForward(f.ID) {
		t.Fatal("accepted stale forwarding plan")
	}
}

func TestStringForwardEligibility(t *testing.T) {
	const src = loopIndexTypes + `Other = type([]Byte)
make_other = fn(n: Int) Other { "AB" }
other = fn(n: Int) Other { make_other(n) }
produce = fn(n: 10) String { "AB" }
omitted = fn() String { produce() }
wrong = fn(n: Int) String { make_other(n) }
`
	p, d := buildSelectiveFunctions(t, "lib", "answer: 1\n", src)
	if !p.Valid() || len(d.Diagnostics) != 0 {
		t.Fatal(d.Formatted)
	}
	for _, name := range []string{"other", "omitted", "wrong"} {
		f, ok := functionByName(p, name)
		b := f.StraightLine
		if !ok || b == nil || p.StringForward(f.ID) != (name == "omitted") {
			t.Fatalf("%s: %+v", name, b)
		}
		if name == "wrong" {
			if !b.Unsupported.Valid() || len(b.Operations) != 0 {
				t.Fatal("published mismatched result")
			}
		} else if b.Result != 1 || name == "omitted" && len(b.Operations[0].Plan.Defaults) != 1 {
			t.Fatal(b)
		}
	}
}
