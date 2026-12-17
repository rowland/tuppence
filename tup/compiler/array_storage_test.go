package compiler

import (
	"os"
	"testing"

	"github.com/rowland/tuppence/tup/ir"
)

func TestArrayStorage(t *testing.T) {
	if _, ok := (ir.ArrayBuildBounds{}).Exit(0, true); ok {
		t.Fatal("published unbound destination")
	}
	type want struct {
		mode                   ir.ArrayBuild
		slots, capacity, evals uint64
		drops                  bool
	}
	for group, cases := range map[string]map[string]want{
		"values": {
			"table":   {ir.ArrayBulkScalar, 3, 3, 0, false},
			"ordered": {ir.ArrayStores, 3, 3, 3, false},
			"empty":   {ir.ArrayEmpty, 0, 0, 0, false},
			"repeat":  {ir.ArrayRepeat, 4, 4, 1, true},
			"labels":  {ir.ArrayLiteralBytes, 2, 2, 0, true},
			"values":  {ir.ArrayStores, 3, 3, 3, true},
		},
		"loops": {
			"reserve": {ir.ArrayReserve, 0, 5, 0, false},
			"fixed":   {ir.ArrayGenerate, 8, 8, 8, false},
			"indices": {ir.ArrayGenerate, 5, 5, 5, false},
			"labels":  {ir.ArrayGenerate, 5, 5, 5, true},
			"repeat":  {ir.ArrayGenerate, 4, 4, 4, true},
		}} {
		src, err := os.ReadFile("../ir/testdata/input/success/array_storage_" + group + ".tup")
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
			w, expected := cases[decl.Name]
			plan, ok := p.PlanArrayReturn(fn.ID)
			if ok != expected {
				t.Fatal(decl.Name, plan)
			}
			if !ok {
				continue
			}
			delete(cases, decl.Name)
			if plan.Build != w.mode || plan.DropPrefix != w.drops || !plan.ValidFor(p) {
				t.Fatal(decl.Name, plan)
			}
			var request int64
			if plan.EvaluateCapacity {
				request = 9
			}
			build, ok := plan.Bind(p, request, 5)
			if !ok || build.Slots() != w.slots || build.Capacity() != w.capacity || build.Evaluations() != w.evals {
				t.Fatal(decl.Name, build)
			}
			for k := uint64(0); k <= w.slots; k++ {
				exit, ok := build.Exit(k, false)
				drops := uint64(0)
				if w.drops {
					drops = k
				}
				if !ok || exit.Publish || exit.Drop != drops || !exit.Discard {
					t.Fatal(decl.Name, k, exit)
				}
				exit, ok = build.Exit(k, true)
				if ok != (k == w.slots) || ok && (!exit.Publish || exit.Discard || exit.Drop != 0) {
					t.Fatal(decl.Name, k, exit)
				}
			}
			if _, ok := build.Exit(w.slots+1, false); ok {
				t.Fatal("accepted excess stores")
			}
			if plan.EvaluateCapacity {
				for _, n := range []int64{-1 << 63, -1, 0, 1, 1<<63 - 1} {
					b, ok := plan.Bind(p, n, 5)
					if !ok || b.Capacity() != uint64(max(int64(0), min(n, int64(5)))) || b.Slots() > b.Capacity() || n <= 0 && b.Evaluations() != 0 {
						t.Fatal(n, b)
					}
				}
			}
			bad := plan
			bad.DropPrefix = !plan.DropPrefix
			if _, ok := bad.Bind(p, request, 5); ok {
				t.Fatal("forged cleanup")
			}
			bad = plan
			bad.Element = 0
			if bad.ValidFor(p) {
				t.Fatal("forged element")
			}
			bad = plan
			bad.Site.Start++
			if bad.ValidFor(p) {
				t.Fatal("forged source")
			}
			fn.BodyArray.Length++
			if plan.ValidFor(p) {
				t.Fatal("invalid source length")
			}
			fn.BodyArray.Length--
		}
		if len(cases) != 0 {
			t.Fatal(cases)
		}
	}
}
func TestArrayLocalStorage(t *testing.T) {
	for name, want := range map[string][]ir.ArrayBuild{
		"storage_snapshot":    {ir.ArrayGenerate, ir.ArrayStores},
		"computed_alias":      {ir.ArrayStores},
		"capture_template":    {ir.ArrayBulkScalar, ir.ArrayEmpty},
		"call_mut_restore":    {},
		"call_mut_order":      {ir.ArrayBulkScalar},
		"block_alias_context": nil,
	} {
		t.Run(name, func(t *testing.T) {
			src, err := os.ReadFile("../ir/testdata/input/success/array_" + name + ".tup")
			if err != nil {
				t.Fatal(err)
			}
			g, err := Load(fixture(t, map[string]string{"app.tup": string(src)}))
			if err != nil {
				t.Fatal(err)
			}
			p, d, err := g.Check()
			if err != nil || len(d.Diagnostics) != 0 || !p.Valid() {
				t.Fatal(err, d.Formatted)
			}
			for _, fn := range p.Functions {
				decl, _ := p.Declarations.Find(fn.Declaration)
				if decl.Name != "sample" {
					continue
				}
				plans, ok := p.PlanArrayLocals(fn.ID)
				if ok != (want != nil) || len(plans) != len(want) {
					t.Fatal(ok, plans)
				}
				for i, a := range plans {
					if a.Build != want[i] || a.Owner != fn.ID || !a.Local || !a.ValidFor(p) || i > 0 && plans[i-1].Site.End > a.Site.Start {
						t.Fatal(a)
					}
					forged := a
					forged.Local = false
					if forged.ValidFor(p) {
						t.Fatal("local treated as direct return")
					}
				}
				switch name {
				case "storage_snapshot":
					if len(fn.ArrayTransfers) != 2 || fn.ReturnedArray != plans[0].Site.Start {
						t.Fatal(fn.ArrayTransfers, fn.ReturnedArray)
					}
					for i, e := range fn.ArrayTransfers {
						if e.Source != plans[i].Site.Start {
							t.Fatal(e)
						}
					}
					b, ok := plans[0].Bind(p, 12, 7)
					if !ok || b.Evaluations() != 7 {
						t.Fatal(b)
					}
					exit, ok := b.Exit(3, false)
					if !ok || exit.Drop != 3 {
						t.Fatal(exit)
					}
					fn.ArrayTransfers[1].Source = 0
					if bad, ok := p.PlanArrayLocals(fn.ID); ok || len(bad) != 0 || plans[0].ValidFor(p) {
						t.Fatal("partial plan after invalid transfer")
					}
				case "capture_template":
					l := fn.ArrayLocals[0]
					if plans[0].Site != l.TemplateUse || l.TemplateUse == l.Init.Origin.Primary {
						t.Fatal(l)
					}
					bad := plans[0]
					bad.Site = l.Init.Origin.Primary
					if bad.ValidFor(p) {
						t.Fatal("materialized at template definition")
					}
				case "call_mut_restore":
					if len(fn.ArrayLocals) != 2 || !fn.ArrayLocals[0].Producer.Valid() || fn.ReturnedArray != fn.ArrayLocals[0].CallSite.Start {
						t.Fatal(fn.ArrayLocals)
					}
				case "call_mut_order":
					if len(fn.ArrayLocals) != 2 || plans[0].Site != fn.ArrayLocals[1].Init.Origin.Primary {
						t.Fatal(plans)
					}
				}
				return
			}
			t.Fatal("missing sample")
		})
	}
}
func TestArrayGuardStorage(t *testing.T) {
	src, err := os.ReadFile("../ir/testdata/input/success/array_storage_guard.tup")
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
		if len(fn.ArrayGuards) == 0 {
			continue
		}
		if len(fn.ArrayGuards) != 2 || len(fn.ArrayLocals) != 3 {
			t.Fatal(fn.ArrayGuards)
		}
		first, next := fn.ArrayGuards[0], fn.ArrayGuards[1]
		if len(first.Blocks) != 2 || len(next.Blocks) != 1 {
			t.Fatal(first, next)
		}
		for _, tc := range []struct {
			guard   ir.ArrayGuard
			entered int
			indices []int
		}{
			{first, 0, nil}, {first, 1, []int{0}}, {first, 2, []int{0, 1}}, {next, 0, nil}, {next, 1, []int{2}},
		} {
			plans, ok := p.PlanArrayGuard(fn.ID, tc.guard.Site, tc.entered)
			if !ok || len(plans) != len(tc.indices) {
				t.Fatal(tc.entered, plans)
			}
			for j, index := range tc.indices {
				a := plans[j]
				if !a.ValidFor(p) || a.Guard != tc.guard.Site || a.Block != tc.guard.Blocks[j].Site || a.Site != fn.ArrayLocals[index].Init.Origin.Primary {
					t.Fatal(a)
				}
				if index == 0 {
					if a.Site.Start != first.Local || a.Build != ir.ArrayGenerate {
						t.Fatal(a)
					}
					b, ok := a.Bind(p, 8, 5)
					if !ok || b.Evaluations() != 5 {
						t.Fatal(b)
					}
					exit, ok := b.Exit(2, false)
					if !ok || exit.Drop != 2 || exit.Publish {
						t.Fatal(exit)
					}
				} else if a.Build != ir.ArrayStores {
					t.Fatal(a)
				}
				bad := a
				bad.Block.Start++
				if bad.ValidFor(p) {
					t.Fatal("changed stage")
				}
				bad = a
				bad.Guard = ir.Span{}
				if bad.ValidFor(p) {
					t.Fatal("unguarded plan")
				}
			}
		}
		for _, k := range []int{-1, 3} {
			if _, ok := p.PlanArrayGuard(fn.ID, first.Site, k); ok {
				t.Fatal(k)
			}
		}
		if _, ok := p.PlanArrayGuard(fn.ID, first.Blocks[1].Site, 1); ok {
			t.Fatal("inner stage accepted as independent guard")
		}
		first.Blocks[1].Bindings[0].Source = first.Blocks[0].Bindings[0].Source
		if bad, ok := p.PlanArrayGuard(fn.ID, first.Site, 2); ok || len(bad) != 0 {
			t.Fatal("orphaned initializer", bad)
		}
		return
	}
	t.Fatal("missing guarded sample")
}
