package compiler

import (
	"fmt"
	"reflect"
	"slices"
	"testing"

	"github.com/rowland/tuppence/tup/ir"
)

func TestModuleInventory(t *testing.T) {
	for _, m := range []int{1, 8, 32, 64, 128, 256} {
		t.Run(fmt.Sprint(m), func(t *testing.T) {
			g := scaleLoad(t, inventoryTarget(t, m, 256, 256, 1, false))
			inventoryVerify(t, scaleCheck(t, g), m, 256, 256, 1)
		})
	}
}

func TestModuleGraphs(t *testing.T) {
	for _, tc := range []struct {
		name          string
		core, diamond bool
	}{{"chain", false, false}, {"diamond", false, true}, {"embedded", true, true}} {
		t.Run(tc.name, func(t *testing.T) {
			files := map[string]string{
				"leaf-a.tup": "Word: type(internal.I64)",
				"leaf-b.tup": "keep: fn(x: Word) Word { x }",
				"left.tup": `src = import("leaf")
(Word) = import("leaf")
qualified: fn(x: Word) Word { src.keep(x) }`,
				"app.tup": `a = import("left")`,
			}
			if tc.diamond {
				files["app.tup"] += `
b = import("right")
unused = import("empty")`
				files["empty.tup"] = ""
				files["right.tup"] = `(Word) = import("leaf")
(selected: keep) = import("leaf")
selective: fn(x: Word) Word { selected(x) }`
			}
			target := fixture(t, files)
			if tc.core {
				target.PrologPaths = []string{DefaultProlog}
				target.PrologExclusions = []string{DefaultProlog}
			}
			g := scaleLoad(t, target)
			p := scaleCheck(t, g)
			if !p.Valid() {
				t.Fatal("invalid graph")
			}
			if tc.diamond != slices.ContainsFunc(p.Modules, func(m ir.Module) bool { return m.Name == "empty" }) {
				t.Fatal("unexpected empty provider inventory")
			}
			if tc.core && (!p.Prolog.Enabled || len(p.Prolog.Modules) != 1 || p.Modules.ResolutionPath(p.Prolog.Modules[0]) != DefaultProlog) {
				t.Fatal("missing embedded prolog", p.Prolog)
			}
			var id ir.FunctionID
			for _, f := range p.Functions {
				d, _ := p.Declarations.Find(f.Declaration)
				s, _ := p.Scopes.Find(d.Scope)
				m, _ := p.Modules.Find(s.Module)
				if d.Name == "keep" && m.Name == "leaf" {
					id = f.ID
					typ, _ := p.Types.Find(f.Result)
					if len(m.Files) != 2 || typ.HomeModule != m.ID || d.Origin.Primary.File != m.Files[1] || len(f.Parameters) != 1 || f.Parameters[0].Type != typ.ID {
						t.Fatal("wrong owner")
					}
				}
			}
			seen := map[string]int{}
			q := p.Query()
			for _, c := range p.Calls {
				s, _ := p.Scopes.Find(c.Scope)
				m, _ := p.Modules.Find(s.Module)
				if m.Name != "left" && m.Name != "right" {
					continue
				}
				ids := q.FindCallCandidates(c)
				if !id.Valid() || len(ids) != 1 || ids[0] != id {
					t.Fatal(c, ids, id)
				}
				seen[m.Name]++
			}
			if seen["left"] != 1 || tc.diamond && seen["right"] != 1 {
				t.Fatal(seen)
			}
		})
	}
}

func TestModuleFailureIsolation(t *testing.T) {
	target := fixture(t, map[string]string{"app.tup": `broken = import("bad")
good = import("other")
Alias = broken.Lost`, "bad.tup": `Lost: Missing`, "other.tup": `Word: type(internal.I64)
keep: fn(x: Word) Word { x }`})
	g := scaleLoad(t, target)
	p, report, err := g.Check()
	if err != nil || len(report.Diagnostics) != 2 || !p.Valid() {
		t.Fatal(err, report)
	}
	for i, name := range []string{"bad", "app"} {
		d := report.Diagnostics[i]
		file, ok := p.SourceFiles.Find(d.Origin.Primary.File)
		if !ok || d.Code != "TYPE_NOT_FOUND" || file.Module.ModuleName != name {
			t.Fatal(report.Formatted)
		}
	}
	again, second, err := g.Check()
	if err != nil || !reflect.DeepEqual(report, second) || !reflect.DeepEqual(p, again) {
		t.Fatal("unstable failure")
	}
	for _, f := range p.Functions {
		d, _ := p.Declarations.Find(f.Declaration)
		if d.Name == "keep" {
			s, _ := p.Scopes.Find(d.Scope)
			m, _ := p.Modules.Find(s.Module)
			typ, _ := p.Types.Find(f.Result)
			if m.Name != "other" || typ.HomeModule != m.ID || typ.Name != "Word" || len(f.Parameters) != 1 || f.Parameters[0].Type != typ.ID {
				t.Fatal("wrong surviving signature", f)
			}
			return
		}
	}
	t.Fatal("lost independent provider")
}
