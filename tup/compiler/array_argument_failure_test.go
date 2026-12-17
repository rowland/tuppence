package compiler

import (
	"os"
	"slices"
	"testing"

	"github.com/rowland/tuppence/tup/ir"
)

func TestArrayArgumentFailure(t *testing.T) {
	src, err := os.ReadFile("../ir/testdata/input/success/array_storage_arguments.tup")
	if err != nil {
		t.Fatal(err)
	}
	g, err := Load(fixture(t, map[string]string{"app.tup": string(src)}))
	if err != nil {
		t.Fatal(err)
	}
	p, d, err := g.Check()
	if err != nil || !p.Valid() || len(d.Diagnostics) != 0 {
		t.Fatal(err, d.Formatted)
	}
	seen := map[string]bool{}
	for _, call := range p.Calls {
		if call.Name != "combine" && call.Name != "consume" {
			continue
		}
		owner, _ := p.Functions.Find(call.Arguments[0].Array.Owner)
		decl, _ := p.Declarations.Find(owner.Declaration)
		seen[decl.Name] = true
		t.Run(decl.Name, func(t *testing.T) {
			check := func(i int, path []int, req int64, done, drop uint64, release ...int) ir.ArrayArgumentFailure {
				t.Helper()
				f, ok := p.PlanArrayArgumentFailure(call.ID, i, path, req, 4, done)
				if !ok || f.Call != call.ID || f.Argument != i || f.Partial != (ir.ArrayBuildExit{Discard: true, Drop: drop}) || !slices.Equal(f.Release, release) || len(f.Inner) != len(path) {
					t.Fatal(i, path, done, f)
				}
				return f
			}
			reject := func(i int, path []int, req int64, done uint64) {
				t.Helper()
				f, ok := p.PlanArrayArgumentFailure(call.ID, i, path, req, 4, done)
				if ok || f.Call.Valid() || f.Partial.Discard || len(f.Release)+len(f.Inner) != 0 {
					t.Fatal("accepted invalid failure", i, path, f)
				}
			}
			reject(-1, nil, 0, 0)
			reject(len(call.Arguments), nil, 0, 0)
			switch decl.Name {
			case "sample":
				// Written d,b,c,a,e: only d and the nested result c are temporaries.
				check(0, nil, 0, 1, 1)
				for _, i := range []int{1, 2, 3} {
					reject(i, nil, 0, 0)
				}
				for i := uint64(0); i <= 4; i++ {
					check(4, nil, 9, i, i, 2, 0)
				}
				check(4, nil, -1, 0, 0, 2, 0)
				reject(4, nil, -1, 1)
				reject(4, nil, 9, 5)
				local := call.Arguments[1].Array
				key := local.Local
				local.Local++
				reject(4, nil, 9, 0)
				local.Local = key
				child := call.Arguments[2].FromCall
				call.Arguments[2].FromCall = call.ID
				reject(4, nil, 9, 0)
				call.Arguments[2].FromCall = child
			case "repeated":
				if call.Arguments[0].Array.Init.Origin.Primary != call.Arguments[1].Array.Init.Origin.Primary {
					t.Fatal("expected one shared template")
				}
				check(1, nil, 0, 1, 1, 0)
				for n := uint64(0); n <= 2; n++ {
					f := check(2, []int{1}, 0, n, 1, 1, 0)
					if f.Inner[0].Partial != (ir.ArrayBuildExit{Discard: true, Drop: n}) {
						t.Fatal(f)
					}
				}
				reject(2, []int{2}, 0, 0)
				reject(2, []int{1}, 0, 3)
				reject(2, []int{1, 0}, 0, 0)
			case "fixed":
				check(0, nil, 0, 2, 2)
				reject(0, nil, 0, 3)
				reject(0, nil, 1, 0)
				check(1, nil, 0, 1, 1, 0)
				check(2, nil, 0, 1, 1, 1, 0)
			}
			if !p.Valid() {
				t.Fatal("snapshot changed")
			}
		})
	}
	for _, name := range []string{"sample", "repeated", "fixed"} {
		if !seen[name] {
			t.Fatal(name)
		}
	}
}
