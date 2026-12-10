package ir

import (
	"slices"
	"testing"
)

func numericArg(n int, typ TypeID) CallArgument { return CallArgument{Ordinal: &n, Type: typ} }

func TestNumericOverloadCandidatesAndPlans(t *testing.T) {
	p := IndexedProgram{
		Declarations: DeclarationTable{{ID: 1, Scope: 1, Name: "f", Kind: DeclFunction, Origin: testOrigin()}, {ID: 2, Scope: 1, Name: "f", Kind: DeclFunction, Origin: testOrigin()}},
		Functions:    FunctionTable{{ID: 1, Declaration: 1, Effect: EffectPure, Origin: testOrigin(), Parameters: []FunctionParameter{{Name: "a", Type: 10}}}, {ID: 2, Declaration: 2, Effect: EffectPure, Origin: testOrigin(), Parameters: []FunctionParameter{{Name: "x", Type: 10, Default: 1}, {Name: "a", Type: 11, Default: 2}}}},
		Defaults:     DefaultTable{{ID: 1, Expression: 1, Scope: 1, Origin: testOrigin()}, {ID: 2, Expression: 2, Scope: 1, Origin: testOrigin()}},
		Scopes:       ScopeTable{{ID: 1, Module: 1, Kind: ScopeModule, Origin: testOrigin()}},
	}
	call := CallExpr{ID: 1, Scope: 1, Name: "f", Origin: testOrigin(), Arguments: []CallArgument{numericArg(0, 10)}}
	if got := p.FindCallCandidates(call); !slices.Equal(got, []FunctionID{1}) {
		t.Fatalf("exact arity should beat default: %v", got)
	}
	call.Arguments = []CallArgument{numericArg(1, 11)}
	if got := p.FindCallCandidates(call); !slices.Equal(got, []FunctionID{2}) {
		t.Fatalf("ordinal must be checked against each candidate: %v", got)
	}
	plan, ok := p.ResolveCallPlan(call, 2)
	if !ok || len(plan.Arguments) != 1 || plan.Arguments[0].Parameter != 1 || len(plan.Defaults) != 1 || plan.Defaults[0].Parameter != 0 {
		t.Fatalf("plan: %+v %v", plan, ok)
	}
	call.Arguments = []CallArgument{{Name: "a", Type: 11}}
	if got := p.FindCallCandidates(call); !slices.Equal(got, []FunctionID{2}) {
		t.Fatalf("candidate-specific named label: %v", got)
	}
}

func TestNumericCallValidationAndCurryPlan(t *testing.T) {
	p := IndexedProgram{Declarations: DeclarationTable{{ID: 1, Scope: 1, Name: "f", Kind: DeclFunction, Origin: testOrigin()}}, Functions: FunctionTable{{ID: 1, Declaration: 1, Effect: EffectPure, Origin: testOrigin(), Parameters: []FunctionParameter{{Name: "a", Type: 10}, {Name: "b", Type: 11}, {Name: "c", Type: 12}}}}, Scopes: ScopeTable{{ID: 1, Module: 1, Kind: ScopeModule, Origin: testOrigin()}}}
	call := CallExpr{ID: 1, Scope: 1, Name: "f", Origin: testOrigin(), Curry: true, Arguments: []CallArgument{numericArg(2, 12), numericArg(0, 10)}}
	if !call.Valid() || !slices.Equal(p.FindCallCandidates(call), []FunctionID{1}) {
		t.Fatalf("curry candidate: %+v", call)
	}
	plan, ok := p.ResolveCallPlan(call, 1)
	if !ok || len(plan.Arguments) != 2 || plan.Arguments[0].Parameter != 2 || plan.Arguments[1].Parameter != 0 || len(plan.Defaults) != 0 {
		t.Fatalf("source order/curry plan: %+v %v", plan, ok)
	}
	cases := []struct {
		name  string
		args  []CallArgument
		valid bool
	}{
		{"alias collision", []CallArgument{numericArg(0, 10), {Name: "a", Type: 10}}, true},
		{"positional overlap", []CallArgument{{Type: 10}, numericArg(0, 10)}, true},
		{"out of range", []CallArgument{numericArg(3, 10)}, true},
		{"negative", []CallArgument{numericArg(-1, 10)}, false},
		{"positional after zero", []CallArgument{numericArg(0, 10), {Type: 11}}, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			call.Arguments = tc.args
			if got := call.Valid(); got != tc.valid {
				t.Fatalf("Valid=%v", got)
			}
			if got := p.FindCallCandidates(call); len(got) != 0 {
				t.Fatalf("candidates: %v", got)
			}
			if plan, ok := p.ResolveCallPlan(call, 1); ok {
				t.Fatalf("unexpected plan: %+v", plan)
			}
		})
	}
}

func TestMalformedNumericLabelsRejectedByResolution(t *testing.T) {
	ordinary := IndexedProgram{Declarations: DeclarationTable{{ID: 1, Scope: 1, Name: "f", Kind: DeclFunction, Origin: testOrigin()}}, Functions: FunctionTable{{ID: 1, Declaration: 1, Effect: EffectPure, Origin: testOrigin(), Parameters: []FunctionParameter{{Name: "a", Type: 100}, {Name: "b", Type: 100}}}}, Scopes: ScopeTable{{ID: 1, Module: 1, Kind: ScopeModule, Origin: testOrigin()}}}
	generic := genericCallBindingFixture(t)
	one := 1
	for _, fixture := range []struct {
		name     string
		program  IndexedProgram
		function FunctionID
		callName string
	}{
		{"ordinary", ordinary, 1, "f"},
		{"generic", generic, generic.Functions[0].ID, "pick"},
	} {
		for _, tc := range []struct {
			name string
			args []CallArgument
		}{
			{"positional after ordinal", []CallArgument{numericArg(1, 100), {Type: 100}}},
			{"name and ordinal", []CallArgument{{Type: 100}, {Name: "other", Ordinal: &one, Type: 100}}},
		} {
			t.Run(fixture.name+"/"+tc.name, func(t *testing.T) {
				call := CallExpr{ID: 1, Scope: 1, Name: fixture.callName, Origin: testOrigin(), Curry: true, Arguments: tc.args}
				if call.Valid() {
					t.Error("malformed call is valid")
				}
				if got := fixture.program.FindCallCandidates(call); len(got) != 0 {
					t.Errorf("candidates: %v", got)
				}
				if plan, ok := fixture.program.ResolveCallPlan(call, fixture.function); ok {
					t.Errorf("plan: %+v", plan)
				}
			})
		}
	}
}

func TestNumericGenericBindingCandidatePlanConsistency(t *testing.T) {
	p := genericCallBindingFixture(t)
	f := p.Functions[0].ID
	call := CallExpr{ID: 1, Scope: 1, Name: "pick", Origin: testOrigin(), Arguments: []CallArgument{numericArg(2, 101), numericArg(1, 100), numericArg(0, 100)}}
	bindings, ok := p.BindGenericCallArguments(call, f)
	if !ok || bindings.Deferred || !slices.Equal(bindings.TypeArguments, []TypeID{100, 101}) {
		t.Fatalf("bindings %+v %v", bindings, ok)
	}
	result := p.FindCallCandidatesWithResolution(call)
	if !slices.Equal(result.Functions, []FunctionID{f}) || len(result.GenericBindings) != 1 || !slices.Equal(result.GenericBindings[0].TypeArguments, bindings.TypeArguments) {
		t.Fatalf("candidates %+v", result)
	}
	plan, ok := p.ResolveCallPlan(call, f)
	if !ok || len(plan.Arguments) != 3 || plan.Arguments[0].Parameter != 2 || plan.Arguments[1].Parameter != 1 || plan.Arguments[2].Parameter != 0 {
		t.Fatalf("plan %+v %v", plan, ok)
	}
	call.Arguments[1].Type = 101
	if _, ok := p.BindGenericCallArguments(call, f); ok {
		t.Fatal("conflicting generic binding accepted")
	}
	if slices.Contains(p.FindCallCandidates(call), f) {
		t.Fatal("conflicting generic candidate accepted")
	}
	if plan, ok := p.ResolveCallPlan(call, f); ok {
		t.Fatalf("conflicting generic plan %+v", plan)
	}
}
