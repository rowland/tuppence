package compiler

import (
	"os"
	"testing"

	"github.com/rowland/tuppence/tup/ir"
)

func TestFixedArrayCallPlans(t *testing.T) {
	for _, name := range []string{"formal", "selected", "exact", "reversed", "inline_exact", "local_exact", "computed_fill", "zero", "constructor", "retain"} {
		t.Run(name, func(t *testing.T) {
			data, err := os.ReadFile("../ir/testdata/input/success/array_slice_" + name + ".tup")
			if err != nil {
				t.Fatal(err)
			}
			graph, err := Load(fixture(t, map[string]string{"app.tup": string(data)}))
			if err != nil {
				t.Fatal(err)
			}
			p, d, err := graph.Check()
			if err != nil || !p.Valid() || len(d.Diagnostics) != 0 || len(p.Calls) == 0 {
				t.Fatal(err, d.Formatted)
			}
			call := p.Calls[len(p.Calls)-1]
			ids := p.FindCallCandidates(call)
			if len(ids) != 1 {
				t.Fatal(ids)
			}
			fn, _ := p.Functions.Find(ids[0])
			plan, ok := p.ResolveCallPlan(call, ids[0])
			if !ok || len(plan.Arguments) != 1 {
				t.Fatal(plan)
			}
			a := plan.Arguments[0]
			src, _ := p.Types.Find(a.Source.Type)
			dst, _ := p.Types.Find(fn.Parameters[0].Type)
			if !src.FixedLength || src.Element != dst.Element || a.Cast.Valid() || a.Constructor.Valid() {
				t.Fatal(a)
			}
			switch name {
			case "exact", "reversed", "inline_exact", "local_exact":
				if !dst.FixedLength || a.Adaptation != ir.AdaptExact {
					t.Fatal(a)
				}
			default:
				if dst.FixedLength || a.ResolvedType != dst.ID || a.Adaptation != ir.AdaptFixedToSlice {
					t.Fatal(a)
				}
			}
		})
	}
}
