package compiler

import (
	"os"
	"testing"
)

func TestClosureSpecializations(t *testing.T) {
	for _, name := range []string{"equivalent", "pair", "multi", "rename", "ambiguous", "missing_operator"} {
		t.Run(name, func(t *testing.T) {
			kind := "success"
			if name == "ambiguous" || name == "missing_operator" {
				kind = "error"
			}
			src, err := os.ReadFile("../ir/testdata/input/" + kind + "/closure_" + name + ".tup")
			if err != nil {
				t.Fatal(err)
			}
			graph, err := Load(fixture(t, map[string]string{"app.tup": string(src)}))
			if err != nil {
				t.Fatal(err)
			}
			p, d, err := graph.Check()
			if err != nil || !p.Valid() {
				t.Fatal(err, d.Formatted)
			}
			if kind == "error" {
				if len(d.Diagnostics) != 1 {
					t.Fatal(d.Formatted)
				}
				for _, c := range p.Calls {
					if c.Indirect == nil {
						t.Fatal("rejected closure published a call", c)
					}
				}
				for _, f := range p.Functions {
					if f.Storage.Valid() {
						t.Fatal("leaked literal provider")
					}
				}
				return
			}
			if len(d.Diagnostics) != 0 || len(p.Calls) < 2 {
				t.Fatal(d.Formatted, p.Calls)
			}
			count := 0
			for _, call := range p.Calls {
				if call.Indirect != nil {
					continue
				}
				ids := p.FindCallCandidates(call)
				if len(ids) != 1 {
					t.Fatal(ids)
				}
				plan, ok := p.ResolveCallPlan(call, ids[0])
				if !ok || len(plan.Arguments) == 0 {
					t.Fatal(plan)
				}
				cb := plan.Arguments[len(plan.Arguments)-1].Source.Callback
				if cb == nil || cb.Expression == nil {
					t.Fatal("missing specialization")
				}
				e := cb.Expression
				count++
				arity := 1
				if name == "multi" {
					arity = 2
				}
				if len(e.TypeArguments) != arity || len(e.Parameters) != arity || len(e.Body) != 3 {
					t.Fatal(e)
				}
				site := e.Site.Primary
				if e.Definition.Valid() {
					if name != "equivalent" || cb.Name != "double" || e.Owner != e.Definition {
						t.Fatal(cb)
					}
				} else if src[site.Start] != '{' || src[site.End-1] != '}' {
					t.Fatal("not a block span", site)
				}
				if name == "equivalent" {
					if len(p.Calls) != 4 || p.Calls[1].Arguments[1].Callback.Expression.Body[2].Callee != e.Body[2].Callee || !e.Body[2].Callee.Valid() || e.Body[2].Operator != "mul" || e.Body[1].Literal.Text != "2" {
						t.Fatal(e)
					}
				} else {
					if e.Body[1].InputMember != 2 {
						t.Fatal(e)
					}
					e.Body[1].InputMember = 3
					if p.Valid() {
						t.Fatal("accepted out-of-range member")
					}
					e.Body[1].InputMember = 2
				}
				e.Site.Primary.File = 0
				if p.Valid() {
					t.Fatal("missing definition site")
				}
				e.Site.Primary = site
				typ := e.TypeArguments[0]
				e.TypeArguments[0] = 0
				if p.Valid() {
					t.Fatal("accepted open specialization")
				}
				e.TypeArguments[0] = typ
				if !p.Valid() {
					t.Fatal("restore failed")
				}
			}
			if count != map[string]int{"equivalent": 3, "pair": 3, "multi": 2, "rename": 1}[name] {
				t.Fatal(count)
			}
		})
	}
}
