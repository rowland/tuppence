package ir

import "testing"

func TestAmbiguousLiteralRejectsInaccessibleLegacyDefaultConstructor(t *testing.T) {
	program := IndexedProgram{
		Types:           TypeTable{{ID: 10, Name: "Int", Kind: TypeNominal, Declaration: 3, HomeModule: 1, Origin: testOrigin()}},
		LiteralDefaults: LiteralDefaults{Int: 10, IntConstructor: 2},
		Declarations: DeclarationTable{
			{ID: 1, Scope: 1, Name: "take", Kind: DeclFunction, Origin: testOrigin()},
			{ID: 2, Scope: 2, Name: "new", Kind: DeclFunction, Origin: testOrigin()},
			{ID: 3, Scope: 1, Name: "Int", Kind: DeclType, Origin: testOrigin()},
		},
		Scopes: ScopeTable{
			{ID: 1, Module: 1, Kind: ScopeModule, Initial: true, Entries: []ScopeEntry{{Name: "Int", Declaration: 3}}, Origin: testOrigin()},
			{ID: 2, Parent: 1, Module: 1, Kind: ScopeBlock, Origin: testOrigin()},
		},
		Functions: FunctionTable{
			{ID: 1, Declaration: 1, Parameters: []FunctionParameter{{Type: 10}}, Effect: EffectPure, Origin: testOrigin()},
			{ID: 2, Declaration: 2, Parameters: []FunctionParameter{{Type: 10}}, Result: 10, Effect: EffectPure, Origin: testOrigin()},
		},
	}
	call := CallExpr{ID: 1, Scope: 2, Name: "take", Arguments: []CallArgument{{Literal: LiteralInteger, LiteralAmbiguous: true}}, Origin: testOrigin()}
	if plan, ok := program.ResolveCallPlan(call, 1); !ok || plan.Arguments[0].ResolvedType != 10 {
		t.Fatalf("visible semantic constructor should allow defaulting: plan=%+v ok=%t", plan, ok)
	}
	call.Scope = 1
	if plan, ok := program.ResolveCallPlan(call, 1); ok {
		t.Fatalf("inaccessible semantic constructor accepted: plan=%+v", plan)
	}
	program.LiteralDefaults.IntConstructor = 0
	if plan, ok := program.ResolveCallPlan(call, 1); !ok || plan.Arguments[0].ResolvedType != 10 {
		t.Fatalf("legacy default without constructor should still work: plan=%+v ok=%t", plan, ok)
	}
}
