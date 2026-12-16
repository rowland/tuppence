package compiler

import (
	"os"
	"testing"

	"github.com/rowland/tuppence/tup/ir"
)

func TestGenericArrayArguments(t *testing.T) {
	for _, name := range []string{"dynamic", "fixed", "local", "contract", "computed", "alias", "provider"} {
		t.Run(name, func(t *testing.T) {
			data, err := os.ReadFile("../ir/testdata/input/success/array_generic_" + name + ".tup")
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
			var elements []ir.TypeID
			for _, call := range p.Calls {
				if call.Name != "keep" {
					continue
				}
				got := p.FindCallCandidatesWithResolution(call)
				if len(got.Functions) != 1 || len(got.GenericBindings) != 1 || got.GenericBindings[0].Deferred {
					t.Fatal("unresolved array element", got)
				}
				id := got.Functions[0]
				actual, ok := p.Types.Find(call.Arguments[0].Type)
				bound, matched := p.BindGenericCallArguments(call, id)
				if !ok || !matched || bound.Deferred || len(bound.TypeArguments) != 1 || bound.TypeArguments[0] != actual.Element || got.GenericBindings[0].TypeArguments[0] != actual.Element {
					t.Fatal(bound, actual)
				}
				elements = append(elements, actual.Element)
				plan, ok := p.ResolveCallPlan(call, id)
				if !ok || plan.Arguments[0].Adaptation != ir.AdaptExact {
					t.Fatal("not an exact array argument", plan)
				}
				if name == "contract" && len(got.OperationEvidence) != 1 {
					t.Fatal("missing element contract evidence", got)
				}
				if name == "local" && (call.Arguments[0].Array == nil || call.Arguments[0].Array.Local == 0) {
					t.Fatal("missing local reference")
				}
			}
			if len(elements) == 0 || name == "dynamic" && (len(elements) != 2 || elements[0] == elements[1]) {
				t.Fatal(elements)
			}
		})
	}
}
func TestGenericArrayLiteralResults(t *testing.T) {
	for _, name := range []string{"nested", "explicit", "default", "template", "fixed", "local", "later", "bound", "inferred_pair", "chain", "scalar"} {
		t.Run(name, func(t *testing.T) {
			data, err := os.ReadFile("../ir/testdata/input/success/array_apply_" + name + ".tup")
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
			initializers := 0
			for _, call := range p.Calls {
				result := p.FindCallCandidatesWithResolution(call)
				if len(result.Functions) != 1 {
					t.Fatal(result)
				}
				plan, ok := p.ResolveCallPlan(call, result.Functions[0])
				if !ok || plan.Arguments[0].Adaptation != ir.AdaptExact {
					t.Fatal(plan)
				}
				arg := call.Arguments[0]
				typ, ok := p.Types.Find(arg.Type)
				if !ok || typ.Kind != ir.TypeArray {
					t.Fatal(arg)
				}
				if arg.Array != nil && arg.Array.Init != nil {
					initializers++
				}
				if call.Name != "inspect" && (len(result.GenericBindings) != 1 || result.GenericBindings[0].Deferred || result.GenericBindings[0].TypeArguments[0] != typ.Element) {
					t.Fatal(result)
				}
			}
			want := 1
			switch name {
			case "local":
				want = 0
			case "template":
				want = 2
			}
			if initializers != want {
				t.Fatalf("got %d constructions, want %d", initializers, want)
			}
			if name == "chain" {
				if len(p.Calls) != 3 || p.Calls[2].Arguments[0].FromCall != p.Calls[1].ID || p.Calls[1].Arguments[0].FromCall != p.Calls[0].ID {
					t.Fatal(p.Calls)
				}
				consumer := &p.Calls[2].Arguments[0]
				saved := consumer.Type
				fn, _ := p.Functions.Find(p.FindCallCandidates(p.Calls[1])[0])
				consumer.Type = fn.Result
				if p.Valid() {
					t.Fatal("accepted open array result on a concrete edge")
				}
				consumer.Type = saved
				if !p.Valid() {
					t.Fatal("failed to restore concrete result")
				}
			}
		})
	}
}
