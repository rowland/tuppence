package ir

import "testing"

func TestPlainArrayGeneric(t *testing.T) {
	for _, head := range []string{"shl", "shl[[]Byte]"} {
		t.Run(head, func(t *testing.T) {
			p, report := buildSelectiveFunctions(t, "lib", "", `Byte = type(internal.U8)
Word = type(internal.I64)
shl[a]: fn(xs: []a, x: a) []a { xs }
`+head+`: fn(xs: []Byte, x: Byte) []Byte { xs }
words = fn(xs: []Word, x: Word) []Word { shl(xs,x) }
bytes = fn(xs: []Byte, x: Byte) []Byte { shl(xs,x) }`)
			if len(report.Diagnostics) != 0 || !p.Valid() || len(p.Calls) != 2 || len(p.Functions) != 4 {
				t.Fatalf("%v\n%s", report.Formatted, p.Dump())
			}
			generic, concrete := p.Functions[0], p.Functions[1]
			open, _ := p.Types.Find(generic.Result)
			binder, _ := p.Types.Find(open.Element)
			if !generic.Generic || concrete.Generic || binder.Kind != TypeGenericParameter || binder.Declaration != generic.Declaration || binder.ID != generic.Parameters[1].Type {
				t.Fatal("lost declaration-owned element binder")
			}
			for j, c := range p.Calls {
				bound, ok := p.BindGenericCallArguments(c, generic.ID)
				if !ok || bound.Deferred || len(bound.TypeArguments) != 1 || bound.TypeArguments[0] != c.Arguments[1].Type {
					t.Fatalf("generic must apply before ranking: %+v", bound)
				}
				result := p.FindCallCandidatesWithResolution(c)
				id, ok := p.arrayCallResult(c)
				want := c.Arguments[0].Type
				if j == 1 {
					want = concrete.Result
				}
				if len(result.Functions) != 1 || result.Functions[0] != p.Functions[j].ID || !ok || id != want || len(result.GenericBindings) != 1-j {
					t.Fatalf("%+v id=%d want=%d", result, id, want)
				}
				plan, ok := p.ResolveCallPlan(c, result.Functions[0])
				if !ok || len(plan.Arguments) != 2 || plan.Arguments[0].Adaptation != AdaptExact || plan.Arguments[1].Adaptation != AdaptExact {
					t.Fatalf("plan: %+v", plan)
				}
			}
			bad := p.Calls[0]
			bad.Arguments = []CallArgument{bad.Arguments[0], p.Calls[1].Arguments[1]}
			if len(p.FindCallCandidates(bad)) != 0 {
				t.Fatal("accepted conflicting element")
			}
		})
	}
}

func TestConcreteArraySelectorDuplicate(t *testing.T) {
	p, report := buildSelectiveFunctions(t, "lib", "", `Byte = type(internal.U8)
Octet = Byte
keep[[]Byte] = fn(xs: []Byte) []Byte { xs }
keep[[]Octet] = fn(xs: []Octet) []Octet { xs }`)
	if len(p.Functions) != 0 || len(report.Diagnostics) != 2 || report.Diagnostics[0].Code != "DUPLICATE_OVERLOAD_SELECTORS" || report.Diagnostics[1].Code != "DUPLICATE_OVERLOAD_SELECTORS" {
		t.Fatalf("installed %d functions: %v", len(p.Functions), report.Formatted)
	}
}

func TestConcreteArraySelectorMismatch(t *testing.T) {
	for _, result := range []string{"[]Word", "[2]Byte", "Byte"} {
		_, report := buildSelectiveFunctions(t, "lib", "", `Byte = type(internal.U8)
Word = type(internal.I64)
keep[[]Byte] = fn(xs: `+result+`) `+result+` { xs }`)
		if len(report.Diagnostics) != 1 || report.Diagnostics[0].Code != "BOUNDED_SELECTOR_MISMATCH" {
			t.Errorf("%s: %v", result, report.Formatted)
		}
	}
}
