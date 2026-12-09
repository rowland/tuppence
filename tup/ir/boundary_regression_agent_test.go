package ir

import "testing"

func TestBoundaryAmbiguousLiteralIgnoresConfiguredConstructor(t *testing.T) {
	p := IndexedProgram{
		Types:           TypeTable{{ID: 10, Name: "Int", Kind: TypeNominal, Declaration: 3, HomeModule: 1, Origin: testOrigin()}},
		LiteralDefaults: LiteralDefaults{Int: 10},
		Declarations:    DeclarationTable{{ID: 1, Scope: 1, Name: "take", Kind: DeclFunction, Origin: testOrigin()}, {ID: 3, Scope: 1, Name: "Int", Kind: DeclType, Origin: testOrigin()}},
		Scopes:          ScopeTable{{ID: 1, Module: 1, Kind: ScopeModule, Initial: true, Entries: []ScopeEntry{{Name: "Int", Declaration: 3}}, Origin: testOrigin()}},
		Functions:       FunctionTable{{ID: 1, Declaration: 1, Parameters: []FunctionParameter{{Name: "value", Type: 10}}, Effect: EffectPure, Origin: testOrigin()}},
	}
	call := CallExpr{ID: 1, Scope: 1, Name: "take", Arguments: []CallArgument{{Literal: LiteralInteger, LiteralAmbiguous: true, LiteralApplicability: IntegerLiteralApplicabilityForMagnitude([]byte{1})}}, Origin: testOrigin()}
	if _, ok := p.ResolveCallPlan(call, 1); ok {
		t.Fatal("defaulting without a type-owned constructor must fail")
	}
	p.LiteralDefaults.IntConstructor = 999
	if plan, ok := p.ResolveCallPlan(call, 1); ok {
		t.Fatalf("configured constructor must not enable defaulting: %+v", plan)
	}
	p.Declarations = append(p.Declarations, Declaration{ID: 4, Scope: 1, Name: "new", OwnerType: 3, Kind: DeclFunction, Origin: testOrigin()})
	p.Functions = append(p.Functions, Function{ID: 2, Declaration: 4, Parameters: []FunctionParameter{{Storage: StorageI8}}, Result: 10, Storage: StorageI8, Effect: EffectPure, Origin: testOrigin()})
	if plan, ok := p.ResolveCallPlan(call, 1); !ok || plan.Arguments[0].Constructor != 2 {
		t.Fatalf("invalid configuration must not mask the owner constructor: %+v, ok=%t", plan, ok)
	}
}

func TestBoundaryFloatRejectsIntegerApplicability(t *testing.T) {
	p := IndexedProgram{
		Modules:      ModuleTable{{ID: 1, Name: "main", Files: []FileID{1}, Origin: testOrigin()}},
		Scopes:       ScopeTable{{ID: 1, Module: 1, Kind: ScopeModule, Origin: testOrigin()}},
		Declarations: DeclarationTable{{ID: 1, Scope: 1, Name: "new", Kind: DeclFunction, OwnerType: 2, Origin: testOrigin()}, {ID: 2, Scope: 1, Name: "Item", Kind: DeclType, Origin: testOrigin()}},
		Types:        TypeTable{{ID: 1, Name: "Item", Kind: TypeNominal, Declaration: 2, HomeModule: 1, Origin: testOrigin()}},
		Functions:    FunctionTable{{ID: 1, Declaration: 1, Parameters: []FunctionParameter{{Storage: StorageF32}}, Result: 1, Storage: StorageF32, Effect: EffectPure, Origin: testOrigin()}},
		Expressions:  ExpressionTable{{ID: 1, Scope: 1, Literal: LiteralFloat, LiteralText: "1.5", LiteralTemplate: true, ResolvedType: 1, Constructor: 1, Adaptation: AdaptLiteral, Origin: testOrigin()}},
	}
	if !p.Valid() {
		t.Fatal("baseline float must be valid")
	}
	p.Expressions[0].LiteralApplicability = IntegerLiteralApplicabilityForMagnitude([]byte{1})
	if p.Valid() {
		t.Fatal("float with integer applicability must be invalid")
	}
}

func TestCallPlanRejectsFloatWithIntegerApplicability(t *testing.T) {
	p := IndexedProgram{
		Types:        TypeTable{{ID: 20, Name: "Float", Kind: TypeNominal, Declaration: 2, HomeModule: 1, Origin: testOrigin()}},
		Declarations: DeclarationTable{{ID: 1, Scope: 1, Name: "take", Kind: DeclFunction, Origin: testOrigin()}, {ID: 2, Scope: 1, Name: "Float", Kind: DeclType, Origin: testOrigin()}, {ID: 3, Scope: 1, Name: "new", Kind: DeclFunction, OwnerType: 2, Origin: testOrigin()}},
		Functions:    FunctionTable{{ID: 1, Declaration: 1, Parameters: []FunctionParameter{{Name: "value", Type: 20}}, Effect: EffectPure, Origin: testOrigin()}, {ID: 2, Declaration: 3, Parameters: []FunctionParameter{{Storage: StorageF32}}, Result: 20, Storage: StorageF32, Effect: EffectPure, Origin: testOrigin()}},
		Scopes:       ScopeTable{{ID: 1, Module: 1, Kind: ScopeModule, Initial: true, Entries: []ScopeEntry{{Name: "Float", Declaration: 2}}, Origin: testOrigin()}},
	}
	call := CallExpr{Scope: 1, Name: "take", Arguments: []CallArgument{{Literal: LiteralFloat}}}
	if plan, ok := p.ResolveCallPlan(call, 1); !ok || plan.Arguments[0].Storage != StorageF32 {
		t.Fatalf("valid float should resolve: %+v, ok=%t", plan, ok)
	}
	call.Arguments[0].LiteralApplicability = IntegerLiteralApplicabilityForMagnitude([]byte{1})
	if call.Arguments[0].Valid() {
		t.Fatal("float with integer applicability must be invalid")
	}
	if plan, ok := p.ResolveCallPlan(call, 1); ok {
		t.Fatalf("invalid float argument accepted: %+v", plan)
	}
}

func TestBoundaryNegatedUnknownMagnitudeRejectsUnsigned(t *testing.T) {
	p := IndexedProgram{
		Types:        TypeTable{{ID: 20, Name: "U8", Kind: TypeNominal, Declaration: 2, HomeModule: 1, Origin: testOrigin()}},
		Constructors: TypeConstructorTable{{Type: 20, Storage: StorageU8, Origin: testOrigin()}},
		Declarations: DeclarationTable{{ID: 1, Scope: 1, Name: "take", Kind: DeclFunction, Origin: testOrigin()}, {ID: 2, Scope: 1, Name: "U8", Kind: DeclType, Origin: testOrigin()}},
		Functions:    FunctionTable{{ID: 1, Declaration: 1, Parameters: []FunctionParameter{{Name: "value", Type: 20}}, Effect: EffectPure, Origin: testOrigin()}},
		Scopes:       ScopeTable{{ID: 1, Module: 1, Kind: ScopeModule, Initial: true, Entries: []ScopeEntry{{Name: "U8", Declaration: 2}}, Origin: testOrigin()}},
	}
	call := CallExpr{ID: 1, Scope: 1, Name: "take", Arguments: []CallArgument{{Literal: LiteralInteger, LiteralNegated: true}}, Origin: testOrigin()}
	if plan, ok := p.ResolveCallPlan(call, 1); ok {
		t.Fatalf("negated integer selected unsigned storage: %+v", plan)
	}
}
