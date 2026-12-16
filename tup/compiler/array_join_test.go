package compiler

import (
	"os"
	"testing"

	"github.com/rowland/tuppence/tup/ir"
)

func TestArrayGuardJoins(t *testing.T) {
	for _, name := range []string{"default", "reverse", "shapes", "alias", "parameter", "local", "calls", "forward", "mixed", "same", "fallback", "order"} {
		t.Run(name, func(t *testing.T) {
			data, err := os.ReadFile("../ir/testdata/input/success/array_join_" + name + ".tup")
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
			var sample, reverse *ir.Function
			for i := range p.Functions {
				fn := &p.Functions[i]
				decl, _ := p.Declarations.Find(fn.Declaration)
				switch decl.Name {
				case "sample":
					sample = fn
				case "reverse":
					reverse = fn
				}
			}
			if sample == nil || sample.ResultPending || len(sample.ArrayGuards) == 0 {
				t.Fatal("missing inferred exits", sample)
			}
			result, _ := p.Types.Find(sample.Result)
			if name == "same" {
				if result.Kind != ir.TypeArray || sample.ArrayTail.Valid() {
					t.Fatal(result)
				}
				return
			}
			count := 2
			if name == "shapes" {
				count = 3
			}
			if result.Kind != ir.TypeUnion || len(result.Elements) != count || !sample.ArrayTail.Valid() {
				t.Fatal(result)
			}
			for _, id := range result.Elements {
				member, ok := p.Types.Find(id)
				if !ok || member.Kind != ir.TypeArray {
					t.Fatal("expected union of arrays", member)
				}
			}
			if name == "order" && (reverse == nil || reverse.Result != sample.Result) {
				t.Fatal("exit order changed union identity")
			}
			if name == "default" {
				guard, _ := p.Types.Find(sample.ArrayGuards[0].Type)
				elem, _ := p.Types.Find(guard.Element)
				if elem.Name != "Int" {
					t.Fatal("fallback retargeted literal", elem)
				}
			}
			a, b := result.Elements[0], result.Elements[1]
			result.Elements[0], result.Elements[1] = b, a
			if !p.Valid() {
				t.Fatal("variant order affected membership")
			}
			result.Elements[1] = b
			if p.Valid() {
				t.Fatal("accepted duplicated variant")
			}
			result.Elements[0], result.Elements[1] = a, b
			if name == "fallback" {
				sample.ArrayTailParameter = ""
				if p.Valid() {
					t.Fatal("accepted missing formal exit")
				}
				sample.ArrayTailParameter = "xs"
			}
			tail := sample.ArrayTail
			sample.ArrayTail = 0
			if p.Valid() {
				t.Fatal("accepted missing tail")
			}
			sample.ArrayTail = tail
			if !p.Valid() {
				t.Fatal("failed to restore joined result")
			}
		})
	}
}
