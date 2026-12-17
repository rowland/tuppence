package compiler

import (
	"testing"

	"github.com/rowland/tuppence/tup/ir"
)

func TestIntegerPairDefault(t *testing.T) {
	for _, tc := range []struct {
		name    string
		results []string
	}{
		{"integer_pair_calls", []string{"Word", "Byte"}},
		{"integer_pair_shadow", []string{"Byte", "Word"}},
		{"integer_pair_error", []string{""}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			target := fixture(t, map[string]string{"app.tup": bodyFixture(t, tc.name), "provider.tup": bodyFixture(t, "integer_pairs")})
			target.PrologPaths = []string{target.ModuleRoots.ProgramRoot + "/provider"}
			target.PrologExclusions = target.PrologPaths
			g, err := Load(target)
			if err != nil {
				t.Fatal(err)
			}
			p, report, err := g.Check()
			calls := primaryCalls(p)
			if err != nil || !p.Valid() || len(calls) != len(tc.results) {
				t.Fatalf("%v %v calls=%d", err, report.Formatted, len(calls))
			}
			for i, call := range calls {
				result := p.FindCallCandidatesWithResolution(call)
				if tc.results[i] == "" {
					if len(report.Diagnostics) != 1 || report.Diagnostics[0].Code != "OVERLOAD_CALL_AMBIGUOUS" || len(result.Functions) != 2 {
						t.Fatalf("expected ambiguity: %v %v", result.Functions, report.Formatted)
					}
					continue
				}
				if len(report.Diagnostics) != 0 || len(result.Functions) != 1 {
					t.Fatalf("call %d: %v %v", i, result.Functions, report.Formatted)
				}
				want, ok := p.ResolveTypeName(call.Scope, tc.results[i])
				fn, _ := p.Functions.Find(result.Functions[0])
				if !ok || fn.Result != want {
					t.Fatalf("call %d: expected %s", i, tc.results[i])
				}
				plan, ok := p.ResolveCallPlan(result.Call, fn.ID)
				if !ok || len(plan.Arguments) != 2 {
					t.Fatalf("plan: %+v", plan)
				}
				for j, arg := range plan.Arguments {
					slot := j
					if tc.name == "integer_pair_shadow" && i == 0 {
						slot = 1 - j
					}
					if arg.Parameter != slot || call.Arguments[j].LiteralAmbiguous {
						t.Fatal("incorrect slot or mutated source")
					}
					if call.Arguments[j].Type.Valid() {
						if arg.Adaptation != ir.AdaptExact {
							t.Fatal("typed argument changed")
						}
						continue
					}
					ctor, ok := p.Functions.Find(arg.Constructor)
					if !ok || ctor.Result != want || arg.Adaptation != ir.AdaptLiteral || arg.Source.LiteralAmbiguous != (i == 0) || arg.Source.IntegerLiteral.Text != call.Arguments[j].IntegerLiteral.Text {
						t.Fatalf("call %d argument %d: %+v", i, j, arg)
					}
				}
			}
		})
	}
}
