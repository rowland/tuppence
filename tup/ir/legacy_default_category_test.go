package ir

import "testing"

func TestTypeOwnedDefaultConstructorStorageCategory(t *testing.T) {
	for _, tc := range []struct {
		name    string
		literal LiteralKind
		storage StorageKind
		want    bool
	}{
		{"float rejects integer storage", LiteralFloat, StorageI8, false},
		{"float accepts float storage", LiteralFloat, StorageF32, true},
		{"integer accepts float storage", LiteralInteger, StorageF32, true},
		{"integer accepts integer storage", LiteralInteger, StorageI8, true},
		{"float rejects unmarked constructor", LiteralFloat, 0, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			name := "Int"
			if tc.literal == LiteralFloat {
				name = "Float"
			}
			p := IndexedProgram{
				Types:           TypeTable{{ID: 10, Name: name, Kind: TypeNominal, Declaration: 10, HomeModule: 1, Origin: testOrigin()}},
				LiteralDefaults: LiteralDefaults{Int: 10, IntConstructor: 2, Float: 10, FloatConstructor: 2},
				Declarations:    DeclarationTable{{ID: 2, Scope: 1, Name: "new", OwnerType: 10, Kind: DeclFunction, Origin: testOrigin()}, {ID: 10, Scope: 1, Name: name, Kind: DeclType, Origin: testOrigin()}},
				Functions:       FunctionTable{{ID: 2, Declaration: 2, Parameters: []FunctionParameter{{Storage: tc.storage}}, Result: 10, Storage: tc.storage, Effect: EffectPure, Origin: testOrigin()}},
				Scopes:          ScopeTable{{ID: 1, Module: 1, Kind: ScopeModule, Initial: true, Entries: []ScopeEntry{{Name: name, Declaration: 10}}, Origin: testOrigin()}},
			}
			arg := CallArgument{Literal: tc.literal}
			if tc.literal == LiteralInteger {
				arg.LiteralApplicability = IntegerLiteralApplicabilityForMagnitude([]byte{1})
			}
			_, got := p.defaultLiteralConstructor(CallExpr{Scope: 1}, arg, 10)
			if got != tc.want {
				t.Fatalf("constructor applicable = %t, want %t", got, tc.want)
			}
		})
	}
}
