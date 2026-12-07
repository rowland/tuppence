package ir

import "testing"

func TestCallBoundaryRejectsUnspecializedGenericArguments(t *testing.T) {
	program := buildParsedSignatureTestProgram(t, "pick[t] = fn(value: t, optional: ?t) t { value }\naccept = fn(value: any) _ { value }\n")
	if len(program.Functions) != 2 || !program.Valid() {
		t.Fatalf("expected valid generic and any declarations:\n%s", program.Dump())
	}
	pick := program.Functions[0]
	for _, test := range []struct {
		name  string
		index int
	}{
		{"direct", 0},
		{"nested", 1},
	} {
		t.Run(test.name, func(t *testing.T) {
			argument := CallArgument{Type: pick.Parameters[test.index].Type}
			call := CallExpr{ID: 1, Scope: 1, Name: "accept", Arguments: []CallArgument{argument}, Origin: testOrigin()}
			candidate := program
			candidate.Calls = CallTable{call}
			if candidate.Valid() {
				t.Error("snapshot accepted a call argument containing another function's generic parameter")
			}
			if got := program.FindCallCandidates(call); len(got) != 0 {
				t.Errorf("FindCallCandidates accepted a generic argument: %v", got)
			}
			call.Name, call.Curry = "pick", true
			call.Arguments[0].Name = pick.Parameters[test.index].Name
			if plan, ok := program.ResolveCallPlan(call, pick.ID); ok {
				t.Errorf("ResolveCallPlan accepted an exact generic argument: %+v", plan)
			}
		})
	}
}

func TestGenericBindingUsesOnlySourceFormalLabels(t *testing.T) {
	p := buildParsedSignatureTestProgram(t, "named[t] = fn(arg0: t) t { arg0 }\nordinal[t] = fn(t) t { 1 }\n")
	if !p.Valid() || len(p.Functions) != 2 {
		t.Fatal(p.Dump())
	}
	for i, name := range []string{"named", "ordinal"} {
		for _, label := range []string{"", "arg0"} {
			call := CallExpr{ID: 1, Scope: 1, Name: name, Origin: testOrigin(), Arguments: []CallArgument{{Name: label, Type: 99}}}
			want := i == 0 || label == ""
			if _, ok := p.BindGenericCallArguments(call, p.Functions[i].ID); ok != want {
				t.Errorf("%s label %q: bound %t, want %t", name, label, ok, want)
			}
		}
	}
}

func TestCallQueriesPreserveOpaqueArgumentTypeIDs(t *testing.T) {
	program := buildParsedSignatureTestProgram(t, "pick = fn(value: any) _ { value }\n")
	if len(program.Functions) != 1 || !program.Valid() {
		t.Fatalf("expected a valid declaration:\n%s", program.Dump())
	}
	function := program.Functions[0]
	call := CallExpr{ID: 1, Scope: 1, Name: "pick", Arguments: []CallArgument{{Type: function.Parameters[0].Type}}, Origin: testOrigin()}
	program.Calls = CallTable{call}
	if !program.Valid() {
		t.Fatal("snapshot rejected a known nongeneric argument type")
	}

	program.Calls[0].Arguments = []CallArgument{{Type: 99}}
	if program.Valid() {
		t.Error("snapshot accepted an unknown argument type")
	}
	program.Types = nil // Simulate a partial snapshot used only for queries.
	if got := program.FindCallCandidates(call); len(got) != 1 || got[0] != function.ID {
		t.Errorf("FindCallCandidates lost the opaque argument type: %v", got)
	}
	if plan, ok := program.ResolveCallPlan(call, function.ID); !ok || len(plan.Arguments) != 1 || plan.Arguments[0].Adaptation != AdaptExact {
		t.Errorf("ResolveCallPlan rejected the opaque argument type: %+v, %t", plan, ok)
	}
}
