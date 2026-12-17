package compiler

import (
	"os"
	"testing"
)

func TestRestTailPlans(t *testing.T) {
	for name, counts := range map[string][]int{"formal": {0, 2, 1}, "block": {0, 2}, "explicit": {1}, "inline": {2}, "export": {2}, "prefix": {2}, "selector": {1}} {
		t.Run(name, func(t *testing.T) {
			data, err := os.ReadFile("../ir/testdata/input/success/rest_tail_" + name + ".tup")
			if err != nil {
				t.Fatal(err)
			}
			graph, err := Load(fixture(t, map[string]string{"app.tup": string(data)}))
			if err != nil {
				t.Fatal(err)
			}
			p, d, err := graph.Check()
			if err != nil || !p.Valid() || len(d.Diagnostics) != 0 || len(p.Calls) != len(counts) {
				t.Fatal(err, d.Formatted, len(p.Calls))
			}
			for i, call := range p.Calls {
				ids := p.FindCallCandidates(call)
				if len(ids) != 1 {
					t.Fatal(ids)
				}
				fn, _ := p.Functions.Find(ids[0])
				plan, ok := p.ResolveCallPlan(call, fn.ID)
				last := len(fn.Parameters) - 1
				if !ok || plan.Rest == nil || plan.Rest.Count != counts[i] || plan.Rest.Parameter != last-1 || len(plan.Arguments) != len(call.Arguments) || plan.Arguments[len(plan.Arguments)-1].Parameter != last {
					t.Fatal(plan)
				}
				tail := call.Arguments[len(call.Arguments)-1]
				typ, _ := p.Types.Find(tail.Type)
				if typ.Callable == nil || tail.Type != fn.Parameters[last].Type {
					t.Fatal(tail)
				}
				if name == "selector" {
					original := call.SelectorTypes[2]
					call.SelectorTypes[2] = call.SelectorTypes[1]
					if p.Valid() {
						t.Fatal("non-callable after rest selector")
					}
					call.SelectorTypes[2] = original
				}
				if name == "formal" || name == "selector" {
					continue
				}
				cb := tail.Callback
				if cb == nil {
					t.Fatal("missing callback")
				}
				saved := *cb
				if cb.Expression != nil {
					bad := *cb.Expression
					bad.TypeArguments = nil
					cb.Expression = &bad
				} else if cb.Function.Valid() {
					cb.Function = fn.ID
				} else {
					t.Fatal(cb)
				}
				if p.Valid() {
					t.Fatal("accepted corrupted callback")
				}
				*cb = saved
				if !p.Valid() {
					t.Fatal("failed to restore callback")
				}
			}
		})
	}
}
