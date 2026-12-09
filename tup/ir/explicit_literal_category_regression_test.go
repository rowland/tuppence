package ir

import "testing"

func TestExplicitConstructorRejectsWrongLiteralCategory(t *testing.T) {
	p := IndexedProgram{
		Modules:      ModuleTable{{ID: 1, Name: "main", Files: []FileID{1}, Origin: testOrigin()}},
		SourceFiles:  SourceFileTable{{ID: 1, Path: "test.tup", Module: ModuleFileName{ModuleName: "main"}}},
		Declarations: DeclarationTable{{ID: 20, Scope: 1, Name: "Word", Kind: DeclType, Origin: testOrigin()}, {ID: 21, Scope: 1, Name: "new", Kind: DeclFunction, OwnerType: 20, Origin: testOrigin()}},
		Types:        TypeTable{{ID: 20, Name: "Word", Kind: TypeNominal, Declaration: 20, HomeModule: 1, Origin: testOrigin()}},
		Functions:    FunctionTable{{ID: 1, Declaration: 21, Parameters: []FunctionParameter{{Storage: StorageI8}}, Result: 20, Storage: StorageI8, Effect: EffectPure, Origin: testOrigin()}},
		Scopes:       ScopeTable{{ID: 0x80000001, Module: 1, Kind: ScopeProlog, Origin: testOrigin()}, {ID: 1, Parent: 0x80000001, Module: 1, Kind: ScopeModule, Initial: true, Entries: []ScopeEntry{{Name: "Word", Declaration: 20}, {Name: "new", Declaration: 21}}, Origin: testOrigin()}},
	}
	if !p.Valid() {
		t.Fatal("invalid fixture")
	}
	arg := CallArgument{Literal: LiteralFloat}
	for _, call := range []CallExpr{{ID: 1, Scope: 1, Name: "Word", Arguments: []CallArgument{arg}, Origin: testOrigin()}, {ID: 2, Scope: 1, Qualifier: "Word", Name: "new", Arguments: []CallArgument{arg}, Origin: testOrigin()}} {
		if ids := p.FindCallCandidates(call); len(ids) != 0 {
			t.Errorf("%s.%s: unexpected candidates %v", call.Qualifier, call.Name, ids)
		}
		if _, ok := p.ResolveCallPlan(call, 1); ok {
			t.Errorf("%s.%s: unexpected plan", call.Qualifier, call.Name)
		}
	}

	for _, arg := range []CallArgument{
		{Literal: LiteralInteger, LiteralApplicability: IntegerLiteralApplicabilityForMagnitude([]byte{128})},
		{Literal: LiteralInteger, LiteralNegated: true, LiteralApplicability: IntegerLiteralApplicabilityForMagnitude([]byte{129})},
	} {
		for _, call := range []CallExpr{{ID: 1, Scope: 1, Name: "Word", Arguments: []CallArgument{arg}, Origin: testOrigin()}, {ID: 2, Scope: 1, Qualifier: "Word", Name: "new", Arguments: []CallArgument{arg}, Origin: testOrigin()}} {
			if ids := p.FindCallCandidates(call); len(ids) != 0 {
				t.Errorf("out-of-range candidates %v", ids)
			}
			if _, ok := p.ResolveCallPlan(call, 1); ok {
				t.Error("out-of-range plan")
			}
		}
	}

	// Exercise the same mapping with named arguments and storage overloads.
	p.Functions[0].Parameters[0].Name = "value"
	p.Declarations = append(p.Declarations, Declaration{ID: 22, Scope: 1, Name: "new", Kind: DeclFunction, OwnerType: 20, Origin: testOrigin()})
	p.Functions = append(p.Functions, Function{ID: 2, Declaration: 22, Parameters: []FunctionParameter{{Name: "value", Storage: StorageF32}}, Result: 20, Storage: StorageF32, Effect: EffectPure, Origin: testOrigin()})
	p.Scopes[1].Entries = append(p.Scopes[1].Entries, ScopeEntry{Name: "new", Declaration: 22})
	if !p.Valid() {
		t.Fatal("invalid overload fixture")
	}
	for _, tc := range []struct {
		name     string
		argument CallArgument
		want     FunctionID
	}{
		{"float", CallArgument{Name: "value", Literal: LiteralFloat}, 2},
		{"integer prefers integer", CallArgument{Name: "value", Literal: LiteralInteger, LiteralApplicability: IntegerLiteralApplicabilityForMagnitude([]byte{127})}, 1},
		{"integer outside signed range", CallArgument{Name: "value", Literal: LiteralInteger, LiteralApplicability: IntegerLiteralApplicabilityForMagnitude([]byte{128})}, 2},
		{"negative signed boundary", CallArgument{Name: "value", Literal: LiteralInteger, LiteralNegated: true, LiteralApplicability: IntegerLiteralApplicabilityForMagnitude([]byte{128})}, 1},
		{"negative outside signed range", CallArgument{Name: "value", Literal: LiteralInteger, LiteralNegated: true, LiteralApplicability: IntegerLiteralApplicabilityForMagnitude([]byte{129})}, 2},
	} {
		t.Run(tc.name, func(t *testing.T) {
			for _, call := range []CallExpr{{ID: 1, Scope: 1, Name: "Word", Arguments: []CallArgument{tc.argument}, Origin: testOrigin()}, {ID: 2, Scope: 1, Qualifier: "Word", Name: "new", Arguments: []CallArgument{tc.argument}, Origin: testOrigin()}} {
				ids := p.FindCallCandidates(call)
				if len(ids) != 1 || ids[0] != tc.want {
					t.Errorf("%s.%s: candidates %v, want %v", call.Qualifier, call.Name, ids, tc.want)
				}
				if plan, ok := p.ResolveCallPlan(call, tc.want); !ok || len(plan.Arguments) != 1 || plan.Arguments[0].Storage != p.Functions[tc.want-1].Storage {
					t.Errorf("%s.%s: plan %#v ok %v", call.Qualifier, call.Name, plan, ok)
				}
			}
		})
	}
}
