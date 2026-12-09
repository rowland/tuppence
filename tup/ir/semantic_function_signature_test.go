package ir

import (
	"strconv"
	"strings"
	"testing"
)

func TestIndexedProgramAllowsFunctionTypesDeclaredLater(t *testing.T) {
	program := IndexedProgram{
		Modules: ModuleTable{{ID: ModuleID(1), Name: "main", Files: []FileID{FileID(1)}, Origin: testOrigin()}},
		Scopes:  ScopeTable{{ID: ScopeID(1), Module: ModuleID(1), Kind: ScopeModule, Origin: testOrigin()}},
		Declarations: DeclarationTable{
			{ID: DeclID(1), Scope: ScopeID(1), Name: "compute", Kind: DeclFunction, Origin: testOrigin()},
			{ID: DeclID(2), Scope: ScopeID(1), Name: "Item", Kind: DeclType, Origin: testOrigin()},
		},
		Types:     TypeTable{{ID: TypeID(1), Name: "Item", Kind: TypeNominal, Declaration: DeclID(2), HomeModule: ModuleID(1), Origin: testOrigin()}},
		Functions: FunctionTable{{ID: FunctionID(1), Declaration: DeclID(1), Parameters: []FunctionParameter{{Name: "item", Type: TypeID(1)}}, Result: TypeID(1), Effect: EffectPure, Origin: testOrigin()}},
	}
	if !program.Valid() {
		t.Fatal("function may reference types declared later in the snapshot")
	}
}

func TestIndexedProgramStorageInputConstructor(t *testing.T) {
	program := IndexedProgram{
		Modules:      ModuleTable{{ID: 1, Name: "main", Files: []FileID{1}, Origin: testOrigin()}},
		Scopes:       ScopeTable{{ID: 1, Module: 1, Kind: ScopeModule, Origin: testOrigin()}},
		Declarations: DeclarationTable{{ID: 1, Scope: 1, Name: "new", Kind: DeclFunction, OwnerType: 2, Origin: testOrigin()}, {ID: 2, Scope: 1, Name: "Item", Kind: DeclType, Origin: testOrigin()}},
		Types:        TypeTable{{ID: 1, Name: "Item", Kind: TypeNominal, Declaration: 2, HomeModule: 1, Origin: testOrigin()}},
		Functions:    FunctionTable{{ID: 1, Declaration: 1, Parameters: []FunctionParameter{{Storage: StorageI8}}, Result: 1, Storage: StorageI8, Effect: EffectPure, Origin: testOrigin()}},
	}
	if !program.Valid() {
		t.Fatal("storage input must not require a semantic type reference")
	}
	program.LiteralDefaults = LiteralDefaults{Int: 1, IntConstructor: 1}
	if !program.Valid() {
		t.Fatal("storage input constructor must be valid as the selected default")
	}
	program.Functions[0].Result = 99
	if program.Valid() {
		t.Fatal("missing semantic result must be rejected")
	}
}

func TestIndexedProgramRejectsLiteralInapplicableToStorageConstructor(t *testing.T) {
	program := IndexedProgram{
		Modules:      ModuleTable{{ID: 1, Name: "main", Files: []FileID{1}, Origin: testOrigin()}},
		Scopes:       ScopeTable{{ID: 1, Module: 1, Kind: ScopeModule, Origin: testOrigin()}},
		Declarations: DeclarationTable{{ID: 1, Scope: 1, Name: "new", Kind: DeclFunction, OwnerType: 2, Origin: testOrigin()}, {ID: 2, Scope: 1, Name: "Item", Kind: DeclType, Origin: testOrigin()}},
		Types:        TypeTable{{ID: 1, Name: "Item", Kind: TypeNominal, Declaration: 2, HomeModule: 1, Origin: testOrigin()}},
		Functions:    FunctionTable{{ID: 1, Declaration: 1, Parameters: []FunctionParameter{{Storage: StorageI8}}, Result: 1, Storage: StorageI8, Effect: EffectPure, Origin: testOrigin()}},
		Expressions:  ExpressionTable{{ID: 1, Scope: 1, Literal: LiteralFloat, LiteralText: "1.5", LiteralTemplate: true, ResolvedType: 1, Constructor: 1, Adaptation: AdaptLiteral, Origin: testOrigin()}},
	}
	cases := []struct {
		name      string
		literal   LiteralKind
		storage   StorageKind
		magnitude byte
		negated   bool
		legacy    bool
		metadata  string
		want      bool
	}{
		{name: "float on integer storage", literal: LiteralFloat, storage: StorageI8},
		{name: "float on float storage", literal: LiteralFloat, storage: StorageF32, want: true},
		{name: "positive integer in range", literal: LiteralInteger, storage: StorageI8, magnitude: 127, want: true},
		{name: "positive integer out of range", literal: LiteralInteger, storage: StorageI8, magnitude: 128},
		{name: "forged integer metadata", literal: LiteralInteger, storage: StorageI8, magnitude: 128, metadata: "forged"},
		{name: "missing integer metadata", literal: LiteralInteger, storage: StorageI8, magnitude: 128, metadata: "missing"},
		{name: "negative integer in range", literal: LiteralInteger, storage: StorageI8, magnitude: 128, negated: true, want: true},
		{name: "negative integer out of range", literal: LiteralInteger, storage: StorageI8, magnitude: 129, negated: true},
		{name: "owned semantic-input constructor", literal: LiteralFloat, legacy: true, want: true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			function := &program.Functions[0]
			function.Storage = tc.storage
			function.Parameters[0] = FunctionParameter{Storage: tc.storage}
			if tc.legacy {
				function.Parameters[0] = FunctionParameter{Type: 1}
			}
			expr := &program.Expressions[0]
			expr.Literal = tc.literal
			expr.LiteralNegated = tc.negated
			expr.LiteralApplicability = IntegerLiteralApplicability{}
			if tc.literal == LiteralInteger {
				expr.LiteralText = strconv.Itoa(int(tc.magnitude))
				expr.LiteralApplicability = IntegerLiteralApplicabilityForMagnitude([]byte{tc.magnitude})
				switch tc.metadata {
				case "forged":
					expr.LiteralApplicability = IntegerLiteralApplicabilityForMagnitude([]byte{1})
				case "missing":
					expr.LiteralApplicability = IntegerLiteralApplicability{}
				}
			} else {
				expr.LiteralText = "1.5"
			}
			if got := program.Valid(); got != tc.want {
				t.Fatalf("Valid() = %t, want %t", got, tc.want)
			}
		})
	}
}

func TestIndexedProgramStorageConstructorFloatSpelling(t *testing.T) {
	program := IndexedProgram{
		Modules:      ModuleTable{{ID: 1, Name: "main", Files: []FileID{1}, Origin: testOrigin()}},
		Scopes:       ScopeTable{{ID: 1, Module: 1, Kind: ScopeModule, Origin: testOrigin()}},
		Declarations: DeclarationTable{{ID: 1, Scope: 1, Name: "new", Kind: DeclFunction, OwnerType: 2, Origin: testOrigin()}, {ID: 2, Scope: 1, Name: "Item", Kind: DeclType, Origin: testOrigin()}},
		Types:        TypeTable{{ID: 1, Name: "Item", Kind: TypeNominal, Declaration: 2, HomeModule: 1, Origin: testOrigin()}},
		Functions:    FunctionTable{{ID: 1, Declaration: 1, Parameters: []FunctionParameter{{Storage: StorageF32}}, Result: 1, Storage: StorageF32, Effect: EffectPure, Origin: testOrigin()}},
		Expressions:  ExpressionTable{{ID: 1, Scope: 1, Literal: LiteralFloat, LiteralText: "1.5", LiteralTemplate: true, ResolvedType: 1, Constructor: 1, Adaptation: AdaptLiteral, Origin: testOrigin()}},
	}
	for _, tc := range []struct {
		name, spelling string
		legacy, want   bool
	}{
		{name: "garbage", spelling: "garbage"},
		{name: "trailing token", spelling: "1.5 extra"},
		{name: "huge float", spelling: "1." + strings.Repeat("9", 1000), want: true},
		{name: "owned semantic-input spelling unchanged", spelling: "garbage", legacy: true, want: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			program.Expressions[0].LiteralText = tc.spelling
			program.Functions[0].Storage = StorageF32
			program.Functions[0].Parameters[0] = FunctionParameter{Storage: StorageF32}
			if tc.legacy {
				program.Functions[0].Storage = 0
				program.Functions[0].Parameters[0] = FunctionParameter{Type: 1}
			}
			if got := program.Valid(); got != tc.want {
				t.Fatalf("Valid() = %t, want %t", got, tc.want)
			}
			if program.Expressions[0].LiteralText != tc.spelling {
				t.Fatal("validation changed the float spelling")
			}
		})
	}
}

func TestStorageInputParameterIdentityAndDump(t *testing.T) {
	left := []FunctionParameter{{Storage: StorageI8}}
	right := []FunctionParameter{{Storage: StorageI32}}
	if sameParameterTypes(left, right) {
		t.Fatal("distinct internal representations are distinct signatures")
	}
	program := IndexedProgram{Functions: FunctionTable{{ID: 1, Declaration: 1, Parameters: left, Result: 1, Storage: StorageI8, Effect: EffectPure, Origin: testOrigin()}}}
	if !strings.Contains(program.Dump(), "{\"\" 0 storage=") {
		t.Fatal("dump must include parameter storage")
	}
}

func TestIndexedProgramRejectsDuplicateFunctionSignatures(t *testing.T) {
	program := IndexedProgram{
		Modules: ModuleTable{{ID: ModuleID(1), Name: "main", Files: []FileID{FileID(1)}, Origin: testOrigin()}},
		Scopes:  ScopeTable{{ID: ScopeID(1), Module: ModuleID(1), Kind: ScopeModule, Origin: testOrigin()}},
		Declarations: DeclarationTable{
			{ID: DeclID(1), Scope: ScopeID(1), Name: "parse", Kind: DeclFunction, Origin: testOrigin()},
			{ID: DeclID(2), Scope: ScopeID(1), Name: "parse", Kind: DeclFunction, Origin: testOrigin()},
			{ID: DeclID(3), Scope: ScopeID(1), Name: "Item", Kind: DeclType, Origin: testOrigin()},
		},
		Types: TypeTable{{ID: TypeID(1), Name: "Item", Kind: TypeNominal, Declaration: DeclID(3), HomeModule: ModuleID(1), Origin: testOrigin()}},
		Functions: FunctionTable{
			{ID: FunctionID(1), Declaration: DeclID(1), Parameters: []FunctionParameter{{Name: "item", Type: TypeID(1)}}, Effect: EffectPure, Origin: testOrigin()},
			{ID: FunctionID(2), Declaration: DeclID(2), Parameters: []FunctionParameter{{Name: "item", Type: TypeID(1)}}, Effect: EffectPure, Origin: testOrigin()},
		},
	}
	if program.Valid() {
		t.Fatal("duplicate function signatures must be invalid")
	}
}
