package ir

import (
	"slices"
	"testing"
)

func TestGenericAdditionRequirementAffectsCandidateApplicability(t *testing.T) {
	program := buildParsedSignatureTestProgram(t, "double[t] = fn(v: t) t { v + v }\n")
	generic := program.Functions[0]
	program.Declarations = append(program.Declarations, Declaration{ID: 100, Name: "Number", Kind: DeclType, Scope: 1, Origin: testOrigin()})
	program.Types = append(program.Types, Type{ID: 100, Name: "Number", Kind: TypeNominal, Declaration: 100, HomeModule: 1, Origin: testOrigin()})
	program.Scopes = append(program.Scopes, Scope{ID: 2, Module: 1, Kind: ScopeBlock, Parent: 1, Origin: testOrigin()})
	call := CallExpr{ID: 2, Scope: 2, Name: "double", Arguments: []CallArgument{{Type: 100}}, Origin: Origin{Primary: Span{File: 1, Start: 100, End: 109}}}
	// A caller-local add must not satisfy the generic's requirement.
	program.Declarations = append(program.Declarations, Declaration{ID: 101, Name: "add", Kind: DeclFunction, Scope: 2, Origin: testOrigin()})
	program.Functions = append(program.Functions, Function{ID: 101, Declaration: 101, Effect: EffectPure, Result: 100, Origin: testOrigin(),
		Parameters: []FunctionParameter{{Name: "lhs", Type: 100}, {Name: "rhs", Type: 100}}})
	if !program.Valid() {
		t.Fatalf("invalid fixture:\n%s", program.Dump())
	}
	missing := program.FindCallCandidatesWithResolution(call)
	if len(missing.Functions) != 0 || len(program.FindCallCandidates(call)) != 0 {
		t.Fatalf("caller-local add must not make double applicable: %+v", missing)
	}
	if len(missing.RequirementFailures) != 1 {
		t.Fatalf("want one call-site failure: %+v", missing)
	}
	failure := missing.RequirementFailures[0]
	if !failure.Diagnostic.Valid() || failure.Diagnostic.Code != "GENERIC_OPERATION_MISSING" || failure.Diagnostic.Origin.Primary != call.Origin.Primary ||
		failure.RequiredAt.Primary != generic.Requirements[0].Origin.Primary || failure.Candidate != generic.ID {
		t.Fatalf("wrong failure provenance: %+v", failure)
	}
	// The add requirement uses only t, even if another binder is unresolved.
	program.Types = append(program.Types, Type{ID: 103, Kind: TypeGenericParameter, Name: "u", Declaration: generic.Declaration, Origin: generic.Origin})
	program.Functions[0].GenericParameters = append(program.Functions[0].GenericParameters, "u")
	program.Functions[0].Parameters = append(program.Functions[0].Parameters, FunctionParameter{Name: "tag", Type: 103})
	partial := call
	partial.Arguments = []CallArgument{{Type: 100}, {Literal: LiteralInteger}}
	if got := program.FindCallCandidatesWithResolution(partial); len(got.Functions) != 0 || len(got.RequirementFailures) != 1 {
		t.Fatalf("unrelated unbound type must not defer a fully bound requirement: %+v", got)
	}
	program.Functions[0] = generic
	program.Types = program.Types[:len(program.Types)-1]

	program.Declarations[2].Scope = 1
	found := program.FindCallCandidatesWithResolution(call)
	if !slices.Equal(found.Functions, []FunctionID{generic.ID}) || len(found.RequirementFailures) != 0 ||
		!slices.Equal(found.OperationEvidence, []GenericOperationEvidence{{Candidate: generic.ID, Operation: 101}}) {
		t.Fatalf("definition-site add should satisfy double: %+v", found)
	}
	program.Functions[1].Result = 0
	if got := program.FindCallCandidatesWithResolution(call); len(got.Functions) != 0 || len(got.RequirementFailures) != 1 {
		t.Fatalf("wrong add result should not satisfy double: %+v", got)
	}
	program.Types = append(program.Types, Type{ID: 102, Kind: TypeAny, Origin: testOrigin()})
	program.Functions[1].Any = true
	program.Functions[1].Parameters = []FunctionParameter{{Name: "lhs", Type: 102}, {Name: "rhs", Type: 102}}
	if got := program.FindCallCandidatesWithResolution(call); len(got.Functions) != 0 || len(got.RequirementFailures) != 1 {
		t.Fatalf("a provider with no result must not defer the missing-operation error: %+v", got)
	}
	program.Types = append(program.Types, Type{ID: 103, Kind: TypeOpenError, Origin: testOrigin()}, Type{ID: 104, Kind: TypeUnion, Elements: []TypeID{103}, Origin: testOrigin()})
	program.Functions[1].Result = 104
	if got := program.FindCallCandidatesWithResolution(call); len(got.Functions) != 0 || len(got.RequirementFailures) != 1 {
		t.Errorf("an error-only result cannot satisfy a nominal result: %+v", got)
	}
	program.Declarations = append(program.Declarations, Declaration{ID: 105, Name: "Other", Kind: DeclType, Scope: 1, Origin: testOrigin()})
	program.Types = append(program.Types, Type{ID: 105, Kind: TypeNominal, Name: "Other", Declaration: 105, HomeModule: 1, Origin: testOrigin()})
	program.Functions[1].Result = 100
	program.Functions[1].Parameters[1].Type = 105
	if got := program.FindCallCandidatesWithResolution(call); len(got.Functions) != 0 || len(got.RequirementFailures) != 1 {
		t.Errorf("an any provider's fixed formal must still match: %+v", got)
	}
	program.Functions[1].Result = 0
	program.Functions[1].Parameters[1].Type = 102
	program.Declarations = append(program.Declarations, Declaration{ID: 102, Name: "double", Kind: DeclFunction, Scope: 1, Origin: testOrigin()})
	program.Functions = append(program.Functions, Function{ID: 102, Declaration: 102, Any: true, Effect: EffectPure, Origin: testOrigin(), Parameters: []FunctionParameter{{Name: "v", Type: 102}}})
	if got := program.FindCallCandidatesWithResolution(call); !slices.Equal(got.Functions, []FunctionID{102}) || len(got.RequirementFailures) != 0 {
		t.Fatalf("failed requirement must not block fallback or report a spurious error: %+v", got)
	}
	program.Functions[1].ResultPending = true
	if got := program.FindCallCandidatesWithResolution(call); !slices.Equal(got.Functions, []FunctionID{generic.ID}) || len(got.RequirementFailures) != 0 || len(got.OperationEvidence) != 0 {
		t.Fatalf("a provider with a pending result should defer checking: %+v", got)
	}
	call.Arguments[0] = CallArgument{Literal: LiteralInteger}
	if got := program.FindCallCandidatesWithResolution(call); !slices.Equal(got.Functions, []FunctionID{generic.ID}) || len(got.RequirementFailures) != 0 || len(got.OperationEvidence) != 0 {
		t.Fatalf("an unresolved literal should defer checking: %+v", got)
	}
}

func TestParsedFunctionDistinguishesPendingResultFromNoResult(t *testing.T) {
	program := buildParsedSignatureTestProgram(t, "pending = fx(v: any) _ { v }\nno_result = fx(v: any) { v }\n")
	if !program.Valid() || len(program.Functions) != 2 || !program.Functions[0].ResultPending || program.Functions[1].ResultPending {
		t.Fatalf("result inference must be distinguished from no result:\n%s", program.Dump())
	}
}
