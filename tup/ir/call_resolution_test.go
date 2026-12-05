package ir

import (
	"slices"
	"testing"
)

func TestCallPlanMapsReorderedNamesToCanonicalSlots(t *testing.T) {
	program := IndexedProgram{
		Declarations: DeclarationTable{{ID: 1, Scope: 1, Name: "foo", Kind: DeclFunction, Origin: testOrigin()}},
		Functions: FunctionTable{{ID: 1, Declaration: 1, Effect: EffectPure, Origin: testOrigin(),
			Parameters: []FunctionParameter{{Name: "bar", Type: 10}, {Name: "baz", Type: 11}}}},
		Scopes: ScopeTable{{ID: 1, Module: 1, Kind: ScopeModule, Origin: testOrigin()}},
	}
	for _, test := range []struct {
		name  string
		args  []CallArgument
		slots []int
	}{
		{"positional", []CallArgument{{Type: 10}, {Type: 11}}, []int{0, 1}},
		{"reordered named", []CallArgument{{Name: "baz", Type: 11}, {Name: "bar", Type: 10}}, []int{1, 0}},
	} {
		t.Run(test.name, func(t *testing.T) {
			call := CallExpr{ID: 1, Scope: 1, Name: "foo", Arguments: test.args, Origin: testOrigin()}
			if result := program.FindCallCandidatesWithResolution(call); !slices.Equal(result.Functions, []FunctionID{1}) {
				t.Fatalf("expected the same overload: %+v", result)
			}
			plan, ok := program.ResolveCallPlan(call, 1)
			if !ok || len(plan.Arguments) != len(test.args) {
				t.Fatalf("expected a plan: %+v, ok=%t", plan, ok)
			}
			canonical := make([]TypeID, len(test.args))
			for i, arg := range plan.Arguments {
				if arg.Source != test.args[i] || arg.Parameter != test.slots[i] || arg.Adaptation != AdaptExact {
					t.Fatalf("source argument %d mapped incorrectly: %+v", i, arg)
				}
				canonical[arg.Parameter] = arg.Source.Type
			}
			if !slices.Equal(canonical, []TypeID{10, 11}) {
				t.Fatalf("incorrect canonical argument order: %v", canonical)
			}
		})
	}
}

func TestIndexedProgramResolvesLiteralConstructor(t *testing.T) {
	program := IndexedProgram{
		Constructors: TypeConstructorTable{
			{Type: TypeID(20), Storage: StorageF32, Origin: testOrigin()},
			{Type: TypeID(20), Storage: StorageI32, Origin: testOrigin()},
		},
		Declarations: DeclarationTable{{ID: DeclID(1), Scope: ScopeID(1), Name: "take", Kind: DeclFunction, Origin: testOrigin()}},
		Functions:    FunctionTable{{ID: FunctionID(1), Declaration: DeclID(1), Parameters: []FunctionParameter{{Name: "value", Type: TypeID(20)}}, Effect: EffectPure, Origin: testOrigin()}},
	}
	call := CallExpr{ID: ExprID(1), Scope: ScopeID(1), Name: "take", Arguments: []CallArgument{{Literal: LiteralInteger, LiteralTemplate: true}}, Origin: testOrigin()}
	plan, ok := program.ResolveCallPlan(call, FunctionID(1))
	if !ok || len(plan.Arguments) != 1 || plan.Arguments[0].Adaptation != AdaptLiteral || plan.Arguments[0].Storage != StorageI32 {
		t.Fatal("literal call plan must select the first admissible storage constructor")
	}
}

func TestIndexedProgramRejectsLiteralWithoutConstructor(t *testing.T) {
	program := IndexedProgram{
		Declarations: DeclarationTable{{ID: DeclID(1), Scope: ScopeID(1), Name: "take", Kind: DeclFunction, Origin: testOrigin()}},
		Functions:    FunctionTable{{ID: FunctionID(1), Declaration: DeclID(1), Parameters: []FunctionParameter{{Name: "value", Type: TypeID(20)}}, Effect: EffectPure, Origin: testOrigin()}},
	}
	call := CallExpr{ID: ExprID(1), Scope: ScopeID(1), Name: "take", Arguments: []CallArgument{{Literal: LiteralInteger}}, Origin: testOrigin()}
	if _, ok := program.ResolveCallPlan(call, FunctionID(1)); ok {
		t.Fatal("literal call plan must reject a parameter without a storage constructor")
	}
}

func TestIndexedProgramDefaultsAmbiguousLiteralBeforeCast(t *testing.T) {
	program := IndexedProgram{
		LiteralDefaults: LiteralDefaults{Int: TypeID(10)},
		Declarations: DeclarationTable{
			{ID: DeclID(1), Scope: ScopeID(1), Name: "take", Kind: DeclFunction, Origin: testOrigin()},
			{ID: DeclID(2), Scope: ScopeID(1), Name: "cast", Kind: DeclFunction, Origin: testOrigin()},
		},
		Functions: FunctionTable{
			{ID: FunctionID(1), Declaration: DeclID(1), Parameters: []FunctionParameter{{Name: "value", Type: TypeID(11)}}, Effect: EffectPure, Origin: testOrigin()},
			{ID: FunctionID(2), Declaration: DeclID(2), Parameters: []FunctionParameter{{Name: "value", Type: TypeID(10)}}, Result: TypeID(11), Effect: EffectPure, Cast: true, Origin: testOrigin()},
		},
	}
	call := CallExpr{ID: ExprID(1), Scope: ScopeID(1), Name: "take", Arguments: []CallArgument{{Literal: LiteralInteger, LiteralAmbiguous: true}}, Origin: testOrigin()}
	plan, ok := program.ResolveCallPlan(call, FunctionID(1))
	if !ok || len(plan.Arguments) != 1 || plan.Arguments[0].Adaptation != AdaptCast || plan.Arguments[0].ResolvedType != TypeID(10) || plan.Arguments[0].Cast != FunctionID(2) {
		t.Fatal("ambiguous literal must default to Int before cast insertion")
	}
}

func TestIndexedProgramDefaultsOutOfRangeLiteralToFloat(t *testing.T) {
	program := IndexedProgram{
		LiteralDefaults: LiteralDefaults{Float: TypeID(12)},
		Declarations:    DeclarationTable{{ID: DeclID(1), Scope: ScopeID(1), Name: "take", Kind: DeclFunction, Origin: testOrigin()}},
		Functions:       FunctionTable{{ID: FunctionID(1), Declaration: DeclID(1), Parameters: []FunctionParameter{{Name: "value", Type: TypeID(12)}}, Effect: EffectPure, Origin: testOrigin()}},
	}
	call := CallExpr{ID: ExprID(1), Scope: ScopeID(1), Name: "take", Arguments: []CallArgument{{Literal: LiteralInteger, LiteralAmbiguous: true, LiteralOutOfIntegerRange: true}}, Origin: testOrigin()}
	plan, ok := program.ResolveCallPlan(call, FunctionID(1))
	if !ok || len(plan.Arguments) != 1 || plan.Arguments[0].Adaptation != AdaptLiteral || plan.Arguments[0].ResolvedType != TypeID(12) {
		t.Fatal("out-of-range ambiguous integer must default to Float")
	}
}
