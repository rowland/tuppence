package compiler

import (
	"os"
	"testing"
)

func TestRestExpressionEvidence(t *testing.T) {
	for _, name := range []string{"mixed", "result"} {
		t.Run(name, func(t *testing.T) {
			kind := "success"
			if name == "result" {
				kind = "error"
			}
			data, err := os.ReadFile("../ir/testdata/input/" + kind + "/rest_expr_" + name + ".tup")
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
				if len(d.Diagnostics) != 1 || d.Diagnostics[0].Code != "REST_BLOCK_EXPRESSION" || len(p.Calls) != 0 {
					t.Fatal(d.Formatted, p.Calls)
				}
				for _, fn := range p.Functions {
					if fn.Storage.Valid() {
						t.Fatal("rejected expression published a literal provider")
					}
				}
				return
			}
			if len(d.Diagnostics) != 0 || len(p.Calls) != 1 {
				t.Fatal(d.Formatted, p.Calls)
			}
			call := p.Calls[0]
			ids := p.FindCallCandidates(call)
			if len(ids) != 1 {
				t.Fatal(ids)
			}
			plan, ok := p.ResolveCallPlan(call, ids[0])
			if !ok || plan.Rest == nil || plan.Rest.Count != 2 || len(plan.Arguments) != 3 {
				t.Fatal(plan)
			}
			cb := plan.Arguments[2].Source.Callback
			if cb == nil || cb.Expression == nil {
				t.Fatal("missing callback plan")
			}
			e := cb.Expression
			b := e.Body
			if len(b) != 5 || b[0].Parameter != "x" || b[1].Literal == nil || b[1].Literal.Text != "2" || b[2].Operator != "mul" || b[3].Parameter != "bias" || b[4].Operator != "add" {
				t.Fatal(b)
			}
			owner := e.Owner
			e.Owner = ids[0]
			if p.Valid() {
				t.Fatal("wrong enclosing function")
			}
			e.Owner = owner
			mul := b[2].Callee
			b[2].Callee = b[4].Callee
			if p.Valid() {
				t.Fatal("wrong operator provider")
			}
			b[2].Callee = mul
			b[3].Parameter = "missing"
			if p.Valid() {
				t.Fatal("unbound capture")
			}
			b[3].Parameter = "bias"
			ctor := b[1].Literal.Constructor
			b[1].Literal.Constructor = 0
			if p.Valid() {
				t.Fatal("lost constructor")
			}
			b[1].Literal.Constructor = ctor
			e.Body = b[:4]
			if p.Valid() {
				t.Fatal("unconsumed operand")
			}
			e.Body = b
			if !p.Valid() {
				t.Fatal("failed to restore expression")
			}
		})
	}
}
