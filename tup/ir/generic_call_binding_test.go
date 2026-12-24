package ir

import (
	"slices"
	"testing"
)

func genericCallBindingFixture(t *testing.T) IndexedProgram {
	t.Helper()
	program := buildParsedSignatureTestProgram(t, "pick[t, u] = fn(left: t, right: t, tag: u) t { left }\npick = fn(left: any, right: any, tag: any) _ { left }\n")
	for i, name := range []string{"Left", "Right"} {
		id := DeclID(100 + i)
		program.Declarations = append(program.Declarations, Declaration{ID: id, Name: name, Kind: DeclType, Scope: 1, Origin: testOrigin()})
		program.Types = append(program.Types, Type{ID: TypeID(id), Name: name, Kind: TypeNominal, Declaration: id, HomeModule: 1, Origin: testOrigin()})
	}
	if len(program.Functions) != 2 || !program.Valid() {
		t.Fatalf("expected a valid overload set:\n%s", program.Dump())
	}
	return program
}

func TestGenericCallRejectsConflictingConcreteTypes(t *testing.T) {
	program := genericCallBindingFixture(t)
	call := CallExpr{ID: 1, Scope: 1, Name: "pick", Origin: testOrigin(), Arguments: []CallArgument{
		{Type: 100}, {Name: "tag", Type: 101}, {Name: "right", Type: 100},
	}}
	if got := program.FindCallCandidatesWithResolution(call).Functions; !slices.Equal(got, []FunctionID{program.Functions[0].ID}) {
		t.Fatalf("matching repeated parameter: candidates = %v", got)
	}
	call.Arguments[2].Type = 101
	if got := program.FindCallCandidatesWithResolution(call).Functions; !slices.Equal(got, []FunctionID{program.Functions[1].ID}) {
		t.Fatalf("conflicting repeated parameter should fall through to any: candidates = %v", got)
	}
	if got, ok := program.BindGenericCallArguments(call, program.Functions[0].ID); ok || len(got.TypeArguments) != 0 {
		t.Fatalf("failed match leaked a substitution: %+v, %t", got, ok)
	}
}

func TestGenericCallBindingsUseDeclarationOrder(t *testing.T) {
	program := genericCallBindingFixture(t)
	call := CallExpr{ID: 1, Scope: 1, Name: "pick", Origin: testOrigin(), Arguments: []CallArgument{
		{Name: "tag", Type: 101}, {Name: "right", Type: 100}, {Name: "left", Type: 100},
	}}
	function := program.Functions[0].ID
	got, ok := program.BindGenericCallArguments(call, function)
	if !ok || got.Deferred || !slices.Equal(got.TypeArguments, []TypeID{100, 101}) {
		t.Fatalf("want complete [100 101] substitution: %+v, %t", got, ok)
	}
	call.Arguments[0] = CallArgument{Name: "tag", Literal: LiteralInteger}
	got, ok = program.BindGenericCallArguments(call, function)
	if !ok || !got.Deferred || !slices.Equal(got.TypeArguments, []TypeID{100, 0}) {
		t.Fatalf("want literal left unresolved: %+v, %t", got, ok)
	}
	call.Curry, call.Arguments = true, []CallArgument{{Name: "tag", Type: 101}}
	got, ok = program.BindGenericCallArguments(call, function)
	if !ok || !got.Deferred || !slices.Equal(got.TypeArguments, []TypeID{0, 101}) {
		t.Fatalf("want omitted binder left unresolved: %+v, %t", got, ok)
	}
}

func TestGenericCallConflictFallsThroughToOuterScope(t *testing.T) {
	program := genericCallBindingFixture(t)
	outer := program.Functions[1]
	program.Scopes = append(program.Scopes, Scope{ID: 2, Module: 1, Kind: ScopeBlock, Parent: 1, Origin: testOrigin()})
	program.Declarations[0].Scope = 2
	call := CallExpr{ID: 1, Scope: 2, Name: "pick", Origin: testOrigin(), Arguments: []CallArgument{
		{Type: 100}, {Type: 101}, {Type: 101},
	}}
	if got := program.FindCallCandidates(call); !slices.Equal(got, []FunctionID{outer.ID}) {
		t.Fatalf("inapplicable inner generic must not hide the outer candidate: %v", got)
	}
}

func TestGenericCallDefersStructuralMatchingEvenIfBinderIsKnown(t *testing.T) {
	program := genericCallBindingFixture(t)
	function := &program.Functions[0]
	binder := function.Parameters[0].Type
	// Union slots are now checked after binding; use a still-deferred tuple pattern.
	program.Types = append(program.Types, Type{ID: 200, Kind: TypeTuple, Elements: []TypeID{binder, binder}, Origin: testOrigin()})
	function.Parameters[1].Type = 200
	call := CallExpr{ID: 1, Scope: 1, Name: "pick", Origin: testOrigin(), Arguments: []CallArgument{
		{Type: 100}, {Type: 100}, {Type: 101},
	}}
	got, ok := program.BindGenericCallArguments(call, function.ID)
	if !ok || !got.Deferred || !slices.Equal(got.TypeArguments, []TypeID{100, 101}) {
		t.Fatalf("a complete substitution must not hide deferred structural matching: %+v, %t", got, ok)
	}
}

func TestGenericCallDoesNotTreatFixedFormalAsWildcard(t *testing.T) {
	program := genericCallBindingFixture(t)
	function := &program.Functions[0]
	function.Parameters[2].Type = 101
	call := CallExpr{ID: 1, Scope: 1, Name: "pick", Origin: testOrigin(), Arguments: []CallArgument{
		{Type: 100}, {Type: 100}, {Type: 101},
	}}
	if _, ok := program.BindGenericCallArguments(call, function.ID); !ok {
		t.Fatal("fixed formal should accept the exact concrete type")
	}
	call.Arguments[2].Type = 100
	if got := program.FindCallCandidatesWithResolution(call).Functions; !slices.Equal(got, []FunctionID{program.Functions[1].ID}) {
		t.Fatalf("fixed formal should reject a different concrete type: candidates = %v", got)
	}
	call.Arguments[2].Type = program.Functions[1].Parameters[2].Type // any
	if got, ok := program.BindGenericCallArguments(call, function.ID); ok {
		t.Fatalf("fixed formal must reject an any actual: %+v, %t", got, ok)
	}
}

func TestGenericCallDefersMissingFormalType(t *testing.T) {
	program := genericCallBindingFixture(t)
	function := &program.Functions[0]
	function.Parameters[1].Type = 200 // The formal's Type record is not available yet.
	call := CallExpr{ID: 1, Scope: 1, Name: "pick", Origin: testOrigin(), Arguments: []CallArgument{
		{Type: 100}, {Type: 101}, {Type: 101},
	}}
	got, ok := program.BindGenericCallArguments(call, function.ID)
	if !ok || !got.Deferred || !slices.Equal(got.TypeArguments, []TypeID{100, 101}) {
		t.Errorf("want complete substitution with deferred formal matching: %+v, %t", got, ok)
	}
	if got := program.FindCallCandidatesWithResolution(call).Functions; !slices.Equal(got, []FunctionID{function.ID}) {
		t.Errorf("missing formal type should not eliminate the generic candidate: %v", got)
	}
}

func TestGenericCallAnyActual(t *testing.T) {
	p := genericCallBindingFixture(t)
	fn, fallback := p.Functions[0], p.Functions[1]
	x, y := fallback.Parameters[0].Type, fallback.Parameters[1].Type
	if x == y {
		t.Fatal("need independent any rows")
	}
	for _, tc := range []struct{ left, right, want TypeID }{{x, y, x}, {y, x, y}, {x, 100, 0}, {100, y, 0}, {200, 200, 200}} {
		c := CallExpr{ID: 1, Scope: 1, Name: "pick", Origin: testOrigin(), Arguments: []CallArgument{{Type: tc.left}, {Type: tc.right}, {Type: 101}}}
		for _, q := range []IndexedProgram{p, p.Query().program} {
			got, ok := q.BindGenericCallArguments(c, fn.ID)
			winner := fn.ID
			if tc.want == 0 {
				winner = fallback.ID
				if ok {
					t.Fatal("conflicting bindings", tc, got)
				}
			} else if !ok || got.Deferred || !slices.Equal(got.TypeArguments, []TypeID{tc.want, 101}) {
				t.Fatal(tc, got)
			}
			if ids := q.FindCallCandidatesWithResolution(c).Functions; !slices.Equal(ids, []FunctionID{winner}) {
				t.Fatal(tc, ids)
			}
		}
	}
}
