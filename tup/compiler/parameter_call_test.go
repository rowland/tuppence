package compiler

import (
	"os"
	"testing"
)

func TestParameterCallPlans(t *testing.T) {
	for _, name := range []string{"apply", "export", "compose", "labels", "literal", "shadow", "narrow", "reference"} {
		t.Run(name, func(t *testing.T) {
			kind := "success"
			if name == "narrow" || name == "reference" {
				kind = "error"
			}
			data, err := os.ReadFile("../ir/testdata/input/" + kind + "/callable_param_" + name + ".tup")
			if err != nil {
				t.Fatal(err)
			}
			graph, err := Load(fixture(t, map[string]string{"app.tup": string(data)}))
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
				for _, fn := range p.Functions {
					if fn.Storage.Valid() {
						t.Fatal("rejected call published a literal provider")
					}
				}
				for _, c := range p.Calls {
					if c.Indirect == nil {
						t.Fatal("rejected consumer retained", c)
					}
				}
				return
			}
			if len(d.Diagnostics) != 0 || len(p.Calls) == 0 {
				t.Fatal(d.Formatted)
			}
			// double's x * 2 contributes a direct mul before compose.
			c := p.Calls[0]
			if name == "compose" {
				if len(p.Calls) != 4 || c.Name != "mul" {
					t.Fatal(p.Calls)
				}
				c = p.Calls[1]
			}
			v := c.Indirect
			plan, ok := p.ResolveParameterCall(c)
			if !ok || v == nil || plan.Function.Valid() || len(plan.Arguments) != len(c.Arguments) || len(p.FindCallCandidates(c)) != 0 {
				t.Fatal(c, plan)
			}
			if _, ok := p.ResolveCallPlan(c, v.Owner); ok {
				t.Fatal("parameter treated as direct declaration")
			}
			switch name {
			case "labels":
				if len(plan.Arguments) != 2 || plan.Arguments[0].Parameter != 1 || plan.Arguments[1].Parameter != 0 {
					t.Fatal(plan)
				}
			case "literal":
				if !plan.Arguments[0].Constructor.Valid() {
					t.Fatal(plan)
				}
			case "compose":
				if p.Calls[2].Arguments[0].FromCall != c.ID || p.Calls[2].Indirect.Position != 0 || v.Position != 1 {
					t.Fatal(p.Calls)
				}
			case "apply", "export":
				if len(p.Calls) != 3 || p.Calls[1].Name != "mul" {
					t.Fatal(p.Calls)
				}
				outer := p.Calls[2]
				direct, ok := p.ResolveCallPlan(outer, v.Owner)
				if !ok || len(direct.Arguments) != 2 || v.Position != 1 {
					t.Fatal(direct)
				}
				ref, literal := 1, 0
				if name == "export" {
					ref, literal = 0, 1
				}
				a := direct.Arguments[ref]
				cb := a.Source.Callback
				if a.Parameter != v.Position || a.Source.Type != v.Type || cb == nil || cb.Name != "double" || !cb.Function.Valid() || !direct.Arguments[literal].Constructor.Valid() {
					t.Fatal(direct)
				}
				saved := cb.Function
				cb.Function = v.Owner
				if p.Valid() {
					t.Fatal("wrong reference")
				}
				cb.Function = saved
			}
			saved := *v
			v.Position++
			if p.Valid() {
				t.Fatal("wrong slot")
			}
			*v = saved
			v.Result = v.Type
			if p.Valid() {
				t.Fatal("wrong result")
			}
			*v = saved
			v.Owner = 0
			if p.Valid() {
				t.Fatal("missing owner")
			}
			*v = saved
			if !p.Valid() {
				t.Fatal("restore failed")
			}
		})
	}
}
