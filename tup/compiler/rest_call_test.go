package compiler

import (
	"os"
	"reflect"
	"testing"

	"github.com/rowland/tuppence/tup/ir"
)

func TestRestCallPlans(t *testing.T) {
	// Negative counts denote a fixed winner, not an empty rest pack.
	for name, counts := range map[string][]int{
		"pair": {0, -1, 2}, "reverse": {0, -1, 2}, "explicit": {1, -1}, "literal": {-1, 2}, "export": {0, 1, 2}, "prefix": {0, 1}, "generated": {-1, 0, -1, -1, 2, 2}, "tier": {1}, "body": {-1, 2},
	} {
		t.Run(name, func(t *testing.T) {
			data, err := os.ReadFile("../ir/testdata/input/success/rest_overlap_" + name + ".tup")
			if err != nil {
				t.Fatal(err)
			}
			graph, err := Load(fixture(t, map[string]string{"app.tup": string(data)}))
			if err != nil {
				t.Fatal(err)
			}
			p, d, err := graph.Check()
			if err != nil || !p.Valid() || len(d.Diagnostics) != 0 || len(p.Calls) != len(counts) {
				t.Fatal(err, d.Formatted, len(p.Calls))
			}
			for i, call := range p.Calls {
				result := p.FindCallCandidatesWithResolution(call)
				if len(result.Functions) != 1 {
					t.Fatal(i, result.Functions)
				}
				id := result.Functions[0]
				fn, _ := p.Functions.Find(id)
				plan, ok := p.ResolveCallPlan(call, id)
				if !ok || plan.Function != id || len(plan.Arguments) != len(call.Arguments) {
					t.Fatal(i, plan)
				}
				if name == "generated" && fn.GeneratedConstructor != (counts[i] < 0) {
					t.Fatal("wrong constructor", i)
				}
				if counts[i] < 0 {
					if plan.Rest != nil {
						t.Fatal(i, plan.Rest)
					}
					continue
				}
				pack := plan.Rest
				if pack == nil || pack.Count != counts[i] || pack.Parameter != len(fn.Parameters)-1 {
					t.Fatal(i, pack)
				}
				formal := fn.Parameters[pack.Parameter]
				if !formal.Rest || formal.Type != pack.Element {
					t.Fatal(formal)
				}
				for j, arg := range plan.Arguments {
					if !reflect.DeepEqual(arg.Source, call.Arguments[j]) || arg.Parameter != min(j, pack.Parameter) {
						t.Fatal("argument order or slot", j, arg)
					}
					if name == "literal" && (!arg.Constructor.Valid() || arg.Adaptation != ir.AdaptLiteral) {
						t.Fatal(arg)
					}
				}
			}
			for i, fn := range p.Functions {
				for j, param := range fn.Parameters {
					if !param.Rest {
						continue
					}
					p.Functions[i].Parameters[j].RestArray = param.Type
					if p.Valid() {
						t.Fatal("scalar pack accepted")
					}
					p.Functions[i].Parameters[j] = param
				}
			}
		})
	}
}
