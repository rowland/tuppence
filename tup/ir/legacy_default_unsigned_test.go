package ir

import "testing"

func TestLegacyDefaultConstructorUnsignedNegative(t *testing.T) {
	for _, path := range []string{"generic", "ambiguous", "cast"} {
		for _, known := range []bool{false, true} {
			t.Run(path+map[bool]string{false: "/unknown", true: "/known"}[known], func(t *testing.T) {
				p := IndexedProgram{
					Types:           TypeTable{{ID: 10, Name: "Int", Kind: TypeNominal, Declaration: 10, HomeModule: 1, Origin: testOrigin()}, {ID: 11, Name: "Other", Kind: TypeNominal, Declaration: 11, HomeModule: 1, Origin: testOrigin()}, {ID: 20, Name: "a", Kind: TypeGenericParameter, Declaration: 1}},
					LiteralDefaults: LiteralDefaults{Int: 10, IntConstructor: 2},
					Declarations:    DeclarationTable{{ID: 1, Scope: 1, Name: "take", Kind: DeclFunction, Origin: testOrigin()}, {ID: 2, Scope: 1, Name: "Int", Kind: DeclFunction, Origin: testOrigin()}, {ID: 3, Scope: 1, Name: "convert", Kind: DeclFunction, Origin: testOrigin()}, {ID: 10, Scope: 1, Name: "Int", Kind: DeclType, Origin: testOrigin()}, {ID: 11, Scope: 1, Name: "Other", Kind: DeclType, Origin: testOrigin()}},
					Functions:       FunctionTable{{ID: 1, Declaration: 1, Parameters: []FunctionParameter{{Type: 10}}, Effect: EffectPure, Origin: testOrigin()}, {ID: 2, Declaration: 2, Parameters: []FunctionParameter{{Type: 10}}, Result: 10, Storage: StorageU8, Effect: EffectPure, Origin: testOrigin()}, {ID: 3, Declaration: 3, Parameters: []FunctionParameter{{Type: 10}}, Result: 11, Cast: true, Effect: EffectPure, Origin: testOrigin()}},
					Scopes:          ScopeTable{{ID: 1, Module: 1, Kind: ScopeModule, Initial: true, Entries: []ScopeEntry{{Name: "Int", Declaration: 10}, {Name: "convert", Declaration: 3}}, Origin: testOrigin()}},
				}
				if path == "generic" {
					p.Functions[0].Generic = true
					p.Functions[0].GenericParameters = []string{"a"}
					p.Functions[0].Parameters[0].Type = 20
				}
				if path == "cast" {
					p.Functions[0].Parameters[0].Type = 11
				}
				arg := CallArgument{Literal: LiteralInteger, LiteralAmbiguous: path != "generic", LiteralNegated: true}
				if known {
					arg.LiteralTemplate = true
					arg.LiteralApplicability = IntegerLiteralApplicabilityForMagnitude([]byte{1})
				}
				call := CallExpr{ID: 1, Scope: 1, Name: "take", Arguments: []CallArgument{arg}, Origin: testOrigin()}
				if plan, ok := p.ResolveCallPlan(call, 1); ok {
					t.Fatalf("negative integer accepted by unsigned legacy default: %+v", plan)
				}
				call.Arguments[0].LiteralNegated = false
				if plan, ok := p.ResolveCallPlan(call, 1); !ok {
					t.Fatalf("positive integer rejected by legacy default: %+v", plan)
				}
				p.Functions[1].Storage = 0
				call.Arguments[0].LiteralNegated = true
				if plan, ok := p.ResolveCallPlan(call, 1); !ok || plan.Arguments[0].Storage != 0 {
					t.Fatalf("unmarked legacy default changed: ok=%t plan=%+v", ok, plan)
				}
			})
		}
	}
}
