package ir

import (
	"slices"
	"testing"
)

func TestUnionResultSubstitution(t *testing.T) {
	for _, shape := range []string{"?t", "!t", "t | Other | error", "(t | Other)"} {
		t.Run(shape, func(t *testing.T) {
			const lib = `Word: type(internal.I64)
Other: type(internal.I64)
`
			for _, body := range []string{"take(produce(x))", "a = produce(x)\n b = a\n take(b)"} {
				src := `(Word,Other) = import("lib")
(produce) = import("lib")
take = fn(x: Word) Word { x }
run = fn(x: Word) Word { ` + body + ` }`
				p, d := buildSelectiveFunctions(t, "lib", lib+`produce[t]: fn(x: t) `+shape+` { x }`, src)
				if !p.Valid() || len(p.Calls) != 2 || len(d.Diagnostics) != 1 || d.Diagnostics[0].Code != "BODY_CALL_UNRESOLVED" {
					t.Fatalf("%s: %v", body, d.Formatted)
				}
				c, consumer := p.Calls[0], p.Calls[1]
				fn, _ := functionByName(p, "produce")
				take, _ := functionByName(p, "take")
				open, _ := p.findType(fn.Result)
				for _, v := range []IndexedProgram{p, p.Query().program} {
					r := v.FindCallCandidatesWithResolution(c)
					id, _ := v.selectedCallResult(c, r, true)
					result, ok := v.findType(id)
					if !ok || id == open.ID || id != consumer.Arguments[0].Type || result.Kind != open.Kind || result.ErrorPlaceholder != open.ErrorPlaceholder || !v.validTypeForGenericOwner(id, 0, map[TypeID]bool{}, false) {
						t.Fatal("lost union or open result", result)
					}
					if shape == "?t" {
						if result.Kind != TypeNilable || result.Element != take.Result {
							t.Fatal(result)
						}
					} else {
						want := slices.Clone(open.Elements)
						want[0] = take.Result
						if result.Kind != TypeUnion || !slices.Equal(result.Elements, want) {
							t.Fatal(result)
						}
					}
					if plan, ok := v.ResolveCallPlan(consumer, take.ID); ok || len(plan.Arguments) != 0 {
						t.Fatal("narrowed without a test")
					}
					r.GenericBindings[0].Deferred = true
					if got, _ := v.selectedCallResult(c, r, true); got.Valid() {
						t.Fatal("borrowed a consumer type")
					}
				}
			}
		})
	}
}
func TestUnionResultForward(t *testing.T) {
	for _, shape := range []string{"?t", "!t", "(t | Other)", "t | Other | error"} {
		t.Run(shape, func(t *testing.T) {
			src := `Word = type(internal.I64)
Other = type(internal.I64)
produce[t] = fn(x: t) ` + shape + ` { x }
keep[t] = fn(x: t) t { x }
run = fn(x: Word) Word { keep(produce(x)) }`
			p, d := buildSelectiveFunctions(t, "lib", "", src)
			if !p.Valid() || len(p.Calls) != 2 {
				t.Fatal(d.Formatted)
			}
			a, _ := p.resolvedCallResult(p.Calls[0], true)
			b, _ := p.resolvedCallResult(p.Calls[1], true)
			if !a.Valid() || a != b || len(d.Diagnostics) != 1 || d.Diagnostics[0].Code != "BODY_RESULT_MISMATCH" {
				t.Errorf("%d -> %d: %v", a, b, d.Formatted)
			}
		})
	}
}
