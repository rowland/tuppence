package ir

import "testing"

func TestBoundLiteralPeers(t *testing.T) {
	const base = `Octet = type(internal.U8)
Wide = type(internal.U16)
pick[Octet,Octet] = fn(b:Octet,a:Octet) Octet {a}
pick[Octet,Wide] = fn(b:Wide,a:Octet) Octet {a}
`
	for _, s := range []string{"1", "256"} {
		p, d := buildSelectiveFunctions(t, "lib", "", base+"run = fn(x:Octet) Octet {pick("+s+",x)}")
		if !p.Valid() || len(p.Calls) != 1 {
			t.Fatal(d.Formatted)
		}
		for _, v := range []IndexedProgram{p, p.Query().program} {
			r := v.FindCallCandidatesWithResolution(p.Calls[0])
			if s == "1" && (r.OverloadAmbiguity == nil || len(d.Diagnostics) != 1) || s == "256" && (len(r.Functions) != 1 || len(d.Diagnostics) != 0) {
				t.Errorf("%s: %v %v", s, r.Functions, d.Formatted)
			}
		}
	}
}

func TestMixedCallFloatAmbiguity(t *testing.T) {
	const base = `Warm = type(internal.U8)
Small = type(internal.F32)
Wide = type(internal.F64)
pick[Warm,Warm,Small] = fn(a:Warm,b:Small) Warm {a}
pick[Warm,Warm,Wide] = fn(a:Warm,b:Wide) Warm {a}
small = fn(a:Warm,b:Small) Warm {a}
wide = fn(a:Warm,b:Wide) Warm {a}
`
	for _, warm := range []string{"", "small(x,2.5)\n", "wide(x,2.5)\n", "small(x,2.5)\nwide(x,2.5)\n"} {
		p, d := buildSelectiveFunctions(t, "lib", "", base+"run = fn(x:Warm) Warm {"+warm+"pick(x,1.5)}")
		if !p.Valid() || len(p.Calls) == 0 || len(d.Diagnostics) != 1 || d.Diagnostics[0].Code != "OVERLOAD_CALL_AMBIGUOUS" {
			t.Errorf("warm %q: want ambiguity, got %v", warm, d.Formatted)
			continue
		}
		call := p.Calls[len(p.Calls)-1]
		for _, v := range []IndexedProgram{p, p.Query().program} {
			r := v.FindCallCandidatesWithResolution(call)
			if call.Name != "pick" || r.OverloadAmbiguity == nil || len(r.Functions) != 2 || d.Diagnostics[0].Origin.Primary != call.Origin.Primary {
				t.Errorf("warm %q: %s candidates %v, diagnostics %v", warm, call.Name, r.Functions, d.Formatted)
			}
		}
	}
}

func TestMixedCallAnyGenericLiteral(t *testing.T) {
	for _, tc := range []struct {
		formal, literal string
		accept          bool
	}{
		{"any", "255", true}, {"any", "256", false}, {"t", "255", false}, {"t", "256", false},
	} {
		src := `Octet = type(internal.U8)
pick[t] = fn(a:t,b:t,c:` + tc.formal + `) t {a}
run = fn(x:Octet,y:any) Octet {pick(x,` + tc.literal + `,y)}`
		p, d := buildSelectiveFunctions(t, "lib", "", src)
		if !p.Valid() || len(p.Calls) != 1 {
			t.Fatal(tc, d.Formatted)
		}
		c := p.Calls[0]
		for _, q := range []IndexedProgram{p, p.Query().program} {
			r := q.FindCallCandidatesWithResolution(c)
			if !tc.accept {
				if len(r.Functions) != 0 || len(d.Diagnostics) != 1 || d.Diagnostics[0].Code != "BODY_CALL_UNRESOLVED" {
					t.Fatal(tc, d.Formatted, r.Functions)
				}
				continue
			}
			if len(d.Diagnostics) != 0 || len(r.Functions) != 1 || len(r.GenericBindings) != 1 || r.GenericBindings[0].TypeArguments[0] != c.Arguments[0].Type {
				t.Fatal(tc, d.Formatted, r.GenericBindings)
			}
			if _, ok := q.ResolveCallPlan(c, r.Functions[0]); !ok {
				t.Fatal(tc, "missing plan")
			}
		}
	}
}

func TestBoundLiteralForwarding(t *testing.T) {
	const base = `Octet = type(internal.U8)
Other = type(internal.U8)
pick[t] = fn(a:t,b:t) t {a}
`
	for _, formal := range []string{"Octet", "Other"} {
		for _, body := range []string{"take(pick(x,1))", "a = pick(x,1)\n b = a\n take(b)"} {
			p, d := buildSelectiveFunctions(t, "lib", "", base+"take = fn(v:"+formal+") Octet {0}\nrun = fn(x:Octet) Octet {"+body+"}")
			if !p.Valid() || len(p.Calls) != 2 || formal == "Octet" && len(d.Diagnostics) != 0 || formal == "Other" && (len(d.Diagnostics) != 1 || d.Diagnostics[0].Code != "BODY_CALL_UNRESOLVED") {
				t.Errorf("%s %s %v", formal, body, d.Formatted)
				continue
			}
			for _, v := range []IndexedProgram{p, p.Query().program} {
				id, _ := v.resolvedCallResult(p.Calls[0], true)
				if !id.Valid() || id != p.Calls[0].Arguments[0].Type || id != p.Calls[1].Arguments[0].Type {
					t.Fatal("lost established binding")
				}
			}
		}
	}
}

func TestBoundLiteralApplicability(t *testing.T) {
	for _, decl := range []string{"pick = fn(a: Octet,b: Octet) Octet {a}", "pick[t] = fn(a:t,b:t) t {a}", "pick[t] = fn(a:t,b:Octet) t {a}"} {
		for _, tc := range []struct {
			args string
			want bool
		}{{"x,255", true}, {"b: 1,a: x", true}, {"x,256", false}, {"b: 256,a: x", false}, {"x,-1", false}, {"x,true", false}} {
			p, d := buildSelectiveFunctions(t, "lib", "", "Octet = type(internal.U8)\n"+decl+"\nrun = fn(x:Octet) Octet {pick("+tc.args+")}")
			if !p.Valid() || len(p.Calls) != 1 {
				t.Fatal(d.Formatted)
			}
			c := p.Calls[0]
			f, _ := functionByName(p, "pick")
			for _, v := range []IndexedProgram{p, p.Query().program} {
				r := v.FindCallCandidatesWithResolution(c)
				plan, ok := v.ResolveCallPlan(c, f.ID)
				if tc.want {
					if !ok || len(r.Functions) != 1 || len(d.Diagnostics) != 0 || len(plan.Arguments) != 2 {
						t.Errorf("%s %s: ids=%v plan=%t %v", decl, tc.args, r.Functions, ok, d.Formatted)
						break
					}
					for _, a := range plan.Arguments {
						if a.Parameter == 1 && (a.Adaptation != AdaptLiteral || a.Storage != StorageU8 || !a.Constructor.Valid() || a.Source.Type.Valid()) {
							t.Fatal(a)
						}
					}
				} else if ok || len(r.Functions) != 0 || len(d.Diagnostics) != 1 || d.Diagnostics[0].Code != "BODY_CALL_UNRESOLVED" {
					t.Errorf("%s %s: ids=%v plan=%t %v", decl, tc.args, r.Functions, ok, d.Formatted)
					break
				}
			}
		}
	}
}
