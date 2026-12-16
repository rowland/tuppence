package compiler

import (
	"os"
	"testing"
)

func TestArrayGuardBlocks(t *testing.T) {
	for _, name := range []string{"call_siblings", "siblings", "nested", "shadow", "alias_formal", "rollback"} {
		t.Run(name, func(t *testing.T) {
			kind := "success"
			if name == "rollback" {
				kind = "error"
			}
			data, err := os.ReadFile("../ir/testdata/input/" + kind + "/array_block_" + name + ".tup")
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
			if name == "rollback" {
				if len(d.Diagnostics) != 1 || d.Diagnostics[0].Code != "ARRAY_ELEMENT_TYPE" || len(p.Calls) != 0 {
					t.Fatal(d.Formatted, p.Calls)
				}
				for _, fn := range p.Functions {
					if len(fn.ArrayLocals) != 0 || len(fn.ArrayGuards) != 0 {
						t.Fatal("published failed guard")
					}
				}
				return
			}
			if len(d.Diagnostics) != 0 {
				t.Fatal(d.Formatted)
			}
			for i := range p.Functions {
				fn := &p.Functions[i]
				if len(fn.ArrayGuards) == 0 {
					continue
				}
				g := &fn.ArrayGuards[0]
				switch name {
				case "call_siblings":
					if len(p.Calls) != 2 || len(fn.ArrayGuards) != 2 || len(fn.ArrayLocals) != 4 {
						t.Fatal(p.Dump())
					}
					first, second := p.Calls[0].Arguments[0].Array, p.Calls[1].Arguments[0].Array
					if first == nil || second == nil || first.Local == 0 || first.Local == second.Local {
						t.Fatal("missing distinct producers")
					}
					saved := second.Local
					second.Local = first.Local
					if p.Valid() {
						t.Fatal("accepted operand from sibling guard")
					}
					second.Local = saved
				case "siblings":
					if len(fn.ArrayGuards) != 2 || g.Local == 0 {
						t.Fatal(p.Dump())
					}
					other := &fn.ArrayGuards[1]
					saved := other.Local
					other.Local = g.Local
					if p.Valid() {
						t.Fatal("accepted sibling return")
					}
					other.Local = saved
				case "nested":
					if len(g.Blocks) != 2 || len(g.Blocks[1].Bindings) != 2 || g.Local != g.Blocks[0].Bindings[0].RHS.Start {
						t.Fatal(g)
					}
					alias := &g.Blocks[1].Bindings[0]
					saved := alias.Source
					alias.Source = g.Blocks[1].Bindings[1].RHS
					if p.Valid() {
						t.Fatal("accepted alias of later value")
					}
					alias.Source = saved
				case "shadow":
					saved := fn.ReturnedArray
					fn.ReturnedArray = g.Local
					if p.Valid() {
						t.Fatal("accepted escaping binding")
					}
					fn.ReturnedArray = saved
				case "alias_formal":
					if g.Parameter != "xs" {
						t.Fatal(g)
					}
				}
				if !p.Valid() {
					t.Fatal("failed to restore guard")
				}
				return
			}
			t.Fatal("missing guard")
		})
	}
}
