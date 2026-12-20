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
				array, _ := p.Types.Find(c.Arguments[0].Type)
				if callee, got, mismatch := p.resolveArrayShift(c, array); mismatch || callee != result.Functions[0] || got != want {
					t.Fatalf("shift disagrees with ordinary call: %d -> %d", callee, got)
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
			array, _ := p.Types.Find(bad.Arguments[0].Type)
			if callee, result, mismatch := p.resolveArrayShift(bad, array); !mismatch || callee != 0 || result != 0 {
				t.Fatal("accepted conflicting shift element")
			}
		})
	}
}

func TestGenericShiftSelection(t *testing.T) {
	p, report := buildSelectiveFunctions(t, "lib", "", `Byte = type(internal.U8)
Word = type(internal.I64)
shl = fn(xs: []Byte, x: Byte) []Byte { xs }
pick[a,b] = fn(xs: []a, ys: []b) []b { ys }
words = fn(xs: []Byte, ys: []Word) []Word { pick(xs,ys) }
sample = fn(xs: []Byte, x: Byte) []Byte {
 shl[a] = fn(xs: []a, x: a) []a { xs }
 shl(xs,x)
}`)
	if len(report.Diagnostics) != 0 || !p.Valid() || len(p.Calls) != 2 {
		t.Fatalf("%v\n%s", report.Formatted, p.Dump())
	}
	pick, _ := functionByName(p, "pick")
	words := p.Calls[0]
	input, _ := p.Types.Find(words.Arguments[0].Type)
	if id, got, mismatch := p.resolveArrayShift(words, input); mismatch || id != pick.ID || got != words.Arguments[1].Type {
		t.Fatalf("lost distinct result: %d -> %d", id, got)
	}
	c := p.Calls[1]
	array, _ := p.Types.Find(c.Arguments[0].Type)
	callee, result, mismatch := p.resolveArrayShift(c, array)
	inner, ok := p.Functions.Find(callee)
	if !ok || !inner.Generic || mismatch || result != array.ID {
		t.Fatalf("lost inner generic: %d -> %d", callee, result)
	}
	for i := range p.Functions {
		if p.Functions[i].ID != inner.ID {
			continue
		}
		check := func(reason string) {
			t.Helper()
			if id, got, _ := p.resolveArrayShift(c, array); id != 0 || got != 0 {
				t.Fatalf("%s accepted or replaced by fallback: %d -> %d", reason, id, got)
			}
			p.Functions[i] = inner
		}
		p.Functions[i].GenericParameters = []string{"a", "b"}
		check("unbound parameter")
		p.Functions[i].Result = pick.Parameters[0].Type
		check("foreign []a result")
		p.Functions[i].Requirements = []OperationRequirement{{Name: "use", Result: inner.Result}}
		check("deferred operation")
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
