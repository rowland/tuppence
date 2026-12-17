package compiler

import (
	"os"
	"slices"
	"testing"

	"github.com/rowland/tuppence/tup/ir"
)

func TestArrayRestFailure(t *testing.T) {
	src, err := os.ReadFile("../ir/testdata/input/success/array_storage_rest.tup")
	if err != nil {
		t.Fatal(err)
	}
	graph, err := Load(fixture(t, map[string]string{"app.tup": string(src)}))
	if err != nil {
		t.Fatal(err)
	}
	p, d, err := graph.Check()
	if err != nil || len(d.Diagnostics) != 0 || !p.Valid() {
		t.Fatal(err, d.Formatted)
	}
	seen := map[string]bool{}
	for _, c := range p.Calls {
		if c.Name == "keep" {
			continue
		}
		candidates := p.FindCallCandidatesWithResolution(c)
		if len(candidates.Functions) != 1 {
			t.Fatal(c.Name)
		}
		plan, ok := p.ResolveCallPlan(c, candidates.Functions[0])
		if !ok || plan.Rest == nil {
			t.Fatal(c.Name)
		}
		var name string
		for _, a := range c.Arguments {
			if a.Array != nil {
				fn, _ := p.Functions.Find(a.Array.Owner)
				decl, _ := p.Declarations.Find(fn.Declaration)
				name = decl.Name
				break
			}
		}
		seen[name] = true
		t.Run(name, func(t *testing.T) {
			check := func(index int, path []int, request int64, done, drop uint64, count int, release ...int) {
				t.Helper()
				f, ok := p.PlanArrayArgumentFailure(c.ID, index, path, request, 3, done)
				if !ok || f.Call != c.ID || f.Argument != index || f.Partial != (ir.ArrayBuildExit{Discard: true, Drop: drop}) || !slices.Equal(f.Release, release) || len(f.Inner) != len(path) {
					t.Fatal(index, f)
				}
				if len(path) > 0 && f.Inner[0].Partial != (ir.ArrayBuildExit{Discard: true, Drop: done}) {
					t.Fatal(f)
				}
				if count < 0 {
					if f.RestPrefix != nil {
						t.Fatal("pack not started", f)
					}
					return
				}
				want := *plan.Rest
				want.Count = count
				if f.RestPrefix == nil || *f.RestPrefix != want {
					t.Fatal(index, f.RestPrefix, want)
				}
			}
			reject := func(index int, done uint64) {
				t.Helper()
				f, ok := p.PlanArrayArgumentFailure(c.ID, index, nil, 9, 3, done)
				if ok || f.RestPrefix != nil || f.Partial.Discard || len(f.Release) != 0 {
					t.Fatal(index, f)
				}
			}
			switch name {
			case "sample":
				reject(0, 0)
				check(1, nil, 0, 1, 1, 1)
				for done := uint64(0); done <= 3; done++ {
					check(2, nil, 9, done, done, 2)
				}
				reject(2, 4)
			case "mixed":
				check(0, nil, 0, 0, 0, -1)
				check(3, nil, 0, 1, 1, 2, 0)
				// A stale local in the pack invalidates the entire plan.
				a := c.Arguments[1].Array
				old := a.Local
				a.Local++
				if _, ok := p.PlanArrayArgumentFailure(c.ID, 3, nil, 0, 3, 1); ok {
					t.Fatal("accepted stale local")
				}
				a.Local = old
			case "empty":
				if plan.Rest.Count != 0 {
					t.Fatal(plan.Rest)
				}
				check(0, nil, 0, 1, 1, -1)
			case "deep":
				check(0, nil, 0, 0, 0, 0)
				check(1, []int{1}, 0, 2, 1, 1)
			case "named":
				check(0, nil, 0, 1, 1, 0)
				check(1, nil, 0, 1, 1, 1)
			default:
				t.Fatal(c.Name)
			}
		})
	}
	for _, name := range []string{"sample", "mixed", "empty", "deep", "named"} {
		if !seen[name] {
			t.Fatal(name)
		}
	}
}
