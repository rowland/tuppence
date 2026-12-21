package ir

import (
	"strings"
	"testing"
)

const nestedBoxLib = `Word: type(internal.I64)
Box[a]: type(value: a)
Wrap[a]: type(value: a)
produce: fn(n: Word) Box[Box[(left: Word, right: Word)]] { produce(n) }
`
const nestedBoxImports = `(Word, Box, Wrap) = import("lib")
(produce) = import("lib")
`

func TestNestedApplicationIdentity(t *testing.T) {
	for _, tc := range []struct {
		target string
		match  bool
	}{
		{"Box[Box[(left: Word, right: Word)]]", true},
		{"Box[Box[(right: Word, left: Word)]]", false},
		{"Box[Wrap[(left: Word, right: Word)]]", false},
		{"Wrap[Box[(left: Word, right: Word)]]", false},
	} {
		src := nestedBoxImports + `take = fn(x: ` + tc.target + `) Word { 0 }
run = fn(n: Word) Word { take(produce(n)) }
relay = fn(n: Word) ` + tc.target + ` { return produce(n) }`
		p, d := buildSelectiveFunctions(t, "lib", nestedBoxLib, src)
		if !p.Valid() {
			t.Fatal(d.Formatted)
		}
		take, _ := functionByName(p, "take")
		producer, _ := functionByName(p, "produce")
		if producer.Result == take.Parameters[0].Type {
			t.Fatal("expected distinct module IDs")
		}
		var call CallExpr
		for _, c := range p.Calls {
			if c.Name == "take" {
				call = c
			}
		}
		if !call.ID.Valid() {
			t.Fatal(d.Formatted)
		}
		for _, v := range []IndexedProgram{p, p.Query().program} {
			r := v.FindCallCandidatesWithResolution(call)
			plan, ok := v.ResolveCallPlan(call, take.ID)
			if tc.match {
				if len(d.Diagnostics) != 0 || len(r.Functions) != 1 || !ok || len(plan.Arguments) != 1 || plan.Arguments[0].Adaptation != AdaptExact || plan.Arguments[0].Source.Type != producer.Result {
					t.Errorf("%s selection=%v plan=%t %v", tc.target, r.Functions, ok, d.Formatted)
				}
			} else if len(r.Functions) != 0 || ok || len(plan.Arguments) != 0 || len(d.Diagnostics) != 2 || d.Diagnostics[0].Code != "BODY_CALL_UNRESOLVED" || d.Diagnostics[1].Code != "BODY_RESULT_MISMATCH" {
				t.Errorf("%s: %v %v", tc.target, r.Functions, d.Formatted)
			}
		}
	}
}

func TestNestedApplicationBinding(t *testing.T) {
	for _, shape := range []string{"(left: Word, right: Word)", "(right: Word, left: Word)"} {
		for _, expr := range []string{"pick(produce(n),v)", "pick(value: v, box: produce(n))"} {
			src := nestedBoxImports + `pick[t] = fn(box: Box[Box[t]], value: t) t { value }
run = fn(n: Word, v: ` + shape + `) ` + shape + ` { ` + expr + ` }`
			p, d := buildSelectiveFunctions(t, "lib", nestedBoxLib, src)
			pick, _ := functionByName(p, "pick")
			if !p.Valid() || len(p.Calls) == 0 {
				t.Fatal(d.Formatted)
			}
			call := p.Calls[len(p.Calls)-1]
			if call.Name != "pick" {
				t.Fatal(d.Formatted)
			}
			r := p.FindCallCandidatesWithResolution(call)
			plan, ok := p.ResolveCallPlan(call, pick.ID)
			b, bound := p.BindGenericCallArguments(call, pick.ID)
			if strings.HasPrefix(shape, "(right") {
				if ok || bound || len(r.Functions) != 0 || len(d.Diagnostics) != 1 || d.Diagnostics[0].Code != "BODY_CALL_UNRESOLVED" {
					t.Errorf("expected conflict: %s %v", expr, d.Formatted)
				}
				continue
			}
			if len(d.Diagnostics) != 0 || !ok || !bound || len(r.Functions) != 1 || len(plan.Arguments) != 2 || len(b.TypeArguments) != 1 || b.Deferred {
				t.Errorf("%s: selection=%v plan=%t bound=%v %v", expr, r.Functions, ok, b, d.Formatted)
				continue
			}
			first := call.Arguments[0].Type
			for {
				v, _ := p.findType(first)
				if v.Application == nil {
					break
				}
				first = v.Application.Arguments[0]
			}
			if first != b.TypeArguments[0] || plan.Arguments[0].Adaptation != AdaptExact || plan.Arguments[1].Adaptation != AdaptExact {
				t.Errorf("lost original binder or exact plan: %s", expr)
			}
		}
	}
}

func TestNestedApplicationPhantom(t *testing.T) {
	const lib = `Word: type(internal.I64)
Tag[a]: type(count: Word)
produce: fn(n: Word) Tag[(left: Word, right: Word)] { produce(n) }`
	for _, name := range []string{"left", "other"} {
		src := `(Word, Tag) = import("lib")
(produce) = import("lib")
run = fn(n: Word) Tag[(` + name + `: Word, right: Word)] { produce(n) }`
		p, d := buildSelectiveFunctions(t, "lib", lib, src)
		if !p.Valid() || name == "left" && len(d.Diagnostics) != 0 || name == "other" && (len(d.Diagnostics) != 1 || d.Diagnostics[0].Code != "BODY_RESULT_MISMATCH") {
			t.Fatal(d.Formatted)
		}
		run, _ := functionByName(p, "run")
		typ, _ := p.findType(run.Result)
		if typ.Application == nil {
			t.Fatal("expected application")
		}
		typ.Application.Arguments[0] = TypeID(0xffffffff)
		if p.ordinaryResult(run.Result) {
			t.Error("accepted missing phantom argument")
		}
	}
}
func TestNestedApplicationFixedLeaf(t *testing.T) {
	for _, label := range []string{"left", "other"} {
		src := nestedBoxImports + `fixed[t] = fn(box: Box[Box[(` + label + `: Word, right: Word)]], value: t) t { value }
run = fn(n: Word) Word { fixed(produce(n),n) }`
		p, d := buildSelectiveFunctions(t, "lib", nestedBoxLib, src)
		fn, ok := functionByName(p, "fixed")
		if !ok || !p.Valid() || len(p.Calls) == 0 {
			t.Fatal(d.Formatted)
		}
		c := p.Calls[len(p.Calls)-1]
		plan, matched := p.ResolveCallPlan(c, fn.ID)
		if label == "left" {
			if len(d.Diagnostics) != 0 || !matched || len(plan.Arguments) != 2 || plan.Arguments[0].Adaptation != AdaptExact {
				t.Errorf("%v: %+v", d.Formatted, plan)
			}
		} else if len(d.Diagnostics) != 1 || d.Diagnostics[0].Code != "BODY_CALL_UNRESOLVED" || matched || len(plan.Arguments) != 0 {
			t.Errorf("accepted wrong fixed argument: %v", d.Formatted)
		}
	}
}
