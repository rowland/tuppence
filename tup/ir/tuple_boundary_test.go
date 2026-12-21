package ir

import (
	"strings"
	"testing"
)

func TestTupleBoundaryParity(t *testing.T) {
	const lib = `Word: type(internal.I64)
Named: type(left: Word, right: Word)
produce: fn(n: Word) (left: Word, right: Word) { (n,n) }
`
	for _, tc := range []struct {
		target string
		match  bool
	}{
		{"(left: Word, right: Word)", true},
		{"(right: Word, left: Word)", false},
		{"(Word, Word)", false},
		{"Named", false},
	} {
		for _, body := range []string{"take(produce(n))", "a = produce(n)\n b = a\n take(x: b)"} {
			src := `(Word, Named) = import("lib")
(produce) = import("lib")
take = fn(x: ` + tc.target + `) Word { 0 }
check = fn(n: Word) Word { ` + body + ` }`
			p, d := buildSelectiveFunctions(t, "lib", lib, src)
			take, _ := functionByName(p, "take")
			prod, _ := functionByName(p, "produce")
			if !p.Valid() || len(p.Calls) != 2 || prod.Result == take.Parameters[0].Type {
				t.Fatalf("%s: %v calls=%v", body, d.Formatted, p.Calls)
			}
			call := p.Calls[1]
			r := p.FindCallCandidatesWithResolution(call)
			plan, ok := p.ResolveCallPlan(call, take.ID)
			if tc.match {
				if len(d.Diagnostics) != 0 || len(r.Functions) != 1 || r.Functions[0] != take.ID || !ok || len(plan.Arguments) != 1 || plan.Arguments[0].Adaptation != AdaptExact || plan.Arguments[0].Source.Type != prod.Result || plan.Arguments[0].Cast.Valid() {
					t.Errorf("%s %s: selection %v plan=%t %v", tc.target, body, r.Functions, ok, d.Formatted)
				}
			} else if len(r.Functions) != 0 || ok || len(d.Diagnostics) != 1 || d.Diagnostics[0].Code != "BODY_CALL_UNRESOLVED" || int(d.Diagnostics[0].Origin.Primary.Start) != strings.LastIndex(src, "take(") {
				t.Errorf("%s %s: selection %v plan=%t %v", tc.target, body, r.Functions, ok, d.Formatted)
			}
		}
	}
}

func TestTupleBoundaryGeneric(t *testing.T) {
	const lib = `Word: type(internal.I64)
produce: fn(n: Word) (x: (Word, Word), y: []Word) { produce(n) }
take: fn(n: Word, x: (x: (Word, Word), y: []Word)) Word { n }
`
	for _, shape := range []string{"(x: (Word, Word), y: []Word)", "(x: (Word, Other), y: []Word)"} {
		for _, expr := range []string{"take(n,local(n))", "fixed(n,produce(n))", "both(produce(n),local(n))", "both(local(n),produce(n))"} {
			src := `(Word) = import("lib")
(produce,take) = import("lib")
Other = type(internal.I64)
local = fn(n: Word) ` + shape + ` { local(n) }
fixed[t] = fn(n: t, x: ` + shape + `) t { n }
both[t] = fn(x: t, y: t) Word { 0 }
check = fn(n: Word) Word { ` + expr + ` }`
			p, d := buildSelectiveFunctions(t, "lib", lib, src)
			if !p.Valid() || len(p.Calls) == 0 {
				t.Fatal(d.Formatted)
			}
			call := p.Calls[len(p.Calls)-1]
			r := p.FindCallCandidatesWithResolution(call)
			if strings.Contains(shape, "Other") {
				if len(d.Diagnostics) != 1 || d.Diagnostics[0].Code != "BODY_CALL_UNRESOLVED" || len(r.Functions) != 0 {
					t.Errorf("%s: %v %v", expr, d.Formatted, r.Functions)
				}
				continue
			}
			if len(d.Diagnostics) != 0 || len(r.Functions) != 1 {
				t.Errorf("%s: %v %v", expr, d.Formatted, r.Functions)
				continue
			}
			plan, ok := p.ResolveCallPlan(call, r.Functions[0])
			if !ok || len(plan.Arguments) != 2 || plan.Arguments[1].Adaptation != AdaptExact {
				t.Errorf("%s: %+v", expr, plan)
			}
			if call.Name == "both" {
				bound, ok := p.BindGenericCallArguments(call, r.Functions[0])
				if !ok || bound.Deferred || len(bound.TypeArguments) != 1 || bound.TypeArguments[0] != call.Arguments[0].Type {
					t.Errorf("%s: %+v", expr, bound)
				}
			}
		}
	}
}
func TestTupleBoundaryPrecedence(t *testing.T) {
	const lib = `Word: type(internal.I64)
produce: fn(n: Word) (left: Word, right: Word) { (n,n) }`
	for _, tc := range []struct {
		target  string
		generic bool
	}{
		{"(left: Word, right: Word)", false},
		{"(right: Word, left: Word)", true},
	} {
		src := `(Word) = import("lib")
(produce) = import("lib")
take = fn(x: ` + tc.target + `) Word { 0 }
take[t] = fn(x: t) Word { 1 }
check = fn(n: Word) Word { take(produce(n)) }`
		p, d := buildSelectiveFunctions(t, "lib", lib, src)
		if !p.Valid() || len(d.Diagnostics) != 0 || len(p.Calls) != 2 {
			t.Fatal(d.Formatted)
		}
		r := p.FindCallCandidatesWithResolution(p.Calls[1])
		if len(r.Functions) != 1 {
			t.Fatal(r.Functions)
		}
		fn, ok := p.findFunction(r.Functions[0])
		if !ok || fn.Generic != tc.generic {
			t.Errorf("%s: generic=%v", tc.target, fn.Generic)
		}
	}
}
