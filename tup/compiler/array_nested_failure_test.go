package compiler

import (
	"os"
	"slices"
	"testing"

	"github.com/rowland/tuppence/tup/ir"
)

func TestArrayNestedFailure(t *testing.T) {
	src, err := os.ReadFile("../ir/testdata/input/success/array_storage_nested.tup")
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
	seen := map[string]bool{}
	for _, fn := range p.Functions {
		decl, _ := p.Declarations.Find(fn.Declaration)
		var a ir.ArrayStoragePlan
		var root *ir.ArrayInit
		var release []ir.Span
		var ok bool
		switch decl.Name {
		case "sample", "repeated":
			a, ok = p.PlanArrayReturn(fn.ID)
			root = fn.BodyArray
		case "guarded", "direct":
			plan, found := p.PlanArrayExit(fn.ID, []int{1})
			if !found {
				t.Fatal(decl.Name)
			}
			prods := plan.Steps[0].Producers
			a = prods[len(prods)-1].Build
			ok = a.ValidFor(p)
			if a.Local {
				root = &fn.ArrayLocals[1].Init
			} else {
				root = fn.ArrayGuards[0].Init
			}
		default:
			continue
		}
		if !ok || root == nil {
			t.Fatal(decl.Name, a)
		}
		if decl.Name == "sample" || decl.Name == "guarded" {
			release = []ir.Span{fn.ArrayLocals[0].Init.Origin.Primary}
		}
		seen[decl.Name] = true
		t.Run(decl.Name, func(t *testing.T) {
			reject := func(path []int, done uint64) {
				t.Helper()
				bad, ok := a.PlanNestedFailure(p, path, done)
				if ok || bad.Owner.Valid() || len(bad.Inner) != 0 || bad.Partial.Discard || len(bad.Release) != 0 {
					t.Fatal(path, done, bad)
				}
			}
			reject(nil, 0)
			reject([]int{-1}, 0)
			reject([]int{len(root.Elements)}, 0)
			reject([]int{0, -1}, 0)
			reject([]int{0, 0, 0}, 0)
			if decl.Name == "repeated" {
				if !root.Fill || root.Length != 4 {
					t.Fatal(root)
				}
				reject([]int{1}, 0) // Four stores, but only one evaluation.
			}
			var visit func(*ir.ArrayInit, []int, []ir.ArrayElement)
			visit = func(parent *ir.ArrayInit, prefix []int, ancestors []ir.ArrayElement) {
				for i, e := range parent.Elements {
					path := append(slices.Clone(prefix), i)
					if e.Nested == nil {
						reject(path, 0)
						continue
					}
					chain := append(slices.Clone(ancestors), e)
					for done := uint64(0); done <= e.Nested.Length; done++ {
						f, ok := a.PlanNestedFailure(p, path, done)
						if !ok || f.Owner != fn.ID || f.Site != a.Site || len(f.Inner) != len(path) || !slices.Equal(f.Release, release) || f.Partial != (ir.ArrayBuildExit{Discard: true, Drop: uint64(path[0])}) {
							t.Fatal(path, done, f)
						}
						for j, frame := range f.Inner {
							k := len(path) - 1 - j
							drop := done
							if k+1 < len(path) {
								drop = uint64(path[k+1])
							}
							if frame.Site != chain[k].Origin.Primary || frame.Array != chain[k].Type || frame.Partial != (ir.ArrayBuildExit{Discard: true, Drop: drop}) {
								t.Fatal(path, j, frame)
							}
						}
					}
					reject(path, e.Nested.Length+1)
					visit(e.Nested, path, chain)
				}
			}
			visit(root, nil, nil)
			a.Site.Start++
			reject([]int{0}, 0)
		})
	}
	for _, name := range []string{"sample", "guarded", "direct", "repeated"} {
		if !seen[name] {
			t.Fatal("missing", name)
		}
	}
}
