package ir

import (
	"slices"
	"testing"
)

func TestExplicitOpenFieldDeterminesResultPerCall(t *testing.T) {
	p := buildParsedSignatureTestProgram(t, "HasID = contract(\n  id[a]: a\n)\nget[HasID] = fn(v: HasID) _ { return v.id }\n")
	if !p.Valid() || len(p.Functions) != 1 {
		t.Fatalf("expected a field-bound generic:\n%s", p.Dump())
	}
	f := p.Functions[0]
	if len(f.FieldRequirements) != 1 || f.FieldRequirements[0].Result != f.Result || f.ResultPending || len(f.GenericParameters) != 1 {
		t.Fatalf("projection should fix the result term without adding a generic argument:\n%s", p.Dump())
	}
	term, ok := p.Types.Find(f.Result)
	if !ok || term.Name != "" || term.Kind != TypeProjectionTerm || term.Declaration != f.Declaration {
		t.Fatalf("want an anonymous result term, got %+v", term)
	}
	if views := p.EffectiveGenericContracts(f.ID); len(views) != 1 || views[0].Parameter != f.Parameters[0].Type || len(views[0].Terms) != 2 {
		t.Fatalf("want one contract rooted at the receiver: %+v", views)
	}
	p.Functions[0].FieldRequirements = nil
	if p.Valid() {
		t.Fatal("an anonymous result must have a field requirement that produces it")
	}
	p.Functions[0] = f
	for i, name := range []string{"Number", "Text"} {
		id := DeclID(100 + i)
		p.Declarations = append(p.Declarations, Declaration{ID: id, Scope: 1, Name: name, Kind: DeclType, Origin: testOrigin()})
		p.Types = append(p.Types, Type{ID: TypeID(id), Declaration: id, HomeModule: 1, Name: name, Kind: TypeNominal, Origin: testOrigin()})
	}
	p.Types = append(p.Types, Type{ID: 102, Kind: TypeAny, Origin: testOrigin()})
	for _, field := range []TypeID{100, 101, 102, 199} {
		p.Types = append(p.Types, Type{ID: 110, Kind: TypeTuple, Elements: []TypeID{field}, ElementNames: []string{"id"}, Origin: testOrigin()})
		call := CallExpr{ID: 1, Scope: 1, Name: "get", Arguments: []CallArgument{{Name: "v", Type: 110}}, Origin: testOrigin()}
		got := p.FindCallCandidatesWithResolution(call)
		want, deferred := field, false
		if field >= 102 {
			want, deferred = 0, true
		}
		if !slices.Equal(got.Functions, []FunctionID{f.ID}) || len(got.FieldEvidence) != 1 || got.FieldEvidence[0].Type != field || len(got.GenericBindings) != 1 ||
			!slices.Equal(got.GenericBindings[0].TypeArguments, []TypeID{110}) || got.GenericBindings[0].Deferred != deferred || got.GenericBindings[0].ProjectedResult != want {
			t.Errorf("wrong result for field %d: %+v", field, got)
		}
		p.Types = p.Types[:len(p.Types)-1]
	}
	// A projected provider result is not a known mismatch in another contract.
	caller := buildParsedSignatureTestProgram(t, "use[t] = fn(v: t) t { v }\n").Functions[0]
	caller.ID, caller.Declaration = 2, 2
	caller.Parameters = []FunctionParameter{{Name: "v", Type: 120}}
	caller.Result = 120
	caller.Requirements = []OperationRequirement{{Name: "get", Parameters: []TypeID{120}, Result: 100, Effect: EffectPure, Origin: caller.Origin}}
	p.Functions = append(p.Functions, caller)
	p.Declarations = append(p.Declarations, Declaration{ID: 2, Scope: 1, Name: "use", Kind: DeclFunction, Origin: testOrigin()})
	p.Types = append(p.Types,
		Type{ID: 120, Kind: TypeGenericParameter, Declaration: 2, Name: "t", Origin: caller.Origin},
		Type{ID: 121, Kind: TypeTuple, Elements: []TypeID{100}, ElementNames: []string{"id"}, Origin: testOrigin()})
	if !p.Valid() {
		t.Fatalf("invalid provider fixture:\n%s", p.Dump())
	}
	use := CallExpr{ID: 1, Scope: 1, Name: "use", Arguments: []CallArgument{{Type: 121}}, Origin: testOrigin()}
	if got := p.FindCallCandidatesWithResolution(use); !slices.Equal(got.Functions, []FunctionID{caller.ID}) || len(got.RequirementFailures) != 0 || len(got.OperationEvidence) != 0 {
		t.Fatalf("a provider with a projected result should defer, not report a concrete mismatch: %+v", got)
	}
	p.Types = append(p.Types, Type{ID: 110, Kind: TypeTuple, Elements: []TypeID{100}, ElementNames: []string{"other"}, Origin: testOrigin()})
	call := CallExpr{ID: 1, Scope: 1, Name: "get", Arguments: []CallArgument{{Type: 110}}, Origin: testOrigin()}
	if got := p.FindCallCandidatesWithResolution(call); len(got.Functions) != 0 || len(got.GenericBindings) != 0 || len(got.RequirementFailures) != 1 || got.RequirementFailures[0].Diagnostic.Code != "GENERIC_FIELD_MISSING" || got.RequirementFailures[0].RequiredAt.Primary != f.FieldRequirements[0].Origin.Primary {
		t.Fatalf("missing id must reject at the call: %+v", got)
	}
}
