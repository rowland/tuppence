package ir

import (
	"slices"
	"strings"
	"testing"
)

func TestNestedFieldContractChecksProjectedOperation(t *testing.T) {
	const input = "HasAddableID = contract(\n  id[a]: Addable[a]\n)\nget[HasAddableID] = fn(v: HasAddableID) _ { v.id }\nAddable[x] = contract(\n  add[x] = fn(x, x) x\n)\n"
	p := buildParsedSignatureTestProgram(t, input)
	if !p.Valid() || len(p.Functions) != 1 {
		t.Fatalf("invalid fixture:\n%s", p.Dump())
	}
	f := p.Functions[0]
	if len(f.FieldRequirements) != 1 || len(f.Requirements) != 1 || f.Requirements[0].Result != f.FieldRequirements[0].Result {
		t.Fatalf("expected operation on field term:\n%s", p.Dump())
	}
	views := p.EffectiveGenericContracts(f.ID)
	if len(views) != 1 || len(views[0].Terms) != 2 || len(views[0].Terms[0].Operations) != 0 || !slices.Equal(views[0].Terms[1].Operations, []int{0}) {
		t.Fatalf("operation must be nested under the field: %+v", views)
	}
	p.Declarations = append(p.Declarations, Declaration{ID: 100, Scope: 1, Name: "Number", Kind: DeclType, Origin: testOrigin()})
	p.Types = append(p.Types, Type{ID: 100, Kind: TypeNominal, Name: "Number", Declaration: 100, HomeModule: 1, Origin: testOrigin()}, Type{ID: 101, Kind: TypeTuple, Elements: []TypeID{100}, ElementNames: []string{"id"}, Origin: testOrigin()})
	call := CallExpr{ID: 1, Scope: 1, Name: "get", Arguments: []CallArgument{{Type: 101}}, Origin: testOrigin()}
	got := p.FindCallCandidatesWithResolution(call)
	if len(got.Functions) != 0 || len(got.FieldEvidence) != 0 || len(got.RequirementFailures) != 1 || got.RequirementFailures[0].Diagnostic.Code != "GENERIC_OPERATION_MISSING" || got.RequirementFailures[0].Diagnostic.Origin.Primary != call.Origin.Primary || got.RequirementFailures[0].RequiredAt.Primary.Start != uint32(strings.Index(input, "add[x]")) {
		t.Fatalf("want call-site diagnostic for the nested operation: %+v", got)
	}
	p.Declarations = append(p.Declarations, Declaration{ID: 102, Scope: 1, Name: "add", Kind: DeclFunction, Origin: testOrigin()})
	p.Functions = append(p.Functions, Function{ID: 102, Declaration: 102, ResultPending: true, Effect: EffectPure, Origin: testOrigin(), Parameters: []FunctionParameter{{Name: "x", Type: 100}, {Name: "y", Type: 100}}})
	got = p.FindCallCandidatesWithResolution(call)
	if !slices.Equal(got.Functions, []FunctionID{f.ID}) || len(got.OperationEvidence) != 0 || len(got.RequirementFailures) != 0 || len(got.GenericBindings) != 1 ||
		got.GenericBindings[0].ProjectedResult != 100 || !got.GenericBindings[0].Deferred {
		t.Fatalf("a known field type must not hide a pending operation check: %+v", got)
	}
	p.Functions[1].Result, p.Functions[1].ResultPending = 100, false
	got = p.FindCallCandidatesWithResolution(call)
	if !slices.Equal(got.Functions, []FunctionID{f.ID}) || !slices.Equal(got.OperationEvidence, []GenericOperationEvidence{{Candidate: f.ID, Operation: 102}}) || len(got.GenericBindings) != 1 || got.GenericBindings[0].ProjectedResult != 100 || got.GenericBindings[0].Deferred {
		t.Fatalf("want result and concrete operation evidence: %+v", got)
	}
}
