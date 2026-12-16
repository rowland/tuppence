package compiler

import (
	"os"
	"testing"

	"github.com/rowland/tuppence/tup/ir"
)

func TestDeclaredArrayResults(t *testing.T) {
	for name, element := range map[string]string{
		"default": "Int", "reverse": "Int", "range": "Medium", "typed": "Small", "computed": "Small", "template": "Medium", "parameter": "Small", "call": "Small", "alias": "Small", "local": "Small", "subset": "Small", "guard": "Small", "generator": "Small", "empty": "Small", "subset_call": "",
	} {
		t.Run(name, func(t *testing.T) {
			data, err := os.ReadFile("../ir/testdata/input/success/array_declared_" + name + ".tup")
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
			var fn *ir.Function
			for i := range p.Functions {
				f := &p.Functions[i]
				decl, _ := p.Declarations.Find(f.Declaration)
				if decl.Name == "sample" {
					fn = f
				}
				if (name == "default" || name == "reverse" || name == "range") && f.Storage.Valid() {
					out, _ := p.Types.Find(f.Result)
					if out.Name != element {
						t.Fatal("losing constructor leaked", out)
					}
				}
			}
			if fn == nil || !fn.DeclaredArrayUnion || !fn.ArrayTail.Valid() {
				t.Fatal(fn)
			}
			result, _ := p.Types.Find(fn.Result)
			tail, _ := p.Types.Find(fn.ArrayTail)
			if result.Kind != ir.TypeUnion || len(result.Elements) < 2 {
				t.Fatal("lost declaration", result)
			}
			if name == "subset_call" {
				if tail.Kind != ir.TypeUnion || len(tail.Elements) != 2 || len(result.Elements) != 3 {
					t.Fatal(result, tail)
				}
			} else if elem, ok := p.Types.Find(tail.Element); !ok || elem.Name != element {
				t.Fatal(tail, elem)
			}
			if name == "guard" {
				if len(fn.ArrayGuards) != 1 || fn.ArrayGuards[0].Type == fn.ArrayTail {
					t.Fatal(fn)
				}
				old := fn.ArrayGuards[0].Type
				fn.ArrayGuards[0].Type = fn.ArrayTail
				if p.Valid() {
					t.Fatal("accepted wrong guard length")
				}
				fn.ArrayGuards[0].Type = old
			}
			fn.ArrayTail = 0
			if p.Valid() {
				t.Fatal("accepted missing exit type")
			}
			fn.ArrayTail = tail.ID
			if !p.Valid() {
				t.Fatal("failed to restore declared result")
			}
		})
	}
}
