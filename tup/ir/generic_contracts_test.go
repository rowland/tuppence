package ir

import (
	"slices"
	"testing"
)

func TestEffectiveGenericContractKeepsProjectedOperationNested(t *testing.T) {
	p := buildParsedSignatureTestProgram(t, "combine[u, t] = fn(a: t) u { a.b.c + a.b.c }\n")
	f := p.Functions[0]
	contracts := p.EffectiveGenericContracts(f.ID)
	if len(contracts) != 1 || contracts[0].Parameter != f.Parameters[0].Type {
		t.Fatalf("want one contract rooted at the receiver, not a second contract on the projected result: %+v", contracts)
	}
	terms := contracts[0].Terms
	if len(terms) != 3 || terms[0].Type != f.Parameters[0].Type || !slices.Equal(terms[0].Fields, []int{0}) ||
		terms[1].Type != f.FieldRequirements[0].Result || !slices.Equal(terms[1].Fields, []int{1}) ||
		terms[2].Type != f.Result || !slices.Equal(terms[2].Operations, []int{0}) || len(terms[0].Operations) != 0 {
		t.Fatalf("want add attached to the type of c, with both field links: %+v", terms)
	}
}

func TestEffectiveGenericContractsShareOperationIdentity(t *testing.T) {
	p := buildParsedSignatureTestProgram(t, "f[z, y, x] = fn(left: x, right: y) x { left }\n")
	f := &p.Functions[0]
	x, y := f.Parameters[0].Type, f.Parameters[1].Type
	f.Requirements = []OperationRequirement{
		{Name: "mix", Parameters: []TypeID{x, y}, Result: x, Effect: EffectPure, Origin: f.Origin},
		{Name: "copy", Parameters: []TypeID{x}, Result: x, Effect: EffectPure, Origin: f.Origin},
	}
	got := p.EffectiveGenericContracts(f.ID)
	if len(got) != 2 || got[0].Parameter != y || got[1].Parameter != x ||
		len(got[0].Terms) != 1 || !slices.Equal(got[0].Terms[0].Operations, []int{0}) ||
		len(got[1].Terms) != 1 || !slices.Equal(got[1].Terms[0].Operations, []int{0, 1}) {
		t.Fatalf("want declaration order, no unconstrained z, and the same mix index for both contracts: %+v", got)
	}
	if got := p.EffectiveGenericContracts(999); len(got) != 0 {
		t.Fatalf("unknown function has no contracts: %+v", got)
	}
}

func TestEffectiveGenericContractPreservesStructuralReceiver(t *testing.T) {
	p := buildParsedSignatureTestProgram(t, "f[t] = fn(v: t) t { v }\n")
	f := &p.Functions[0]
	const tuple TypeID = 100
	p.Types = append(p.Types, Type{ID: tuple, Kind: TypeTuple, Elements: []TypeID{f.Result}, Origin: f.Origin})
	f.FieldRequirements = []FieldProjectionRequirement{{Receiver: tuple, Result: f.Result, Name: "id", Origin: f.Origin}}
	if !p.Valid() {
		t.Fatalf("invalid fixture:\n%s", p.Dump())
	}
	got := p.EffectiveGenericContracts(f.ID)
	if len(got) != 1 || len(got[0].Terms) != 2 || !slices.Equal(got[0].Terms[0].StructuralReceivers, []TypeID{tuple}) ||
		len(got[0].Terms[0].Fields) != 0 || got[0].Terms[1].Type != tuple || !slices.Equal(got[0].Terms[1].Fields, []int{0}) {
		t.Fatalf("field belongs to the tuple, not the binder it contains: %+v", got)
	}
}
