package ir

import (
	"strings"
	"testing"
)

func TestNestedApplicationLeaves(t *testing.T) {
	for _, types := range [][2]string{
		{"[]Word", "[]Word"}, {"[2]Word", "[2]Word"}, {"[2]Word", "[3]Word"}, {"[2]Word", "[]Word"}, {"[]Word", "[2]Word"},
		{"[][]Word", "[][]Word"}, {"[2][]Word", "[2][]Word"}, {"[][2]Word", "[][2]Word"},
		{"[][2]Word", "[][3]Word"}, {"[][2]Word", "[][]Word"}, {"[2][]Word", "[][2]Word"},
	} {
		lib := strings.ReplaceAll(nestedBoxLib, "(left: Word, right: Word)", types[0])
		for _, expr := range []string{"take(produce(n),n)", "fixed(produce(n),n)", "pick(produce(n),v)", "pick(value: v, box: produce(n))"} {
			src := nestedBoxImports + strings.ReplaceAll(`take = fn(box: Box[Box[LEAF]], value: Word) Word { value }
fixed[t] = fn(box: Box[Box[LEAF]], value: t) t { value }
pick[t] = fn(box: Box[Box[t]], value: t) Word { 0 }
run = fn(n: Word, v: LEAF) Word { `+expr+` }`, "LEAF", types[1])
			p, d := buildSelectiveFunctions(t, "lib", lib, src)
			if !p.Valid() || len(p.Calls) == 0 {
				t.Fatal(types, d.Formatted)
			}
			c := p.Calls[len(p.Calls)-1]
			fn, ok := functionByName(p, c.Name)
			if !ok || !strings.HasPrefix(expr, c.Name+"(") {
				t.Fatal(expr, d.Formatted)
			}
			r := p.FindCallCandidatesWithResolution(c)
			plan, matched := p.ResolveCallPlan(c, fn.ID)
			if types[0] != types[1] {
				if matched || len(plan.Arguments) != 0 || len(r.Functions) != 0 || len(d.Diagnostics) != 1 || d.Diagnostics[0].Code != "BODY_CALL_UNRESOLVED" {
					t.Errorf("%v %s: unexpected match or diagnostic %v", types, expr, d.Formatted)
				}
				continue
			}
			if len(d.Diagnostics) != 0 || len(r.Functions) != 1 || !matched || len(plan.Arguments) != 2 || plan.Arguments[0].Adaptation != AdaptExact || plan.Arguments[1].Adaptation != AdaptExact {
				t.Errorf("%v %s: matched=%t %v", types, expr, matched, d.Formatted)
				continue
			}
			for i, arg := range plan.Arguments {
				if arg.Source.Type != c.Arguments[i].Type {
					t.Errorf("%v %s: argument %d source type = %v, want %v", types, expr, i, arg.Source.Type, c.Arguments[i].Type)
				}
			}
			if c.Name == "pick" {
				b, ok := p.BindGenericCallArguments(c, fn.ID)
				first := c.Arguments[0].Type
				for {
					v, _ := p.findType(first)
					if v.Application == nil {
						break
					}
					first = v.Application.Arguments[0]
				}
				if !ok || b.Deferred || len(b.TypeArguments) != 1 || b.TypeArguments[0] != first {
					t.Errorf("%v %s: lost binding %v", types, expr, b)
				}
			}
		}
	}
}
