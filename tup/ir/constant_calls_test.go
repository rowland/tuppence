package ir

import "testing"

func TestConstantSignedEvidence(t *testing.T) {
	p, d := buildSelectiveFunctions(t, "cfg", "", "Int = type(internal.I64)\nn = 1 - 3\npick = fn(x: n) Int { x }\nrun = fn() Int { pick() }\n")
	if len(d.Formatted) != 0 || len(p.Calls) != 1 {
		t.Fatal(d.Formatted)
	}
	c := p.Calls[0]
	id := p.FindCallCandidates(c)[0]
	for i := range p.Expressions {
		e := &p.Expressions[i]
		if e.constant != nil {
			e.constant.negative = false
			e.LiteralNegated = false
		}
	}
	if _, ok := p.ResolveCallPlan(c, id); ok || p.Valid() || len(p.FindCallCandidates(c)) != 0 {
		t.Fatal("accepted a changed fold sign")
	}
}

func TestConstantCalls(t *testing.T) {
	for _, tc := range []struct {
		body, target string
		omitted      bool
	}{
		{"pick[t] = fn(x: t, n: limit) t { x }\nrun = fn(i: Int) Int { pick(i) }", "pick", true},
		{"pick[t] = fn(x: t, n: limit) t { x }\nrun = fn(i: Int) Int { pick(i, i) }", "pick", false},
		{"run = fn() Int { size = limit + 1; inner = fn(x: size) Int { x }; inner() }", "inner", true},
		{"run = fn(i: Int) Int { size = limit + 1; inner[t] = fn(x: t, y: size) t { x }; inner(i) }", "inner", true},
	} {
		p, d := buildSelectiveFunctions(t, "cfg", "", "Int = type(internal.I64)\nlimit = base + 1\nbase = 4\n"+tc.body)
		if len(d.Formatted) != 0 || len(p.Calls) != 1 || len(p.Defaults) != 1 {
			t.Error(tc, d.Formatted, len(p.Calls), len(p.Defaults))
			continue
		}
		c := p.Calls[0]
		ids := p.FindCallCandidates(c)
		if len(ids) != 1 || c.Name != tc.target {
			t.Error(tc, ids)
			continue
		}
		plan, ok := p.ResolveCallPlan(c, ids[0])
		if !ok || (len(plan.Defaults) == 1) != tc.omitted {
			t.Error(tc, plan)
		}
	}
}
