package compiler

import (
	"os"
	"testing"
)

func TestArrayConstructorOperands(t *testing.T) {
	for _, name := range []string{"repeat", "template", "local_wrong"} {
		t.Run(name, func(t *testing.T) {
			kind := "success"
			if name == "local_wrong" {
				kind = "error"
			}
			data, err := os.ReadFile("../ir/testdata/input/" + kind + "/array_ctor_" + name + ".tup")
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
				if len(d.Diagnostics) != 1 || d.Diagnostics[0].Code != "TUPLE_CONSTRUCTOR_ARGUMENTS" || len(p.Calls) != 0 {
					t.Fatal(d.Formatted, p.Calls)
				}
				for _, f := range p.Functions {
					if len(f.ArrayLocals) != 0 {
						t.Fatal("rejected constructor published its operand")
					}
				}
				return
			}
			if len(d.Diagnostics) != 0 || len(p.Calls) != 2 {
				t.Fatal(d.Formatted, p.Calls)
			}
			a, b := p.Calls[0], p.Calls[1]
			left, right := p.FindCallCandidates(a), p.FindCallCandidates(b)
			if len(left) != 1 || len(right) != 1 || len(a.Arguments) != 1 || len(b.Arguments) != 1 {
				t.Fatal(left, right)
			}
			x, y := a.Arguments[0].Array, b.Arguments[0].Array
			if x == nil || y == nil || x.Owner != y.Owner {
				t.Fatal(x, y)
			}
			if name == "template" {
				if left[0] == right[0] || x.Init == nil || y.Init == nil || x.Init.Origin.Primary != y.Init.Origin.Primary || x.Init.Elements[0].Type == y.Init.Elements[0].Type {
					t.Fatal("expected two adaptations of one template")
				}
				return
			}
			fn, ok := p.Functions.Find(x.Owner)
			if !ok || len(fn.ArrayLocals) != 1 || left[0] != right[0] || x.Local == 0 || x.Local != y.Local {
				t.Fatal("constructor spellings did not share the callee and computed value")
			}
			y.Local++
			if p.Valid() {
				t.Fatal("accepted dangling constructor operand")
			}
			y.Local--
			if !p.Valid() {
				t.Fatal("failed to restore constructor operand")
			}
		})
	}
}
