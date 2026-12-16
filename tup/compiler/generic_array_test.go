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
