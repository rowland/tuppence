package compiler

import (
	"bytes"
	"os"
	"slices"
	"testing"

	"github.com/rowland/tuppence/tup/ir"
)

func TestDeclaredArrayParameterExit(t *testing.T) {
	for _, tail := range []string{"return xs", "saved = xs\n return saved", "saved = xs\n copy = saved\n copy"} {
		t.Run(tail, func(t *testing.T) {
			p, d := checkSource(t, `Bool = type(internal.BOOL)
Small = type(internal.I8)
sample = fn(a: Bool, x: Small, xs: []Small) []Small {
 ys = Small[x]
 if a { return ys }
 `+tail+`
}`)
			if len(d.Diagnostics) != 0 || !p.Valid() {
				t.Fatal(d.Formatted)
			}
			for i, fn := range p.Functions {
				if len(fn.ArrayGuards) == 0 {
					continue
				}
				early, ok := p.PlanArrayExit(fn.ID, []int{1})
				if !ok || early.Result != fn.ArrayLocals[0].Init.Origin.Primary || len(early.Steps[0].Release) != 0 {
					t.Fatal(early)
				}
				late, ok := p.PlanArrayExit(fn.ID, []int{0})
				if !ok || late.Parameter != "xs" || late.Type != fn.Parameters[2].Type || late.Result.Valid() || len(late.Steps) != 2 || !slices.Equal(late.Steps[1].Release, []ir.Span{early.Result}) {
					t.Fatal("lost parameter fallthrough", late)
				}
				p.Functions[i].ArrayTailParameter = "x"
				if _, ok := p.PlanArrayExit(fn.ID, []int{0}); ok || p.Valid() {
					t.Fatal("accepted scalar parameter fallthrough")
				}
				return
			}
			t.Fatal("missing guard")
		})
	}
}

func TestArrayExitPlan(t *testing.T) {
	for _, name := range []string{"storage_exit", "block_call", "block_parameter", "block_template", "guard_call_local", "guard_snapshot", "call_mut_restore"} {
		t.Run(name, func(t *testing.T) {
			src, err := os.ReadFile("../ir/testdata/input/success/array_" + name + ".tup")
			if err != nil {
				t.Fatal(err)
			}
			graph, err := Load(fixture(t, map[string]string{"app.tup": string(src)}))
			if err != nil {
				t.Fatal(err)
			}
			p, d, err := graph.Check()
			if err != nil || !p.Valid() || len(d.Diagnostics) != 0 {
				t.Fatal(err, d.Formatted)
			}
			for _, fn := range p.Functions {
				decl, _ := p.Declarations.Find(fn.Declaration)
				if decl.Name != "sample" {
					continue
				}
				plan := func(trace ...int) ir.ArrayExitPlan {
					t.Helper()
					a, ok := p.PlanArrayExit(fn.ID, trace)
					if !ok || a.Owner != fn.ID || !a.Type.Valid() {
						t.Fatal(trace, a)
					}
					for _, step := range a.Steps {
						for _, v := range step.Producers {
							if v.Call.Valid() {
								call, ok := p.Calls.Find(v.Call)
								if !ok || call.Origin.Primary != v.Site || v.Build.Build != 0 {
									t.Fatal(v)
								}
							} else if !v.Build.ValidFor(p) || v.Build.Site != v.Site {
								t.Fatal(v)
							}
						}
					}
					return a
				}
				switch name {
				case "storage_exit":
					line := func(s ir.Span) int { return bytes.Count(src[:s.Start], []byte("\n")) + 1 }
					for _, tc := range []struct {
						trace, events []int
						result        int
					}{
						// Positive lines construct, negative lines end lifetimes, zero ends a step.
						{[]int{2}, []int{7, 9, 11, -11, -7, 0}, 9},
						{[]int{1, 1}, []int{7, 9, -9, 0, 15, 16, -15, -7, 0}, 16},
						{[]int{0, 1}, []int{7, 0, 15, 16, -15, -7, 0}, 16},
						{[]int{1, 0}, []int{7, 9, -9, 0, 15, 0, -15, 0}, 7},
						{[]int{0, 0}, []int{7, 0, 15, 0, -15, 0}, 7},
					} {
						a := plan(tc.trace...)
						var events []int
						for _, step := range a.Steps {
							for _, v := range step.Producers {
								events = append(events, line(v.Site))
							}
							for _, site := range step.Release {
								events = append(events, -line(site))
							}
							events = append(events, 0)
						}
						if !slices.Equal(events, tc.events) || line(a.Result) != tc.result {
							t.Fatal(tc.trace, events, a.Result)
						}
					}
					for _, trace := range [][]int{nil, {0}, {1}, {2, 0}, {-1, 0}, {3}, {0, 2}, {1, 0, 0}} {
						if a, ok := p.PlanArrayExit(fn.ID, trace); ok || len(a.Steps) != 0 {
							t.Fatal("invalid trace", trace, a)
						}
					}
					bad := plan(0, 1).Steps[1].Producers[1].Build
					bad.Guard = fn.ArrayGuards[0].Site
					if bad.ValidFor(p) {
						t.Fatal("retargeted guard return")
					}
				case "block_call":
					a := plan(1)
					step := a.Steps[0]
					if len(step.Producers) != 2 || !step.Producers[1].Call.Valid() || a.Result != step.Producers[1].Site || !slices.Equal(step.Release, []ir.Span{step.Producers[0].Site}) {
						t.Fatal(a)
					}
					if b := plan(0); len(b.Steps[0].Producers) != 0 || b.Steps[1].Producers[0].Build.Build != ir.ArrayEmpty {
						t.Fatal(b)
					}
				case "block_parameter":
					if a := plan(0); a.Parameter != "xs" || a.Result.Valid() || a.Type == plan(1).Type {
						t.Fatal(a)
					}
				case "block_template":
					a := plan(1)
					g := fn.ArrayGuards[0]
					if a.Result != g.Value || a.Result == g.Init.Origin.Primary || len(a.Steps[0].Producers) != 1 {
						t.Fatal(a)
					}
				case "guard_snapshot", "guard_call_local":
					early, late := plan(1), plan(0)
					if len(early.Steps) != 1 || len(early.Steps[0].Producers) != 1 || len(early.Steps[0].Release) != 0 || early.Result != early.Steps[0].Producers[0].Site {
						t.Fatal(early)
					}
					if len(late.Steps) != 2 || len(late.Steps[1].Producers) != 1 || late.Result != late.Steps[1].Producers[0].Site || !slices.Equal(late.Steps[1].Release, []ir.Span{early.Result}) {
						t.Fatal(late)
					}
				case "call_mut_restore":
					a := plan()
					if len(a.Steps[0].Producers) != 2 || a.Result != fn.ArrayLocals[0].CallSite || !slices.Equal(a.Steps[0].Release, []ir.Span{fn.ArrayLocals[1].CallSite}) {
						t.Fatal(a)
					}
				}
				return
			}
			t.Fatal("missing sample")
		})
	}
}
