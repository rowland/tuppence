package ir

import "testing"

func TestNilableResultIdentity(t *testing.T) {
	const decl = `Word = type(internal.I64)
Other = type(internal.I64)
produce[t] = fn(x: t) ?t { x }
`
	const other = "other = fn(x: Word) ?Word { x }\n"
	for _, target := range []string{"Word", "Other"} {
		take := "take = fn(x: ?" + target + ") ?" + target + " { x }\n"
		for _, order := range []string{other + take, take + other} {
			for _, body := range []string{"take(produce(x))", "a = produce(x)\n b = a\n take(b)"} {
				p, d := buildSelectiveFunctions(t, "lib", "", decl+order+"run = fn(x: Word) ?"+target+" { "+body+" }")
				if !p.Valid() || len(p.Calls) != 2 {
					t.Fatal(d.Formatted)
				}
				fn, _ := functionByName(p, "take")
				c := p.Calls[1]
				for _, v := range []IndexedProgram{p, p.Query().program} {
					id, _ := v.resolvedCallResult(p.Calls[0], true)
					r := v.FindCallCandidatesWithResolution(c)
					plan, ok := v.ResolveCallPlan(c, fn.ID)
					if !id.Valid() || id != c.Arguments[0].Type {
						t.Fatal("lost producer type")
					}
					if target == "Other" {
						if len(d.Diagnostics) != 1 || d.Diagnostics[0].Code != "BODY_CALL_UNRESOLVED" || ok || len(plan.Arguments) != 0 || len(r.Functions) != 0 {
							t.Fatalf("wrong nominal member: %v", d.Formatted)
						}
						continue
					}
					if order == other+take && id == fn.Parameters[0].Type {
						t.Fatal("expected distinct nilable IDs")
					}
					if len(d.Diagnostics) != 0 || len(r.Functions) != 1 || r.Functions[0] != fn.ID || !ok || len(plan.Arguments) != 1 || plan.Arguments[0].Adaptation != AdaptExact || plan.Arguments[0].Source.Type != id {
						t.Errorf("%s: selection=%v plan=%t %v", body, r.Functions, ok, d.Formatted)
					}
				}
			}
		}
	}
}
