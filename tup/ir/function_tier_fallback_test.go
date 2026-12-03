package ir

import "testing"

func TestFindCallCandidatesFallsThroughWhenConcreteCandidateDoesNotApply(t *testing.T) {
	program := IndexedProgram{
		Scopes: ScopeTable{{ID: ScopeID(1), Kind: ScopeModule, Initial: true, Origin: testOrigin()}},
		Declarations: DeclarationTable{
			{ID: DeclID(1), Scope: ScopeID(1), Name: "take", Kind: DeclFunction, Origin: testOrigin()},
			{ID: DeclID(2), Scope: ScopeID(1), Name: "take", Kind: DeclFunction, Origin: testOrigin()},
			{ID: DeclID(3), Scope: ScopeID(1), Name: "take", Kind: DeclFunction, Origin: testOrigin()},
		},
		Functions: FunctionTable{
			{ID: FunctionID(1), Declaration: DeclID(1), Parameters: []FunctionParameter{{Name: "value", Type: TypeID(11)}}, Effect: EffectPure, Origin: testOrigin()},
			{ID: FunctionID(2), Declaration: DeclID(2), Parameters: []FunctionParameter{{Name: "value", Type: TypeID(20)}}, Generic: true, Effect: EffectPure, Origin: testOrigin()},
			{ID: FunctionID(3), Declaration: DeclID(3), Parameters: []FunctionParameter{{Name: "value", Type: TypeID(30)}}, Any: true, Effect: EffectPure, Origin: testOrigin()},
		},
	}
	call := CallExpr{ID: ExprID(1), Scope: ScopeID(1), Name: "take", Arguments: []CallArgument{{Type: TypeID(10)}}, Origin: testOrigin()}
	result := program.FindCallCandidatesWithResolution(call)
	if len(result.Functions) != 1 || result.Functions[0] != FunctionID(2) {
		t.Fatalf("inapplicable concrete candidate suppressed fallback: %v", result.Functions)
	}
}
