package ir

import (
	"fmt"
	"testing"
)

func TestExactTypeNesting(t *testing.T) {
	const library = `Word: type(internal.I64)
Other: type(internal.I64)
Box[a]: type(value: a)
`
	const imports = `(Word, Other, Box) = import("lib")
(take) = import("lib")
`
	for _, tc := range []struct {
		name, left, right string
		equal             bool
	}{
		{"same", "([]Word | []Other)", "([]Word | []Other)", true},
		{"reverse", "([]Word | []Other)", "([]Other | []Word)", true},
		{"extent", "([]Word | []Other)", "([2]Other | []Word)", false},
		{"element", "([]Word | []Other)", "([]Word | [][]Other)", false},
		{"array", "[][2]Word", "[][2]Word", true},
		{"tuple", "(x: Word, y: Other)", "(x: Word, y: Other)", true},
		{"labels", "(x: Word, y: Word)", "(y: Word, x: Word)", false},
	} {
		a, b := tc.left, tc.right
		for depth := 0; depth <= 2; depth++ {
			t.Run(fmt.Sprintf("%s/%d", tc.name, depth), func(t *testing.T) {
				p, d := buildSelectiveFunctions(t, "lib", library+"take: fn(x: "+a+") Word { 0 }\n", imports+"run = fn(x: "+b+", y: "+a+") Word { take(x) }\n")
				take, _ := functionByName(p, "take")
				run, _ := functionByName(p, "run")
				if len(p.Calls) != 1 || len(take.Parameters) != 1 || len(run.Parameters) != 2 {
					t.Fatal(d.Formatted)
				}
				ids := []TypeID{take.Parameters[0].Type, run.Parameters[0].Type, run.Parameters[1].Type}
				if ids[0] == ids[1] {
					t.Fatal("need independent types")
				}
				for _, q := range []IndexedProgram{p, p.Query().program} {
					for i, x := range ids {
						for j, y := range ids {
							want := tc.equal || (i == 1) == (j == 1)
							if q.exactValueType(x, y) != want {
								t.Fatalf("identity of %v at %d,%d: want %t", ids, i, j, want)
							}
						}
					}
					c := q.Calls[0]
					r := q.FindCallCandidatesWithResolution(c)
					plan, ok := q.ResolveCallPlan(c, take.ID)
					if tc.equal {
						if len(d.Diagnostics) != 0 || len(r.Functions) != 1 || r.Functions[0] != take.ID || !ok || len(plan.Arguments) != 1 || plan.Arguments[0].Adaptation != AdaptExact || plan.Arguments[0].Source.Type != ids[1] {
							t.Fatal(d.Formatted, r.Functions, plan)
						}
					} else if len(d.Diagnostics) != 1 || d.Diagnostics[0].Code != "BODY_CALL_UNRESOLVED" || len(r.Functions) != 0 || ok {
						t.Fatal(d.Formatted, r.Functions, plan)
					}
				}
			})
			a = "Box[" + a + "]"
			b = "Box[" + b + "]"
		}
	}
}
func TestExactTypeBinding(t *testing.T) {
	for _, tc := range []struct {
		right string
		equal bool
	}{
		{"([]Other | []Word)", true}, {"([2]Other | []Word)", false},
	} {
		for _, args := range []string{"x, y", "b: y, a: x"} {
			p, d := buildSelectiveFunctions(t, "lib", "", `Word = type(internal.I64)
Other = type(internal.I64)
pick[t] = fn(a: t, b: t) Word { 0 }
run = fn(x: ([]Word | []Other), y: `+tc.right+`) Word { pick(`+args+`) }`)
			if len(p.Calls) != 1 {
				t.Fatal(d.Formatted)
			}
			fn, _ := functionByName(p, "pick")
			for _, q := range []IndexedProgram{p, p.Query().program} {
				c := q.Calls[0]
				r := q.FindCallCandidatesWithResolution(c)
				plan, ok := q.ResolveCallPlan(c, fn.ID)
				if !tc.equal {
					if ok || len(r.Functions) != 0 || len(d.Diagnostics) != 1 || d.Diagnostics[0].Code != "BODY_CALL_UNRESOLVED" {
						t.Fatal(d.Formatted, r.Functions, plan)
					}
					continue
				}
				if len(d.Diagnostics) != 0 || len(r.Functions) != 1 || r.Functions[0] != fn.ID || len(r.GenericBindings) != 1 || len(r.GenericBindings[0].TypeArguments) != 1 || r.GenericBindings[0].TypeArguments[0] != c.Arguments[0].Type || !ok || len(plan.Arguments) != 2 {
					t.Fatal(d.Formatted, r.GenericBindings, plan)
				}
				for i, arg := range plan.Arguments {
					if arg.Source.Type != c.Arguments[i].Type || arg.Adaptation != AdaptExact {
						t.Fatal(plan)
					}
				}
			}
		}
	}
}
func TestExactTypeBoundary(t *testing.T) {
	p, d := buildSelectiveFunctions(t, "lib", "", `Word = type(internal.I64)
Bytes = []Word
sample = fn(x: Bytes, y: []Word) Word { 0 }
open[t] = fn(a: []t, b: []t) Word { 0 }`)
	if len(d.Diagnostics) != 0 {
		t.Fatal(d.Formatted)
	}
	fn, _ := functionByName(p, "sample")
	a, b := fn.Parameters[0].Type, fn.Parameters[1].Type
	generic, _ := functionByName(p, "open")
	x, y := generic.Parameters[0].Type, generic.Parameters[1].Type
	for _, q := range []IndexedProgram{p, p.Query().program} {
		if q.exactValueType(0, 0) {
			t.Fatal("missing types cannot prove equality")
		}
		if q.exactValueType(a, b) || !q.passesUnchanged(a, b) {
			t.Fatal("array argument compatibility is not identity")
		}
		if x == y || q.exactValueType(x, y) {
			t.Fatal("distinct open terms cannot prove concrete identity", x, y)
		}
	}
}
