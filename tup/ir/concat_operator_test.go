package ir

import "testing"

func TestConcatBytesRejectedReceiver(t *testing.T) {
	const src = indexProvider + `add = fn(a: String, b: String) String { b }
run = fn() String {
 x = "A"
 y = "B"
 x.add(y).missing(1/0)
}`
	p, d := buildSelectiveFunctions(t, "lib", "answer: 1\n", src)
	f, _ := functionByName(p, "run")
	if !p.Valid() || len(d.Diagnostics) != 1 || f.StraightLine != nil {
		t.Fatal(d.Formatted, f.StraightLine)
	}
	for _, c := range p.Calls {
		if c.Receiver == "x" {
			other := c.LocalTemplates[1]
			u := &c.LocalTemplates[0]
			u.Initializer, u.Definition, u.Text = other.Initializer, other.Definition, other.Text
			c.Arguments[0].localSource.LocalTemplateUse = *u
			if p.Valid() {
				t.Fatal("accepted substituted string receiver after body rejection")
			}
			return
		}
	}
	t.Fatal("lost receiver")
}

func TestConcatBytesLocalReceiver(t *testing.T) {
	const src = indexProvider + `add = fn(a: String, b: String) String { b }
run = fn() String {
 x = "A"
 y = "B"
 x.add(y)
}`
	p, d := buildSelectiveFunctions(t, "lib", "answer: 1\n", src)
	f, _ := functionByName(p, "run")
	if !p.Valid() || len(d.Diagnostics) != 0 || !p.StringForward(f.ID) {
		t.Fatal(d.Formatted, f.StraightLine)
	}
	ops := f.StraightLine.Operations
	op := ops[2]
	c, _ := p.findCall(op.Call)
	if !c.stringReceiver() || len(c.LocalTemplates) != 2 || c.LocalTemplates[0].Initializer != ops[0].Origin || op.Plan.Arguments[0].Source.localSource == c.Arguments[0].localSource {
		t.Fatal("missing detached literal receiver evidence")
	}
	c.LocalTemplates[0].Initializer = ops[1].Origin
	c.Arguments[0].localSource.Initializer = ops[1].Origin
	op.Plan.Arguments[0].Source.localSource.Initializer = ops[1].Origin
	if p.Valid() || p.StringForward(f.ID) {
		t.Fatal("accepted another binding's initializer")
	}
}

func TestConcatBytesOperatorReceiver(t *testing.T) {
	const prefix = indexProvider + `add[Int] = fn(a: Int, b: Int) Int { a }
add[String] = fn(a: String, b: String) String { b }
use = fn(s: String) Int { 0 }
pass = fn(s: String) String { s }
widen2 = fn(n: Int) Int { n }
run = fn(x: String, y: String, n: Int) Int { `
	for _, tc := range []struct {
		expr      string
		names     []string
		receivers int
	}{
		{`add(x,y).use()`, []string{"add", "use"}, 1},
		{`(x+y).use()`, []string{"add", "use"}, 1},
		{`("a"+"b").use()`, []string{"add", "use"}, 1},
		{`widen2((x+y).pass().use())`, []string{"add", "pass", "use", "widen2"}, 2},
		{`(n+1).widen2()`, []string{"add", "widen2"}, 1},
	} {
		t.Run(tc.expr, func(t *testing.T) {
			p, d := buildSelectiveFunctions(t, "lib", "answer: 1\n", prefix+tc.expr+" }\n")
			f, _ := functionByName(p, "run")
			b := f.StraightLine
			if !p.Valid() || len(d.Diagnostics) != 0 || b == nil || b.Unsupported.Valid() || len(b.Operations) != len(tc.names) || len(p.Calls) != len(tc.names) {
				t.Fatalf("diagnostics=%v calls=%d body=%+v", d.Formatted, len(p.Calls), b)
			}
			for i, op := range b.Operations {
				c, ok := p.findCall(op.Call)
				if !ok || c.Name != tc.names[i] || c.CallReceiver != (i > 0 && i <= tc.receivers) {
					t.Fatalf("operation %d: %+v", i, c)
				}
				if i > 0 && (op.Uses[0].Definition != i || op.Plan.Arguments[0].Source.FromCall != b.Operations[i-1].Call || c.Arguments[0].FromCall != b.Operations[i-1].Call) {
					t.Fatalf("lost producer at %d: %+v", i, op)
				}
			}
		})
	}
}

func TestConcatBytesLexicalOperator(t *testing.T) {
	const prefix = indexProvider + `add[Int] = fn(a: Int, b: Int) Int { a }
add[String] = fn(a: String, b: String) String { b }
use = fn(s: String) Int { 0 }
`
	for _, tc := range []struct{ args, expr string }{{`"a", "b"`, `"a" + "b"`}, {`x, y`, `x + y`}} {
		t.Run(tc.expr, func(t *testing.T) {
			var target FunctionID
			for _, expr := range []string{`add(` + tc.args + `)`, tc.expr} {
				src := prefix + "run = fn(x: String, y: String) Int { use(" + expr + ") }\n"
				p, d := buildSelectiveFunctions(t, "lib", "answer: 1\n", src)
				f, _ := functionByName(p, "run")
				b := f.StraightLine
				if !p.Valid() || len(d.Diagnostics) != 0 || b == nil || b.Unsupported.Valid() || len(b.Operations) != 2 {
					t.Fatalf("%s: diagnostics=%v body=%+v", expr, d.Formatted, b)
				}
				a, u := b.Operations[0], b.Operations[1]
				if !target.Valid() {
					target = a.Plan.Function
				}
				if a.Plan.Function != target || a.Result != f.Parameters[0].Type || src[a.Origin.Start:a.Origin.End] != expr || !a.Call.Valid() || u.Plan.Arguments[0].Source.FromCall != a.Call || u.Uses[0].Definition != 1 {
					t.Fatalf("%s: wrong producer %+v", expr, b)
				}
			}
		})
	}
	for _, expr := range []string{`add(a, b)`, `a + b`} {
		src := prefix + `main = fx() _ {
    a = "a"
    b = "b"
    use(` + expr + `)
}
`
		p, d := buildSelectiveFunctions(t, "lib", "answer: 1\n", src)
		if !p.Valid() || len(d.Diagnostics) != 0 || len(p.Calls) != 2 || p.Calls[0].Name != "add" || p.Calls[1].Arguments[0].FromCall != p.Calls[0].ID {
			t.Fatalf("%s: diagnostics=%v calls=%v", expr, d.Formatted, p.Calls)
		}
	}
	for _, expr := range []string{`add("a", "b")`, `"a" + "b"`} {
		bad := "use(" + expr + ", 1)"
		src := prefix + "main = fx() _ { " + bad + " }\n"
		p, d := buildSelectiveFunctions(t, "lib", "answer: 1\n", src)
		if !p.Valid() || len(d.Diagnostics) != 1 || d.Diagnostics[0].Code != "PARSED_CALL_ARGS_UNSUPPORTED" || len(p.Calls) != 1 || p.Calls[0].Name != "add" {
			t.Fatalf("%s: diagnostics=%v calls=%v", bad, d.Formatted, p.Calls)
		}
		s := d.Diagnostics[0].Origin.Primary
		if src[s.Start:s.End] != bad {
			t.Fatalf("wrong rejection span %+v", s)
		}
	}
}
