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
	if !ok || len(plan.Arguments) != 1 || plan.Arguments[0].Adaptation != AdaptLiteral || plan.Arguments[0].Storage != StorageI32 || plan.Arguments[0].ResolvedType != 0 {
		t.Fatal("literal call plan must select the first admissible storage constructor without prematurely assigning a semantic type")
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

func TestIndexedProgramFiltersLiteralConstructorByApplicability(t *testing.T) {
	program := IndexedProgram{
		Constructors: TypeConstructorTable{{Type: TypeID(20), Storage: StorageI8, Origin: testOrigin()}},
		Declarations: DeclarationTable{{ID: DeclID(1), Scope: ScopeID(1), Name: "take", Kind: DeclFunction, Origin: testOrigin()}},
		Functions:    FunctionTable{{ID: FunctionID(1), Declaration: DeclID(1), Parameters: []FunctionParameter{{Name: "value", Type: TypeID(20)}}, Effect: EffectPure, Origin: testOrigin()}},
	}
	for _, tc := range []struct {
		name        string
		magnitude   []byte
		negated     bool
		want        bool
		wantStorage StorageKind
	}{
		{name: "positive 127", magnitude: []byte{127}, want: true, wantStorage: StorageI8},
		{name: "positive 128", magnitude: []byte{128}, want: false},
		{name: "negated 128", magnitude: []byte{128}, negated: true, want: true, wantStorage: StorageI8},
		{name: "negated 129", magnitude: []byte{129}, negated: true, want: false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			call := CallExpr{ID: ExprID(1), Scope: ScopeID(1), Name: "take", Arguments: []CallArgument{{Literal: LiteralInteger, LiteralTemplate: true, LiteralApplicability: IntegerLiteralApplicabilityForMagnitude(tc.magnitude), LiteralNegated: tc.negated}}, Origin: testOrigin()}
			if got := program.FindCallCandidates(call); (len(got) == 1) != tc.want {
				t.Fatalf("FindCallCandidates=%v, want match=%t", got, tc.want)
			}
			plan, ok := program.ResolveCallPlan(call, FunctionID(1))
			if ok != tc.want {
				t.Fatalf("ResolveCallPlan ok=%t, want %t; plan=%+v", ok, tc.want, plan)
			}
			if tc.want && plan.Arguments[0].Storage != tc.wantStorage {
				t.Fatalf("storage=%v, want %v", plan.Arguments[0].Storage, tc.wantStorage)
			}
		})
	}
}

func TestIndexedProgramPlansConcreteLiteralConstructorFromFunctionStorage(t *testing.T) {
	program := IndexedProgram{
		Types: TypeTable{{ID: TypeID(20), Name: "Int8", Kind: TypeNominal, Declaration: DeclID(20), HomeModule: ModuleID(1), Origin: testOrigin()}},
		Declarations: DeclarationTable{
			{ID: DeclID(1), Scope: ScopeID(1), Name: "take", Kind: DeclFunction, Origin: testOrigin()},
			{ID: DeclID(2), Scope: ScopeID(1), Name: "Int8", Kind: DeclFunction, Origin: testOrigin()},
		},
		Functions: FunctionTable{
			{ID: FunctionID(1), Declaration: DeclID(1), Parameters: []FunctionParameter{{Name: "value", Type: TypeID(20)}}, Effect: EffectPure, Origin: testOrigin()},
			{ID: FunctionID(2), Declaration: DeclID(2), Parameters: []FunctionParameter{{Name: "value", Type: TypeID(20)}}, Result: TypeID(20), Effect: EffectPure, Storage: StorageI8, Origin: testOrigin()},
		},
	}
	for _, tc := range []struct {
		name      string
		magnitude []byte
		negated   bool
		want      bool
	}{
		{name: "positive 128", magnitude: []byte{128}},
		{name: "negative 128", magnitude: []byte{128}, negated: true, want: true},
		{name: "negative 129", magnitude: []byte{129}, negated: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			argument := CallArgument{Literal: LiteralInteger, LiteralTemplate: true, LiteralApplicability: IntegerLiteralApplicabilityForMagnitude(tc.magnitude), LiteralNegated: tc.negated}
			call := CallExpr{ID: ExprID(1), Scope: ScopeID(1), Name: "take", Arguments: []CallArgument{argument}, Origin: testOrigin()}
			plan, ok := program.ResolveCallPlan(call, FunctionID(1))
			if ok != tc.want {
				t.Fatalf("ResolveCallPlan ok=%t, want %t; plan=%+v", ok, tc.want, plan)
			}
			if tc.want && (plan.Arguments[0].Constructor != FunctionID(2) || plan.Arguments[0].Storage != StorageI8) {
				t.Fatalf("concrete literal plan=%+v, want constructor %d and storage %d", plan, FunctionID(2), StorageI8)
			}
		})
	}
}

func TestIndexedProgramRejectsInvalidConcreteLiteralConstructorMetadata(t *testing.T) {
	program := IndexedProgram{
		Types: TypeTable{{ID: TypeID(20), Name: "Int8", Kind: TypeNominal, Declaration: DeclID(20), HomeModule: ModuleID(1), Origin: testOrigin()}},
		Declarations: DeclarationTable{
			{ID: DeclID(1), Scope: ScopeID(1), Name: "take", Kind: DeclFunction, Origin: testOrigin()},
			{ID: DeclID(2), Scope: ScopeID(1), Name: "Int8", Kind: DeclFunction, Origin: testOrigin()},
		},
		Functions: FunctionTable{
			{ID: FunctionID(1), Declaration: DeclID(1), Parameters: []FunctionParameter{{Name: "value", Type: TypeID(20)}}, Effect: EffectPure, Origin: testOrigin()},
			{ID: FunctionID(2), Declaration: DeclID(2), Parameters: []FunctionParameter{{Name: "value", Type: TypeID(20)}}, Result: TypeID(20), Effect: Effectful, Storage: StorageI8, Origin: testOrigin()},
		},
	}
	call := CallExpr{ID: ExprID(1), Scope: ScopeID(1), Name: "take", Arguments: []CallArgument{{Literal: LiteralInteger, LiteralTemplate: true, LiteralApplicability: IntegerLiteralApplicabilityForMagnitude([]byte{1})}}, Origin: testOrigin()}
	if _, ok := program.ResolveCallPlan(call, FunctionID(1)); ok {
		t.Fatal("effectful constructor metadata must not adapt a literal")
	}
}

func TestIndexedProgramDefaultsGenericLiteralToSemanticInt(t *testing.T) {
	program := IndexedProgram{
		Types:           TypeTable{{ID: TypeID(20), Name: "a", Kind: TypeGenericParameter, Declaration: DeclID(1)}, {ID: TypeID(10), Name: "Int", Kind: TypeNominal, Declaration: DeclID(10), HomeModule: ModuleID(1), Origin: testOrigin()}},
		LiteralDefaults: LiteralDefaults{Int: TypeID(10), IntConstructor: FunctionID(2)},
		Declarations:    DeclarationTable{{ID: DeclID(1), Scope: ScopeID(1), Name: "bar", Kind: DeclFunction, Origin: testOrigin()}, {ID: DeclID(2), Scope: ScopeID(1), Name: "Int", Kind: DeclFunction, Origin: testOrigin()}},
		Functions:       FunctionTable{{ID: FunctionID(1), Declaration: DeclID(1), Generic: true, GenericParameters: []string{"a"}, Parameters: []FunctionParameter{{Name: "value", Type: TypeID(20)}}, Result: TypeID(20), Effect: EffectPure, Origin: testOrigin()}, {ID: FunctionID(2), Declaration: DeclID(2), Parameters: []FunctionParameter{{Name: "value", Type: TypeID(10)}}, Result: TypeID(10), Effect: EffectPure, Origin: testOrigin()}},
	}
	call := CallExpr{ID: ExprID(1), Scope: ScopeID(1), Name: "bar", Arguments: []CallArgument{{Literal: LiteralInteger, LiteralAmbiguous: true}}, Origin: testOrigin()}
	plan, ok := program.ResolveCallPlan(call, FunctionID(1))
	if !ok || len(plan.Arguments) != 1 || plan.Arguments[0].Adaptation != AdaptLiteral || plan.Arguments[0].ResolvedType != TypeID(10) || plan.Arguments[0].Constructor != FunctionID(2) || plan.Arguments[0].Storage != 0 {
		t.Fatalf("generic literal must record the visible ordinary Int constructor, not storage construction: %+v, ok=%t", plan, ok)
	}
}

func TestIndexedProgramDefaultsSingleCandidateGenericTemplateLiteral(t *testing.T) {
	program := IndexedProgram{
		Types:           TypeTable{{ID: TypeID(20), Name: "a", Kind: TypeGenericParameter, Declaration: DeclID(1)}, {ID: TypeID(10), Name: "Int", Kind: TypeNominal, Declaration: DeclID(10), HomeModule: ModuleID(1), Origin: testOrigin()}},
		LiteralDefaults: LiteralDefaults{Int: TypeID(10), IntConstructor: FunctionID(2)},
		Declarations:    DeclarationTable{{ID: DeclID(1), Scope: ScopeID(1), Name: "bar", Kind: DeclFunction, Origin: testOrigin()}, {ID: DeclID(2), Scope: ScopeID(1), Name: "Int", Kind: DeclFunction, Origin: testOrigin()}},
		Functions:       FunctionTable{{ID: FunctionID(1), Declaration: DeclID(1), Generic: true, GenericParameters: []string{"a"}, Parameters: []FunctionParameter{{Name: "value", Type: TypeID(20)}}, Result: TypeID(20), Effect: EffectPure, Origin: testOrigin()}, {ID: FunctionID(2), Declaration: DeclID(2), Parameters: []FunctionParameter{{Name: "value", Type: TypeID(10)}}, Result: TypeID(10), Effect: EffectPure, Origin: testOrigin()}},
	}
	call := CallExpr{ID: ExprID(1), Scope: ScopeID(1), Name: "bar", Arguments: []CallArgument{{Literal: LiteralInteger, LiteralTemplate: true}}, Origin: testOrigin()}
	if got := program.FindCallCandidates(call); !slices.Equal(got, []FunctionID{1}) {
		t.Fatalf("single generic candidate was not retained: %v", got)
	}
	plan, ok := program.ResolveCallPlan(call, FunctionID(1))
	if !ok || len(plan.Arguments) != 1 || plan.Arguments[0].Adaptation != AdaptLiteral || plan.Arguments[0].ResolvedType != TypeID(10) || plan.Arguments[0].Constructor != FunctionID(2) || plan.Arguments[0].Storage != 0 {
		t.Fatalf("single generic literal must record the ordinary Int constructor, not storage construction: %+v, ok=%t", plan, ok)
	}
}

func TestIndexedProgramRejectsForgedGenericLiteralConstructor(t *testing.T) {
	program := IndexedProgram{
		Types:           TypeTable{{ID: TypeID(20), Name: "a", Kind: TypeGenericParameter, Declaration: DeclID(1)}, {ID: TypeID(10), Name: "Int", Kind: TypeNominal, Declaration: DeclID(10), HomeModule: ModuleID(1), Origin: testOrigin()}, {ID: TypeID(11), Name: "Other", Kind: TypeNominal, Declaration: DeclID(11), HomeModule: ModuleID(1), Origin: testOrigin()}},
		LiteralDefaults: LiteralDefaults{Int: TypeID(10), IntConstructor: FunctionID(2)},
		Declarations:    DeclarationTable{{ID: DeclID(1), Scope: ScopeID(1), Name: "bar", Kind: DeclFunction, Origin: testOrigin()}, {ID: DeclID(2), Scope: ScopeID(1), Name: "Int", Kind: DeclFunction, Origin: testOrigin()}},
		Functions:       FunctionTable{{ID: FunctionID(1), Declaration: DeclID(1), Generic: true, GenericParameters: []string{"a"}, Parameters: []FunctionParameter{{Name: "value", Type: TypeID(20)}}, Result: TypeID(20), Effect: EffectPure, Origin: testOrigin()}, {ID: FunctionID(2), Declaration: DeclID(2), Parameters: []FunctionParameter{{Name: "value", Type: TypeID(10)}}, Result: TypeID(11), Effect: EffectPure, Origin: testOrigin()}},
	}
	call := CallExpr{ID: ExprID(1), Scope: ScopeID(1), Name: "bar", Arguments: []CallArgument{{Literal: LiteralInteger, LiteralTemplate: true}}, Origin: testOrigin()}
	if _, ok := program.ResolveCallPlan(call, FunctionID(1)); ok {
		t.Fatal("generic defaulting must reject a constructor whose result is not the semantic default type")
	}
}

func TestIndexedProgramGenericDefaultDoesNotUsePrimitiveStorageConstructor(t *testing.T) {
	program := IndexedProgram{
		Types:           TypeTable{{ID: TypeID(20), Name: "a", Kind: TypeGenericParameter, Declaration: DeclID(1)}, {ID: TypeID(10), Name: "Int", Kind: TypeNominal, Declaration: DeclID(10), HomeModule: ModuleID(1), Origin: testOrigin()}},
		Constructors:    TypeConstructorTable{{Type: TypeID(10), Storage: StorageI64, Origin: testOrigin()}},
		LiteralDefaults: LiteralDefaults{Int: TypeID(10), IntConstructor: FunctionID(2)},
		Declarations:    DeclarationTable{{ID: DeclID(1), Scope: ScopeID(1), Name: "bar", Kind: DeclFunction, Origin: testOrigin()}, {ID: DeclID(2), Scope: ScopeID(1), Name: "Int", Kind: DeclFunction, Origin: testOrigin()}},
		Functions:       FunctionTable{{ID: FunctionID(1), Declaration: DeclID(1), Generic: true, GenericParameters: []string{"a"}, Parameters: []FunctionParameter{{Name: "value", Type: TypeID(20)}}, Result: TypeID(20), Effect: EffectPure, Origin: testOrigin()}, {ID: FunctionID(2), Declaration: DeclID(2), Parameters: []FunctionParameter{{Name: "value", Type: TypeID(10)}}, Result: TypeID(10), Effect: EffectPure, Origin: testOrigin()}},
	}
	call := CallExpr{ID: ExprID(1), Scope: ScopeID(1), Name: "bar", Arguments: []CallArgument{{Literal: LiteralInteger, LiteralTemplate: true}}, Origin: testOrigin()}
	plan, ok := program.ResolveCallPlan(call, FunctionID(1))
	if !ok || plan.Arguments[0].Constructor != FunctionID(2) || plan.Arguments[0].Storage != 0 {
		t.Fatalf("generic default must use ordinary Int constructor metadata, not primitive storage: %+v, ok=%t", plan, ok)
	}
}

func TestIndexedProgramIgnoresIntegerApplicabilityOnFloatLiteral(t *testing.T) {
	program := IndexedProgram{
		Constructors: TypeConstructorTable{{Type: TypeID(20), Storage: StorageF32, Origin: testOrigin()}, {Type: TypeID(20), Storage: StorageI8, Origin: testOrigin()}},
		Declarations: DeclarationTable{{ID: DeclID(1), Scope: ScopeID(1), Name: "take", Kind: DeclFunction, Origin: testOrigin()}},
		Functions:    FunctionTable{{ID: FunctionID(1), Declaration: DeclID(1), Parameters: []FunctionParameter{{Name: "value", Type: TypeID(20)}}, Effect: EffectPure, Origin: testOrigin()}},
	}
	for _, tc := range []struct {
		name          string
		applicability IntegerLiteralApplicability
		wantValid     bool
	}{
		{name: "forged integer facts", applicability: IntegerLiteralApplicability{Positive: storageKindBit(StorageI8)}, wantValid: false},
		{name: "ordinary float", wantValid: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			argument := CallArgument{Literal: LiteralFloat, LiteralTemplate: true, LiteralApplicability: tc.applicability}
			if got := argument.Valid(); got != tc.wantValid {
				t.Fatalf("CallArgument.Valid()=%t, want %t", got, tc.wantValid)
			}
			call := CallExpr{ID: ExprID(1), Scope: ScopeID(1), Name: "take", Arguments: []CallArgument{argument}, Origin: testOrigin()}
			plan, ok := program.ResolveCallPlan(call, FunctionID(1))
			if !ok || plan.Arguments[0].Storage != StorageF32 {
				t.Fatalf("float constructor plan=%+v, ok=%t; want storage %v", plan, ok, StorageF32)
			}
		})
	}
}
