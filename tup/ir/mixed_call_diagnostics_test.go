package ir

import "testing"

func TestMixedCallRecovery(t *testing.T) {
	const base = `Word = type(internal.I64)
Other = type(internal.I64)
pick[t] = fn(a:t,b:t,c:Word) t {a}
take = fn(x: Word) Word {x}
`
	for _, body := range []string{"a = pick(x,y,1)\n b = a\n take(b)", "take(pick(x,y,1))", "pick(a: x,a: y,c: 1)"} {
		p, d := buildSelectiveFunctions(t, "lib", "", base+"run = fn(x:Word,y:Other) Word {"+body+"\n take(y)}")
		if !p.Valid() || len(d.Diagnostics) != 2 || d.Diagnostics[0].Code != "BODY_CALL_UNRESOLVED" || d.Diagnostics[1].Code != "BODY_CALL_UNRESOLVED" || d.Diagnostics[0].Origin.Primary.Start >= d.Diagnostics[1].Origin.Primary.Start || d.Diagnostics[1].Origin.Primary != p.Calls[len(p.Calls)-1].Origin.Primary {
			t.Errorf("%s: %v", body, d.Formatted)
		}
	}
	p, d := buildSelectiveFunctions(t, "lib", "", base+"run = fn(x:Word) Word {pick(1,2,x)}")
	if !p.Valid() || len(p.Calls) != 1 || len(d.Diagnostics) != 0 {
		t.Fatal(d.Formatted)
	}
	r := p.FindCallCandidatesWithResolution(p.Calls[0])
	if len(r.GenericBindings) != 1 || !r.GenericBindings[0].Deferred || r.GenericBindings[0].TypeArguments[0].Valid() {
		t.Fatal("inferred a binder from literals", r.GenericBindings)
	}
}

func TestMixedCallDiagnostics(t *testing.T) {
	const base = `Word = type(internal.I64)
Other = type(internal.I64)
keep[t] = fn(x:t) t {x}
`
	for _, decl := range []string{
		"pick = fn(a: Word,b: Word,c: Word) Word {a}",
		"pick[t] = fn(a:t,b:t,c: Word) t {a}",
		"pick[t] = fn(a:t,b:t,c:t) t {a}",
		"pick[t] = fn(a:t,b:Word,c:t) t {a}",
	} {
		for _, body := range []string{"pick(x,y,1)", "pick(c: 1,b: y,a: x)", "pick(x,y,true)", `pick(x,y,"s")`, "pick(x,y,1.5)", "pick(x,y,-1)", "pick(x,y,1 + 2)", "z = y\n pick(x,z,1)", "n = 1\n pick(x,y,n)", "pick(x,keep(y),1)", "pick(x,x,1)", "pick(c: 1,b: x,a: x)"} {
			src := base + decl + "\nrun = fn(x:Word,y:Other) Word {" + body + "}"
			p, d := buildSelectiveFunctions(t, "lib", "", src)
			want := body == "pick(x,x,1)" || body == "pick(c: 1,b: x,a: x)"
			if !p.Valid() || len(p.Calls) == 0 {
				t.Errorf("%s %s %v", decl, body, d.Formatted)
				continue
			}
			c := p.Calls[len(p.Calls)-1]
			fn, _ := functionByName(p, "pick")
			for _, v := range []IndexedProgram{p, p.Query().program} {
				ids := v.FindCallCandidates(c)
				plan, ok := v.ResolveCallPlan(c, fn.ID)
				if want {
					if len(ids) != 1 || ids[0] != fn.ID || len(d.Diagnostics) != 0 {
						t.Errorf("%s %s: %v %v", decl, body, ids, d.Formatted)
						break
					}
				} else if len(ids) != 0 || ok || len(plan.Arguments) != 0 || len(d.Diagnostics) != 1 || d.Diagnostics[0].Code != "BODY_CALL_UNRESOLVED" || d.Diagnostics[0].Origin.Primary != c.Origin.Primary {
					t.Errorf("%s %s: candidates=%v plan=%t %v", decl, body, ids, ok, d.Formatted)
					break
				}
			}
		}
	}
}
