package compiler

import (
	"os"
	"slices"
	"testing"

	"github.com/rowland/tuppence/tup/ir"
)

// Compare abandonment at each producer with an independent replay of
// successful stores and completed scope exits along the same path.
func TestArrayFailure(t *testing.T) {
	for _, tc := range []struct {
		name  string
		paths [][]int
	}{
		{"failure", [][]int{{0}, {1}, {2}}},
		{"exit", [][]int{{0, 0}, {0, 1}, {1, 0}, {1, 1}, {2}}},
		{"guard", [][]int{{0, 0}, {0, 1}, {1, 0}, {1, 1}, {2}}},
		{"snapshot", [][]int{nil}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			src, err := os.ReadFile("../ir/testdata/input/success/array_storage_" + tc.name + ".tup")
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
			for _, fn := range p.Functions {
				decl, _ := p.Declarations.Find(fn.Declaration)
				if decl.Name != "sample" {
					continue
				}
				for _, trace := range tc.paths {
					path, ok := p.PlanArrayExit(fn.ID, trace)
					if !ok {
						t.Fatal(trace)
					}
					var live []ir.Span
					for _, step := range path.Steps {
						for _, v := range step.Producers {
							if !v.Call.Valid() {
								a := v.Build
								req := int64(0)
								slots := a.Count
								if a.EvaluateCapacity {
									req = 10
									slots = 5
								}
								for done := uint64(0); done <= slots; done++ {
									failure, ok := a.PlanFailure(p, req, 5, done)
									if !ok || failure.Owner != fn.ID || failure.Site != v.Site || failure.Partial.Publish || !failure.Partial.Discard || failure.Partial.Drop != done || !slices.Equal(failure.Release, live) {
										t.Fatalf("trace %v at %v after %d: %+v; live %v", trace, v.Site, done, failure, live)
									}
								}
								if bad, ok := a.PlanFailure(p, req, 5, slots+1); ok || bad.Partial.Discard || len(bad.Release) != 0 {
									t.Fatal("excess stores", bad)
								}
								a.Site.Start++
								if _, ok := a.PlanFailure(p, req, 5, 0); ok {
									t.Fatal("changed source")
								}
							}
							live = append([]ir.Span{v.Site}, live...)
						}
						for _, site := range step.Release {
							i := slices.Index(live, site)
							if i < 0 {
								t.Fatal("double release", site)
							}
							live = slices.Delete(live, i, i+1)
						}
					}
					if len(live) != 1 || live[0] != path.Result {
						t.Fatal(trace, live)
					}
				}
				return
			}
			t.Fatal("missing sample")
		})
	}
}

func TestArrayFailureTemplate(t *testing.T) {
	p, d := checkSource(t, `sample = fn(x: Int) []Int {
    seed = [1, 2]
    prior = [x]
    return seed
}`)
	if !p.Valid() || len(d.Diagnostics) != 0 {
		t.Fatal(d.Formatted)
	}
	for _, f := range p.Functions {
		a, ok := p.PlanArrayReturn(f.ID)
		if !ok {
			continue
		}
		if len(f.ArrayLocals) != 1 || a.Site.Start >= f.ArrayLocals[0].Init.Origin.Primary.Start {
			t.Fatal("expected earlier template", a)
		}
		failure, ok := a.PlanFailure(p, 0, 2, 1)
		if !ok || failure.Partial.Drop != 0 || !failure.Partial.Discard || !slices.Equal(failure.Release, []ir.Span{f.ArrayLocals[0].Init.Origin.Primary}) {
			t.Fatal(failure)
		}
		return
	}
	t.Fatal("missing template")
}
func TestArrayFailureReservationAndFill(t *testing.T) {
	p, d := checkSource(t, `Byte = type(internal.U8)
String = type([]Byte)
sample = fn(n: Int, x: String) [4]String {
    prior = [x]
    buffer = array(String, n)
    return [4]String[x]
}`)
	if !p.Valid() || len(d.Diagnostics) != 0 {
		t.Fatal(d.Formatted)
	}
	for _, fn := range p.Functions {
		fill, ok := p.PlanArrayReturn(fn.ID)
		if !ok {
			continue
		}
		locals, ok := p.PlanArrayLocals(fn.ID)
		if !ok || len(locals) != 2 || locals[1].Build != ir.ArrayReserve || fill.Build != ir.ArrayRepeat {
			t.Fatal(locals, fill)
		}
		for _, n := range []int64{-1, 0, 10} {
			failure, ok := locals[1].PlanFailure(p, n, 5, 0)
			if !ok || failure.Partial.Drop != 0 || !slices.Equal(failure.Release, []ir.Span{locals[0].Site}) {
				t.Fatal(failure)
			}
			if _, ok := locals[1].PlanFailure(p, n, 5, 1); ok {
				t.Fatal("spare capacity counted as initialized")
			}
		}
		for done := uint64(0); done <= 4; done++ {
			failure, ok := fill.PlanFailure(p, 0, 5, done)
			if !ok || failure.Partial.Drop != done || !slices.Equal(failure.Release, []ir.Span{locals[1].Site, locals[0].Site}) {
				t.Fatal(failure)
			}
		}
		return
	}
	t.Fatal("missing fill")
}
