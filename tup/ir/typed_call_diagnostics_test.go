package ir

import "testing"

func TestTypedCallDiagnostics(t *testing.T) {
	const prefix = `Word = type(internal.I64)
Other = type(internal.I64)
keep[t] = fn(v: t) t {v}
`
	for _, decl := range []string{"first = fn(a: Word, b: Word) Word {a}", "first[t] = fn(a: t, b: t) t {a}", "first[t] = fn(a: t, b: Word) t {a}"} {
		for _, tc := range []struct {
			body  string
			valid bool
		}{
			{"first(x,x)", true}, {"first(x,y)", false}, {"first(b: y,a: x)", false}, {"z = y\n first(x,z)", false}, {"first(x,keep(y))", false}, {"first(x,keep(x))", true}, {"first(x)", false}, {"first(x,c: y)", false},
		} {
			src := prefix + decl + "\nrun = fn(x: Word, y: Other) Word {" + tc.body + "}"
			p, d := buildSelectiveFunctions(t, "lib", "", src)
			if !p.Valid() || len(p.Calls) == 0 {
				t.Fatal(src, d.Formatted)
			}
			c := p.Calls[len(p.Calls)-1]
			fn, _ := functionByName(p, "first")
			for _, v := range []IndexedProgram{p, p.Query().program} {
				ids := v.FindCallCandidates(c)
				plan, ok := v.ResolveCallPlan(c, fn.ID)
				if tc.valid {
					if !ok || len(ids) != 1 || ids[0] != fn.ID || len(d.Diagnostics) != 0 {
						t.Errorf("%s: %v %v", src, ids, d.Formatted)
					}
				} else if ok || len(plan.Arguments) != 0 || len(ids) != 0 || len(d.Diagnostics) != 1 || d.Diagnostics[0].Code != "BODY_CALL_UNRESOLVED" || d.Diagnostics[0].Origin.Primary != c.Origin.Primary {
					t.Errorf("%s %s selection=%v plan=%t %v", decl, tc.body, ids, ok, d.Formatted)
					break
				}
			}
		}
	}
}

func TestTypedCallDiagnosticControls(t *testing.T) {
	const base = `Word = type(internal.I64)
Other = type(internal.I64)
first[t] = fn(a: t, b: t) t {a}
`
	for _, tc := range []struct{ src, code string }{
		{`run = fn(x: Word, y: any) Word {first(x,y)}`, "BODY_CALL_UNRESOLVED"},
		{`run = fn(x: Word, y: any) Word {first(y,x)}`, "BODY_CALL_UNRESOLVED"},
		{`run = fn(x: Word) Word {first(x,*)}`, ""},
		{`first = fn(a: Word, b: Other) Word {a}
run = fn(x: Word,y: Other) Word {first(x,y)}`, ""},
		{`pick[Word] = fn(x: Word) Word {x}
pick[Other] = fn(x: Word) Other {0}
run = fn(x:Word) Word {pick(x)}`, "OVERLOAD_CALL_AMBIGUOUS"},
	} {
		p, d := buildSelectiveFunctions(t, "lib", "", base+tc.src)
		if !p.Valid() || len(p.Calls) != 1 || tc.code == "" && len(d.Diagnostics) != 0 || tc.code != "" && (len(d.Diagnostics) != 1 || d.Diagnostics[0].Code != tc.code) {
			t.Errorf("%s: calls=%d %v", tc.src, len(p.Calls), d.Formatted)
		}
	}
}

func TestTypedCallLabelCollisions(t *testing.T) {
	for _, decl := range []string{"pair = fn(a: Word,b: Word) Word {a}", "pair[t] = fn(a: t,b: t) t {a}"} {
		for _, tc := range []struct {
			args   string
			stored int
		}{{"a: x,a: x", 1}, {"x,a: x", 2}} {
			src := `Word = type(internal.I64)
Other = type(internal.I64)
take = fn(x: Word) Word {x}
` + decl + "\nrun = fn(x: Word,y: Other) Word {\n z = pair(" + tc.args + ")\n take(z)\n take(y)\n}"
			p, d := buildSelectiveFunctions(t, "lib", "", src)
			if !p.Valid() || len(p.Calls) != tc.stored || len(d.Diagnostics) != 2 || d.Diagnostics[0].Code != "BODY_CALL_UNRESOLVED" || d.Diagnostics[1].Code != "BODY_CALL_UNRESOLVED" || d.Diagnostics[0].Origin.Primary.Start >= d.Diagnostics[1].Origin.Primary.Start || d.Diagnostics[1].Origin.Primary != p.Calls[len(p.Calls)-1].Origin.Primary {
				t.Errorf("%s %s: calls=%d %v", decl, tc.args, len(p.Calls), d.Formatted)
			}
		}
	}
}

func TestTypedCallDiagnosticDependencies(t *testing.T) {
	const src = `Word = type(internal.I64)
Other = type(internal.I64)
first[t] = fn(a: t, b: t) t {a}
take = fn(x: Word) Word {x}
run = fn(x: Word, y: Other) Word {
 a = first(x,y)
 b = a
 take(b)
 take(y)
}`
	p, d := buildSelectiveFunctions(t, "lib", "", src)
	if !p.Valid() || len(d.Diagnostics) != 2 || d.Diagnostics[0].Code != "BODY_CALL_UNRESOLVED" || d.Diagnostics[1].Code != "BODY_CALL_UNRESOLVED" || d.Diagnostics[0].Origin.Primary != p.Calls[0].Origin.Primary || d.Diagnostics[1].Origin.Primary != p.Calls[len(p.Calls)-1].Origin.Primary {
		t.Fatal(d.Formatted)
	}
}
