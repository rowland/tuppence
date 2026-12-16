package compiler

import (
	"os"
	"testing"
)

func TestArrayGuardConditions(t *testing.T) {
	data, err := os.ReadFile("../ir/testdata/input/success/array_condition_nested.tup")
	if err != nil {
		t.Fatal(err)
	}
	graph, err := Load(fixture(t, map[string]string{"app.tup": string(data)}))
	if err != nil {
		t.Fatal(err)
	}
	p, d, err := graph.Check()
	if err != nil || len(d.Diagnostics) != 0 || !p.Valid() {
		t.Fatal(err, d.Formatted)
	}
	for _, fn := range p.Functions {
		if len(fn.ArrayGuards) != 1 {
			continue
		}
		root := &fn.ArrayGuards[0].Condition
		if got := root.String(); got != "((a || b) && !c)" {
			t.Fatal(got)
		}
		left, right := &root.Operands[0], &root.Operands[1]
		saved := *left
		left.Operands = left.Operands[:1]
		if p.Valid() {
			t.Fatal("accepted single-operand OR")
		}
		*left = saved
		saved = *right
		right.Operands = left.Operands
		if p.Valid() {
			t.Fatal("accepted two-operand negation")
		}
		*right = saved
		right.Operands[0].Op = "absent"
		if p.Valid() {
			t.Fatal("accepted unknown nested formal")
		}
		right.Operands[0].Op = "c"
		if !p.Valid() {
			t.Fatal("restoring the guard did not restore validity")
		}
		return
	}
	t.Fatal("missing guarded exit")
}

func TestArrayGuardReturns(t *testing.T) {
	for _, name := range []string{"empty", "fixed", "multiple", "computed", "snapshot", "call", "call_local", "template", "inferred", "generator", "parameter", "forward"} {
		t.Run(name, func(t *testing.T) {
			data, err := os.ReadFile("../ir/testdata/input/success/array_guard_" + name + ".tup")
			if err != nil {
				t.Fatal(err)
			}
			graph, err := Load(fixture(t, map[string]string{"app.tup": string(data)}))
			if err != nil {
				t.Fatal(err)
			}
			p, d, err := graph.Check()
			if err != nil || len(d.Diagnostics) != 0 || !p.Valid() {
				t.Fatal(err, d.Formatted)
			}
			for i := range p.Functions {
				fn := &p.Functions[i]
				decl, _ := p.Declarations.Find(fn.Declaration)
				if decl.Name != "sample" {
					continue
				}
				want := 1
				if name == "multiple" {
					want = 2
				}
				if len(fn.ArrayGuards) != want {
					t.Fatal(fn.ArrayGuards)
				}
				g := &fn.ArrayGuards[0]
				saved := *g
				g.Condition.Op = "absent"
				if p.Valid() {
					t.Fatal("accepted unknown condition")
				}
				*g = saved
				g.Parameter = g.Condition.Op
				if p.Valid() {
					t.Fatal("accepted a scalar or competing guard value")
				}
				*g = saved
				switch name {
				case "snapshot":
					if g.Local == 0 || g.Local >= fn.ReturnedArray {
						t.Fatal(g)
					}
					g.Local = fn.ReturnedArray
				case "multiple":
					*g = fn.ArrayGuards[1]
				case "call":
					if len(p.Calls) != 3 || g.Call != p.Calls[1].ID || fn.ArrayReturn == nil || fn.ArrayReturn.Call != p.Calls[2].ID {
						t.Fatal(g)
					}
					g.Call = p.Calls[0].ID
					g.Value = p.Calls[0].Origin.Primary
				case "computed", "call_local":
					if len(fn.ArrayLocals) != 1 || g.Local == 0 {
						t.Fatal(fn)
					}
					g.Local = 0
				case "parameter":
					if g.Parameter != "xs" {
						t.Fatal(g)
					}
					g.Parameter = ""
				default:
					g.Type = 0
				}
				if p.Valid() {
					t.Fatal("accepted corrupt guarded return")
				}
				*g = saved
				if !p.Valid() {
					t.Fatal("unable to restore guard")
				}
				return
			}
			t.Fatal("missing sample")
		})
	}
}
