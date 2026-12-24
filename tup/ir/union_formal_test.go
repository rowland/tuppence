package ir

import "testing"

func TestUnionNamedMember(t *testing.T) {
	const src = `Word = type(internal.I64)
Other = type(internal.I32)
Choice = Word | Other
Twin = Word | Other
Nil = type()
`
	for _, formal := range []string{"?Choice", "?Twin", "Twin", "(Word | Other | Nil)", "?Word"} {
		checkUnionFormal(t, src+"take = fn(x: "+formal+") Word {0}\nrun = fn(x: Choice) Word {take(x)}", formal != "?Word")
	}
	checkUnionFormal(t, src+"take = fn(x: Twin) Word {0}\nrun = fn(x: ?Choice) Word {take(x)}", false)
	checkUnionFormal(t, src+"take = fn(x: ?Twin) Word {0}\nrun = fn(x: Word) Word {take(x)}", true)
}

func TestNamedUnionIdentityAndAdmission(t *testing.T) {
	const src = exitBase + `Thing = type(internal.I32)
Choice = Word | Thing
Twin = Word | Thing
Nil = type()
relay = fn(x: Choice) ?Twin { x }
pick[Choice] = fn(x: Choice) Choice { x }
pick[Twin] = fn(x: Twin) Twin { x }
run = fx(x: Choice,y: Twin) {
 Box(x)
 Box(y)
 pick(x)
 pick(y)
}`
	p, d := buildSelectiveFunctions(t, "lib", "", src)
	if !p.Valid() || len(d.Diagnostics) != 0 || len(p.Calls) != 4 {
		t.Fatal(d.Formatted, len(p.Calls))
	}
	for _, q := range []IndexedProgram{p, p.Query().program} {
		a, b := q.Calls[0], q.Calls[1]
		if q.exactValueType(a.Arguments[0].Type, b.Arguments[0].Type) || q.exactValueType(a.Constructed, b.Constructed) || a.Constructed == b.Constructed {
			t.Fatal("merged named unions or their specializations")
		}
		for _, c := range q.Calls[2:] {
			r := q.FindCallCandidatesWithResolution(c)
			if len(r.Functions) != 1 {
				t.Fatal(r.Functions)
			}
			f, _ := q.findFunction(r.Functions[0])
			if f.Parameters[0].Type != c.Arguments[0].Type {
				t.Fatal("lost nominal overload")
			}
		}
	}
}

func TestUnionTypedFormals(t *testing.T) {
	const decl = `Word = type(internal.I64)
Other = type(internal.I64)
Nil = type()
`
	for _, tc := range []struct {
		formal, actual string
		ok             bool
	}{{"(Word | Other)", "?Word", false}, {"?Word", "(Word | Other)", false}, {"(Word | Other | Nil)", "?Word", true}, {"(Word | Other)", "Word", true}, {"(Word | Other)", "Nil", false}, {"Word", "?Word", false}} {
		for _, body := range []string{"take(x)", "a = x\n b = a\n take(b)"} {
			checkUnionFormal(t, decl+"take = fn(x:"+tc.formal+") Word {0}\nrun = fn(x:"+tc.actual+") Word {"+body+"}", tc.ok)
		}
	}
	for _, formal := range []string{"(t | Nil)", "?t"} {
		// No previously materialized concrete union to reuse during planning.
		checkUnionFormal(t, decl+"take[t] = fn(x:t,y:"+formal+") t {x}\nrun = fn(x:Word) Word {take(x,x)}", true)
		checkUnionFormal(t, decl+"take[t] = fn(x:t,y:"+formal+") t {x}\nrun = fn(x:Word,y:Other) Word {take(x,y)}", false)
		for _, tc := range []struct {
			body string
			ok   bool
		}{{"take(x,x)", true}, {"take(x,y)", false}, {"take(x,z)", true}, {"take(y: z,x: x)", true}, {"take(y: y,x: x)", false}} {
			checkUnionFormal(t, decl+"take[t] = fn(x:t,y:"+formal+") t {x}\nrun = fn(x:Word,y:Other,z:?Word) Word {"+tc.body+"}", tc.ok)
		}
	}
}

func checkUnionFormal(t *testing.T, src string, want bool) {
	t.Helper()
	p, d := buildSelectiveFunctions(t, "lib", "", src)
	if !p.Valid() || len(p.Calls) != 1 {
		t.Fatal(src, d.Formatted)
	}
	fn, _ := functionByName(p, "take")
	c := p.Calls[0]
	for _, v := range []IndexedProgram{p, p.Query().program} {
		ids := v.FindCallCandidates(c)
		plan, ok := v.ResolveCallPlan(c, fn.ID)
		if want {
			if fn.Generic {
				if m, matched := v.BindGenericCallArguments(c, fn.ID); !matched || m.Deferred {
					t.Fatal("union slot remained deferred", m)
				}
				for _, arg := range plan.Arguments {
					if arg.Adaptation == AdaptUnion && !v.typedCallValue(arg.ResolvedType) {
						t.Fatal("missing concrete target", arg)
					}
				}
			}
			if !ok || len(ids) != 1 || ids[0] != fn.ID || len(plan.Arguments) != len(c.Arguments) || len(d.Diagnostics) != 0 {
				t.Errorf("%s selection=%v plan=%t %v", src, ids, ok, d.Formatted)
			}
		} else if ok || len(ids) != 0 || len(plan.Arguments) != 0 || len(d.Diagnostics) != 1 || d.Diagnostics[0].Code != "BODY_CALL_UNRESOLVED" {
			t.Errorf("%s rejection: selection=%v plan=%t %v", src, ids, ok, d.Formatted)
		}
	}
}
