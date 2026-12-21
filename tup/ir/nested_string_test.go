package ir

import (
	"strings"
	"testing"
)

func TestCheckedNestedStringPreservesIntegerOperands(t *testing.T) {
	const prefix = loopIndexTypes + `num = fn(n: Int) Int { n }
trace = fx(n: Int) Int { n }
use = fn(x: Int) Int { `
	for _, tc := range []struct{ expr, calls, diagnostic string }{
		// A nested producer is a computed operand even without a local.
		{"add(num(2))", "num add", "BODY_CALL_UNRESOLVED:add(num(2))"},
		{"trace(x) + 2", "trace add", "BODY_EFFECT:trace(x)"},
	} {
		t.Run(tc.expr, func(t *testing.T) {
			src := prefix + tc.expr + " }\n"
			p, d := buildSelectiveFunctions(t, "lib", "answer: 1\n", src)
			var names []string
			for _, c := range p.Calls {
				names = append(names, c.Name)
			}
			var diagnostics []string
			for _, diag := range d.Diagnostics {
				s := diag.Origin.Primary
				diagnostics = append(diagnostics, diag.Code+":"+src[s.Start:s.End])
			}
			if !p.Valid() || strings.Join(diagnostics, " ") != tc.diagnostic || strings.Join(names, " ") != tc.calls {
				t.Fatalf("diagnostics=%v calls=%v", d.Formatted, names)
			}
		})
	}
}

func TestCheckedNestedStringLocalTemplateRecovery(t *testing.T) {
	const prefix = loopIndexTypes + forwardCopy + parameterReader + `pass = fn(s: String) String { s }
num = fn(n: Int) Int { n }
main = fx() _ { n = 2
 `
	const unsupported = "PARSED_CALL_ARGS_UNSUPPORTED"
	const unresolved = "BODY_CALL_UNRESOLVED"
	type failure struct{ code, text string }
	for _, tc := range []struct {
		expr  string
		want  []failure
		calls string
	}{
		{"copy(n).read()", []failure{{unsupported, "copy(n).read()"}}, "copy"},
		{"read(copy(n))", []failure{{unsupported, "read(copy(n))"}}, "copy"},
		{"add(copy(n).read(), read(copy(3)))", []failure{{unsupported, "copy(n).read()"}, {unsupported, "read(copy(3))"}}, "copy copy"},
		{"copy(2).read(n,n)", []failure{{unsupported, "copy(2).read(n,n)"}}, "copy"},
		{"read(copy(n),num(n),n)", []failure{{unsupported, "read(copy(n),num(n),n)"}}, "copy num"},
		{"add(num(n),copy(2))", []failure{{unsupported, "add(num(n),copy(2))"}}, "num copy"},
		{"copy(n).pass().read()", []failure{{unsupported, "copy(n).pass().read()"}}, "copy pass"},
		{"copy(n).read(0).missing()", []failure{{unsupported, "copy(n).read(0).missing()"}}, "copy read"},
		{"add(bad(n),copy(n).read())", []failure{{unsupported, "copy(n).read()"}, {unresolved, "bad(n)"}}, "bad copy"},
		{"add(num(n))", []failure{{unresolved, "add(num(n))"}}, "num add"},
		{"copy(n).read(0)", nil, "copy read"},
	} {
		t.Run(tc.expr, func(t *testing.T) {
			src := prefix + tc.expr + " }\n"
			p, d := buildSelectiveFunctions(t, "lib", "answer: 1\n", src)
			if !p.Valid() || len(d.Diagnostics) != len(tc.want) {
				t.Fatalf("diagnostics=%v", d.Formatted)
			}
			for i, w := range tc.want {
				diag := d.Diagnostics[i]
				s := diag.Origin.Primary
				start := len(prefix) + strings.Index(tc.expr, w.text)
				if diag.Code != w.code || s.File != 2 || int(s.Start) != start || int(s.End) != start+len(w.text) {
					t.Errorf("diagnostic %d = %s at %+v, want %s on %s", i, diag.Code, s, w.code, w.text)
				}
			}
			var names []string
			for _, c := range p.Calls {
				if int(c.Origin.Primary.Start) >= len(prefix) {
					names = append(names, c.Name)
				}
			}
			if strings.Join(names, " ") != tc.calls {
				t.Errorf("retained calls %v, want %s", names, tc.calls)
			}
			if len(tc.want) == 0 {
				fn, _ := functionByName(p, "main")
				b := fn.StraightLine
				if b == nil || b.Unsupported.Valid() || len(b.Operations) < 2 {
					t.Fatalf("body=%+v", b)
				}
				ops := b.Operations
				last := ops[len(ops)-1]
				if !last.Call.Valid() || last.Plan.Arguments[0].Source.FromCall != ops[len(ops)-2].Call {
					t.Fatal("lost producer link")
				}
			}
		})
	}
}

func TestCheckedNestedStringUFCS(t *testing.T) {
	const src = loopIndexTypes + forwardCopy + parameterReader + `pass = fn(s: String) String { s }
main = fx() _ { `
	for _, tc := range []struct {
		expr  string
		calls []string
	}{
		{"copy(2).read(0)", []string{"copy", "read"}},
		{"read(copy(2).pass(), 0)", []string{"copy", "pass", "read"}},
	} {
		t.Run(tc.expr, func(t *testing.T) {
			p, d := buildSelectiveFunctions(t, "lib", "answer: 1\n", src+tc.expr+" }\n")
			f, _ := functionByName(p, "main")
			b := f.StraightLine
			if !p.Valid() || len(d.Diagnostics) != 0 || b == nil || b.Unsupported.Valid() || len(b.Operations) != len(tc.calls) {
				t.Fatalf("diagnostics=%v body=%+v", d.Formatted, b)
			}
			for i, op := range b.Operations {
				call, ok := p.findCall(op.Call)
				if !ok || call.Name != tc.calls[i] || call.CallReceiver != (i == 1) {
					t.Fatalf("operation %d: %+v", i, call)
				}
				if i > 0 && (op.Uses[0].Definition != i || op.Plan.Arguments[0].Source.FromCall != b.Operations[i-1].Call) {
					t.Fatalf("lost producer at operation %d: %+v", i, op)
				}
			}
			b.Operations[1].receiver = 0
			if p.Valid() {
				t.Fatal("accepted missing checked receiver")
			}
		})
	}
}

func TestCheckedNestedStringRejectedConsumers(t *testing.T) {
	const prefix = loopIndexTypes + forwardCopy + parameterReader + `main = fx() _ { `
	for _, tc := range []struct {
		expr string
		bad  []string
	}{
		{"copy(2).read()", []string{"copy(2).read()"}},
		{"copy(2).read(0,1)", []string{"copy(2).read(0,1)"}},
		{`copy(2).read("x")`, []string{`copy(2).read("x")`}},
		{"copy(2).missing(0)", []string{"copy(2).missing(0)"}},
		{"read(copy(2))", []string{"read(copy(2))"}},
		{"copy(2).pass().missing(0)", []string{"copy(2).pass().missing(0)"}},
		{"copy(2).read(0).missing()", []string{"copy(2).read(0).missing()"}},
		{"copy(2).missing(0).read(0)", []string{"copy(2).missing(0)"}},
		{"add(copy(2).read(), read(copy(3)))", []string{"copy(2).read()", "read(copy(3))"}},
		{"add((1 + copy(2).read(0)).missing(), read(copy(3)))", []string{"(1 + copy(2).read(0)).missing()", "read(copy(3))"}},
	} {
		t.Run(tc.expr, func(t *testing.T) {
			src := prefix + tc.expr + " }\npass = fn(s: String) String { s }\n"
			p, d := buildSelectiveFunctions(t, "lib", "answer: 1\n", src)
			if !p.Valid() || len(d.Diagnostics) != len(tc.bad) {
				t.Fatalf("diagnostics=%v", d.Formatted)
			}
			for i, diag := range d.Diagnostics {
				s := diag.Origin.Primary
				if diag.Code != "PARSED_CALL_ARGS_UNSUPPORTED" || src[s.Start:s.End] != tc.bad[i] {
					t.Fatalf("diagnostics=%v span=%+v", d.Formatted, s)
				}
				for _, c := range p.Calls {
					if c.Origin.Primary.contains(s) {
						t.Fatalf("retained rejected consumer %s", c.Name)
					}
				}
			}
		})
	}
}

func TestCheckedNestedStringHome(t *testing.T) {
	const library = `Byte: type(internal.U8)
String: type([]Byte)
Int: type(internal.I64)
copy: fn(s: String) String { s }
pick[Int]: fn(s: String) Int { 0 }
`
	const src = `(String, Int) = import("lib")
(copy) = import("lib")
pick = fn(s: String) Int { 1 }
use = fn(s: String) Int { copy(s).pick() }
`
	for _, extra := range []string{"", "pick[String]: fn(s: String) String { s }\n"} {
		p, d := buildSelectiveFunctions(t, "lib", library+extra, src)
		if !p.Valid() || len(p.Calls) != 2 || !p.Calls[1].CallReceiver {
			t.Fatalf("diagnostics=%v calls=%v", d.Formatted, p.Calls)
		}
		for _, v := range []IndexedProgram{p, p.Query().program} {
			r := v.FindCallCandidatesWithResolution(p.Calls[1])
			if extra == "" {
				if len(d.Diagnostics) != 0 || len(r.Functions) != 1 {
					t.Fatal(d.Formatted, r.Functions)
				}
			} else if len(d.Diagnostics) != 1 || d.Diagnostics[0].Code != "OVERLOAD_CALL_AMBIGUOUS" || len(r.Functions) != 2 {
				t.Fatal(d.Formatted, r.Functions)
			}
			for _, id := range r.Functions {
				if f, ok := p.findFunction(id); !ok || f.Origin.Primary.File != 1 {
					t.Fatal("lexical fallback displaced home candidate")
				}
			}
		}
	}
}

func TestCheckedNestedStringUFCSRejectsOtherBytes(t *testing.T) {
	const src = loopIndexTypes + `Other = type([]Byte)
wrap = fn(o: Other) Other { o }
take = fn(o: Other) Int { 0 }
use = fn(o: Other) Int { wrap(o).take() }
`
	p, d := buildSelectiveFunctions(t, "lib", "answer: 1\n", src)
	if !p.Valid() || len(d.Diagnostics) != 1 || d.Diagnostics[0].Code != "PARSED_CALL_ARGS_UNSUPPORTED" {
		t.Fatalf("diagnostics=%v", d.Formatted)
	}
	for _, c := range p.Calls {
		if c.Name == "take" {
			t.Fatal("published unrelated byte receiver")
		}
	}
}

func TestCheckedNestedStringProducer(t *testing.T) {
	const src = indexProvider + `int = fn(x: Byte) Int { 0 }
copy = fn(n: Int) String { "AB" }
` + parameterReader + `main = fx() _ { read(copy(2), 0) }
`
	p, d := buildSelectiveFunctions(t, "lib", "answer: 1\n", src)
	f, _ := functionByName(p, "main")
	b := f.StraightLine
	if !p.Valid() || len(d.Diagnostics) != 0 || b == nil || b.Unsupported.Valid() || len(b.Operations) != 2 {
		t.Fatalf("missing nested producer: %v body=%+v", d.Formatted, b)
	}
	first, second := b.Operations[0], b.Operations[1]
	if !first.Call.Valid() || len(second.Uses) != 2 || second.Uses[0].Definition != 1 || second.Plan.Arguments[0].Source.FromCall != first.Call || second.Plan.Arguments[0].Source.Type != first.Result {
		t.Fatal(b)
	}
	second.Uses[0].Definition = 0
	if p.Valid() {
		t.Fatal("lost producer link")
	}
}
