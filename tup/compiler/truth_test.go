package compiler

import (
	"testing"

	"github.com/rowland/tuppence/tup/ir"
)

func TestTruthPlans(t *testing.T) {
	p, d := checkSource(t, `Ordinary = type(Word)
@true
Ready = type()
@false
Nil: type()
@false
Empty = type(Word)
Alias = Empty
Failure = error(code: Word)
@bool
Bool: type(internal.BOOL)
true?[Bool, Bool] = fn(b: Bool) Bool { b }
@bool
Conditional = type(Word)
true?[Bool, Conditional] = fn(c: Conditional) Bool { false }`)
	if len(d.Diagnostics) != 0 || !p.Valid() {
		t.Fatal(d.Formatted, p.Dump())
	}
	for name, want := range map[string]ir.TruthMode{"Ordinary": ir.TruthTrue, "Ready": ir.TruthTrue, "Nil": ir.TruthFalse, "Empty": ir.TruthFalse, "Alias": ir.TruthFalse, "Failure": ir.TruthFalse, "Bool": ir.TruthPredicate, "Conditional": ir.TruthPredicate} {
		id, ok := p.ResolveTypeName(ir.ScopeID(p.PrimaryModule), name)
		if !ok {
			t.Fatal(name)
		}
		plan, ok := p.PlanTruthTest(id)
		if !ok || plan.Mode != want {
			t.Fatal(name, plan, ok)
		}
		if want == ir.TruthPredicate {
			fn, ok := p.Functions.Find(plan.Predicate)
			if !ok || fn.Parameters[0].Type != id {
				t.Fatal(name, fn)
			}
		} else if plan.Predicate.Valid() {
			t.Fatal(name, plan)
		}
	}
	if _, ok := p.PlanTruthTest(0); ok {
		t.Fatal("missing type folded to true")
	}
	p.Types[0].Truth = 255
	if p.Valid() {
		t.Fatal("invalid truth mode accepted")
	}
}
func TestInvalidTruthAnnotation(t *testing.T) {
	for _, src := range []string{"@true\n@false\nBad = type()", "@true\nBad = error()", "@bool\nBad = type()", "@false\nBad = Word"} {
		_, d := checkSource(t, src)
		if len(d.Diagnostics) == 0 {
			t.Fatal(src)
		}
	}
}

func TestTruthOfUnion(t *testing.T) {
	p, d := checkSource(t, `Failure = error()
Maybe = Word | Failure
@false
Never = Word | Failure
@true
Always = Word | Failure`)
	if len(d.Diagnostics) != 0 || !p.Valid() {
		t.Fatal(d.Formatted)
	}
	for name, want := range map[string]ir.TruthMode{"Maybe": ir.TruthRuntime, "Never": ir.TruthFalse, "Always": ir.TruthTrue, "Failure": ir.TruthFalse} {
		id, ok := p.ResolveTypeName(ir.ScopeID(p.PrimaryModule), name)
		if !ok {
			t.Fatal(name)
		}
		plan, ok := p.PlanTruthTest(id)
		if !ok || plan.Mode != want {
			t.Fatal(name, plan, ok)
		}
	}
}
