package compiler

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/rowland/tuppence/tup/ir"
)

const extraSites = 8

type workload struct {
	name                                  string
	hidden, miss, grow, distinct, private bool
	depth, peers                          int
}

func (w workload) check(t *testing.T, n, uses int) ir.CheckCounts {
	t.Helper()
	dir := t.TempDir()
	target := ir.CompilationTarget{OS: "linux", Architecture: "amd64", PrimaryPath: filepath.Join(dir, "app"), ModuleRoots: ir.ModuleResolutionConfig{ProgramRoot: dir}}
	var src strings.Builder
	src.WriteString("Word = type(internal.I64)\n")
	// Keep signatures fixed even when the number of materialized owners changes.
	if w.distinct {
		for i := range extraSites {
			fmt.Fprintf(&src, "Extra%d = type(internal.I64)\n", i)
		}
	}
	if w.hidden {
		src.WriteString("container = fn(x: Word) Word {\n")
	}
	for i := range n {
		if w.hidden {
			fmt.Fprintf(&src, "other%d = fn(y: Word) Word {\ntake = fn(z: Word) Word { z }\ny\n}\n", i)
		} else if w.private {
			fmt.Fprintf(&src, "other%d = fn(y: Word) Word { y }\n", i)
		} else {
			fmt.Fprintf(&src, "other%d: fn(y: Word) Word { y }\n", i)
		}
	}
	if w.hidden {
		src.WriteString("x\n}\n")
	}
	for i := range w.peers {
		fmt.Fprintf(&src, "Alt%d = type(internal.I32)\ntake[Alt%d] = fx(a: Alt%d) Alt%d { a }\n", i, i, i, i)
	}
	if !w.miss && !w.grow {
		src.WriteString("take[Word] = fx(x: Word) Word { x }\n")
	}
	for i := range w.depth {
		fmt.Fprintf(&src, "outer%d = fn(y: Word) Word {\n", i)
	}
	// Keep the same eight signatures at both use counts. Return each
	// binding in its own body so consuming it adds no calls.
	fixtures := 0
	if w.grow {
		fixtures = extraSites
		for i := range extraSites {
			owner := "Word"
			if w.distinct {
				owner = fmt.Sprintf("Extra%d", i)
			}
			fmt.Fprintf(&src, "slot%d = fx(x: %s) %s {\n", i, owner, owner)
			if i < uses-1 {
				fmt.Fprintf(&src, "v%d = %s(1)\nv%d\n", i, owner, i)
			} else {
				src.WriteString("x\n")
			}
			src.WriteString("}\n")
		}
	}
	src.WriteString("run = fx(x: Word) Word {\n")
	if w.grow {
		src.WriteString("Word(1)\n")
	} else {
		src.WriteString(strings.Repeat("take(x)\n", uses))
	}
	src.WriteString("}\n" + strings.Repeat("y\n}\n", w.depth))
	if err := os.WriteFile(target.PrimaryPath+".tup", []byte(src.String()), 0600); err != nil {
		t.Fatal(err)
	}
	g := scaleLoad(t, target)
	ir.ResetCheckWork()
	p := scaleCheck(t, g)
	c := ir.Measured
	t.Logf("n=%d uses=%d %+v", n, uses, c)
	want := n + 1 + w.depth + w.peers
	if w.hidden {
		want += n + 1
	}
	if !w.miss {
		want++
	}
	if w.distinct {
		want += uses - 1
	}
	// Count the fixed fixture signatures in setup, not in the scan budgets.
	wantFunctions := want + fixtures
	if len(p.Functions) != wantFunctions || len(p.Calls) != uses || len(ir.Winners) != uses || !p.Valid() {
		t.Fatalf("functions=%d want=%d calls=%d resolved=%v", len(p.Functions), wantFunctions, len(p.Calls), ir.Winners)
	}
	var id ir.FunctionID
	owners := map[string]ir.FunctionID{}
	hidden := 0
	for _, fn := range p.Functions {
		d, _ := p.Declarations.Find(fn.Declaration)
		if (d.Name == "run" || strings.HasPrefix(d.Name, "slot")) && w.grow && (fn.StraightLine == nil || fn.StraightLine.Unsupported.Valid()) {
			t.Fatal("unsupported constructor fixture", d.Name, fn.StraightLine)
		}
		if d.Name == "take" {
			s, _ := p.Scopes.Find(d.Scope)
			if !s.Initial {
				hidden++
				continue
			}
			if fn.Parameters[0].Type == p.Calls[0].Arguments[0].Type {
				id = fn.ID
			}
		}
		if w.grow && fn.Storage.Valid() && d.Name == "new" {
			owner, _ := p.Declarations.Find(d.OwnerType)
			owners[owner.Name] = fn.ID
			id = owners["Word"]
		}
	}
	if w.hidden && hidden != n || id.Valid() == w.miss {
		t.Fatal("target", id, "hidden", hidden)
	}
	for i, call := range p.Calls {
		ids := ir.Winners[i]
		if w.grow {
			name := "Word"
			if w.distinct && i < uses-1 {
				name = fmt.Sprintf("Extra%d", i)
			}
			id = owners[name]
			if !id.Valid() || call.Name != "new" || call.Qualifier != name {
				t.Fatal("wrong owner", i, name, call)
			}
		}
		if len(call.Arguments) != 1 || (!w.grow && (call.Name != "take" || !call.Arguments[0].Type.Valid())) || (w.miss && len(ids) != 0) || (!w.miss && (len(ids) != 1 || ids[0] != id)) {
			t.Fatalf("site %d: %+v -> %v want %v", i, call, ids, id)
		}
	}
	// Private declarations also exercise the tuple reconciliation fallback.
	// Charge inventory work even if adding uses leaves it unchanged.
	if c.TupleComparisons > 8*want+64 {
		t.Errorf("tuple discovery rescanned declarations: %d comparisons for %d functions", c.TupleComparisons, want)
	}
	// Check the entire compilation, including the passes before call discovery.
	// Allow fixed setup and linear work for the fixture's types and signatures.
	if c.Comparisons > 64*want+1024 {
		t.Errorf("declaration comparisons grew beyond budget: %d for %d functions", c.Comparisons, want)
	}
	if c.Rows > 128*want+1024 {
		t.Errorf("identity scans grew beyond budget: %d rows for %d functions", c.Rows, want)
	}
	// Validate the base and nominal union, then build one nonempty body view.
	if c.Builds != 3 || c.Nonempty != 1 || c.Setup != wantFunctions-c.Installs || c.Queries < uses || c.Scan != 0 || c.Linear != 0 {
		t.Errorf("unexpected checker work: %+v", c)
	}
	if w.grow {
		if c.Installs != len(owners) || c.Delta != c.Installs || c.Owned < uses {
			t.Error("constructor work", c)
		}
	} else if !w.miss && c.Direct < uses*(1+w.peers) {
		t.Error("missing direct work", c)
	}
	// Prove the raw path still trips the counter, outside the measured Check.
	if !w.grow && uses == 1 {
		ir.ResetCheckWork()
		p.FindCallCandidates(p.Calls[0])
		if ir.Measured.Scan != len(p.Functions) || ir.Measured.Comparisons < len(p.Declarations) {
			t.Fatal("missing raw control", ir.Measured)
		}
	}
	return c
}

func TestProductionCheckWork(t *testing.T) {
	for _, w := range []workload{
		{name: "hit"}, {name: "private", private: true}, {name: "miss", miss: true},
		{name: "hidden", hidden: true}, {name: "hiddenMiss", hidden: true, miss: true},
		{name: "growth", grow: true}, {name: "distinct", grow: true, distinct: true},
		{name: "depth", depth: 3}, {name: "peers", peers: 3},
	} {
		t.Run(w.name, func(t *testing.T) {
			var base, single ir.CheckCounts
			for _, n := range []int{0, 64, 256, 1024, 2048} {
				a := w.check(t, n, 1)
				if t.Failed() {
					t.FailNow()
				}
				b := w.check(t, n, 1+extraSites)
				slope := ir.CheckCounts{Queries: b.Queries - a.Queries, Direct: b.Direct - a.Direct, Owned: b.Owned - a.Owned, Parents: b.Parents - a.Parents, Comparisons: b.Comparisons - a.Comparisons, Rows: b.Rows - a.Rows, Delta: b.Delta - a.Delta}
				if n == 0 {
					base = slope
					single = a
				} else if a.Queries != single.Queries || a.Direct != single.Direct || a.Owned != single.Owned || a.Parents != single.Parents {
					t.Errorf("n=%d single-site discovery grew: %+v vs %+v", n, a, single)
				} else if slope != base {
					t.Errorf("n=%d extra work for eight uses %+v, want %+v", n, slope, base)
				}
			}
		})
	}
}
