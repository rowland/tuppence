package ir

import (
	"slices"
	"testing"

	"github.com/rowland/tuppence/tup/ast"
	"github.com/rowland/tuppence/tup/parse"
	"github.com/rowland/tuppence/tup/source"
)

func TestGenericFieldChainChecksEachHop(t *testing.T) {
	program := buildParsedSignatureTestProgram(t, "get[u, t] = fn(a: t) u { a.b.c }\ncombine[u, t] = fn(a: t) u { a.b.c + a.b.c }\n")
	f := program.Functions[0]
	program.Declarations = append(program.Declarations, Declaration{ID: 100, Scope: 1, Name: "Item", Kind: DeclType, Origin: testOrigin()})
	program.Types = append(program.Types,
		Type{ID: 100, Name: "Item", Kind: TypeNominal, Declaration: 100, HomeModule: 1, Origin: testOrigin()},
		Type{ID: 101, Kind: TypeTuple, ElementNames: []string{"other", "c"}, Elements: []TypeID{100, 100}, Origin: testOrigin()},
		Type{ID: 102, Kind: TypeTuple, ElementNames: []string{"b"}, Elements: []TypeID{101}, Origin: testOrigin()},
		Type{ID: 103, Kind: TypeTuple, ElementNames: []string{"other"}, Elements: []TypeID{100}, Origin: testOrigin()},
		Type{ID: 104, Kind: TypeTuple, ElementNames: []string{"b"}, Elements: []TypeID{103}, Origin: testOrigin()},
		Type{ID: 105, Kind: TypeAny, Origin: testOrigin()},
		Type{ID: 106, Kind: TypeTuple, ElementNames: []string{"b"}, Elements: []TypeID{105}, Origin: testOrigin()},
	)
	if !program.Valid() || len(f.FieldRequirements) != 2 {
		t.Fatalf("invalid fixture:\n%s", program.Dump())
	}
	call := CallExpr{ID: 1, Scope: 1, Name: "get", Origin: testOrigin(), Arguments: []CallArgument{{Type: 102}}}
	got := program.FindCallCandidatesWithResolution(call)
	want := []FieldProjectionEvidence{{Candidate: f.ID, Receiver: 102, Type: 101}, {Candidate: f.ID, Receiver: 101, Slot: 1, Type: 100, ResultBinder: f.Result}}
	if !slices.Equal(got.Functions, []FunctionID{f.ID}) || !slices.Equal(got.FieldEvidence, want) || len(got.GenericBindings) != 1 ||
		got.GenericBindings[0].Deferred || !slices.Equal(got.GenericBindings[0].TypeArguments, []TypeID{100, 102}) {
		t.Fatalf("want two projections and a complete substitution: %+v", got)
	}
	combined := program.Functions[1]
	addition := call
	addition.Name = "combine"
	got = program.FindCallCandidatesWithResolution(addition)
	if len(got.Functions) != 0 || len(got.FieldEvidence) != 0 || len(got.RequirementFailures) != 1 ||
		got.RequirementFailures[0].Diagnostic.Code != "GENERIC_OPERATION_MISSING" || got.RequirementFailures[0].RequiredAt.Primary != combined.Requirements[0].Origin.Primary {
		t.Fatalf("the projected Item must be checked for addition before lookup succeeds: %+v", got)
	}
	program.Declarations = append(program.Declarations, Declaration{ID: 108, Scope: 1, Name: "add", Kind: DeclFunction, Origin: testOrigin()})
	program.Functions = append(program.Functions, Function{ID: 108, Declaration: 108, Effect: EffectPure, Result: 100, Origin: testOrigin(),
		Parameters: []FunctionParameter{{Name: "left", Type: 100}, {Name: "right", Type: 100}}})
	got = program.FindCallCandidatesWithResolution(addition)
	if !slices.Equal(got.Functions, []FunctionID{combined.ID}) || len(got.FieldEvidence) != 2 || len(got.RequirementFailures) != 0 ||
		!slices.Equal(got.OperationEvidence, []GenericOperationEvidence{{Candidate: combined.ID, Operation: 108}}) {
		t.Fatalf("the concrete addition should satisfy the projected requirement: %+v", got)
	}
	for hop, receiver := range []TypeID{103, 104} {
		call.Arguments[0].Type = receiver
		got := program.FindCallCandidatesWithResolution(call)
		if len(got.Functions) != 0 || len(got.FieldEvidence) != 0 || len(got.GenericBindings) != 0 || len(got.RequirementFailures) != 1 {
			t.Fatalf("hop %d should reject without publishing partial evidence: %+v", hop, got)
		}
		failure := got.RequirementFailures[0]
		if failure.Diagnostic.Code != "GENERIC_FIELD_MISSING" || failure.Diagnostic.Origin.Primary != call.Origin.Primary || failure.RequiredAt.Primary != f.FieldRequirements[hop].Origin.Primary {
			t.Fatalf("incorrect provenance for hop %d: %+v", hop, failure)
		}
	}
	call.Arguments[0].Type = 106
	got = program.FindCallCandidatesWithResolution(call)
	if !slices.Equal(got.Functions, []FunctionID{f.ID}) || len(got.RequirementFailures) != 0 || len(got.FieldEvidence) != 1 || got.FieldEvidence[0].Type != 105 || len(got.GenericBindings) != 1 || !got.GenericBindings[0].Deferred {
		t.Fatalf("an open intermediate should defer its dependent hop: %+v", got)
	}
	program.Declarations = append(program.Declarations, Declaration{ID: 107, Scope: 1, Name: "get", Kind: DeclFunction, Origin: testOrigin()})
	program.Functions = append(program.Functions, Function{ID: 107, Declaration: 107, Any: true, Effect: EffectPure, Origin: testOrigin(), Parameters: []FunctionParameter{{Name: "a", Type: 105}}})
	call.Arguments[0].Type = 104 // First hop works, second is missing.
	got = program.FindCallCandidatesWithResolution(call)
	if !slices.Equal(got.Functions, []FunctionID{107}) || len(got.RequirementFailures) != 0 || len(got.FieldEvidence) != 0 || len(got.GenericBindings) != 0 {
		t.Fatalf("fallback must discard the rejected chain's evidence and diagnostic: %+v", got)
	}
}

func TestGenericFieldRequirementChecksConcreteTuple(t *testing.T) {
	const input = `Row = type (other: Item, id: Item)
Wrong = type (other: Item)
Ordinal = type (Item)
get[u, t] = fn(v: t) u { v.id }
same[t] = fn(v: t) t { v.id }
`
	module, err := parse.Module(source.NewSource([]byte(input), "main.tup"), ast.NewModule("main"))
	if err != nil {
		t.Fatal(err)
	}
	program, invalid := BuildIndexedProgram([]string{"main.tup"}, CompilationTarget{OS: "linux", Architecture: "amd64", PrimaryPath: "main"}, PrologConfig{})
	program.Declarations = append(program.Declarations, Declaration{ID: 1, Name: "Item", Kind: DeclType, Scope: 1, Origin: testOrigin()})
	program.Scopes[1].Entries = append(program.Scopes[1].Entries, ScopeEntry{Name: "Item", Declaration: 1})
	program.Types = append(program.Types, Type{ID: 1, Name: "Item", Kind: TypeNominal, Declaration: 1, HomeModule: 1, Origin: testOrigin()})
	loaded, report := CompileParsedModuleTypeDeclarations(&program, module, 1, 1, program.SourceFiles, 1, nil)
	installed, diagnostics := CompileParsedModuleFunctionDeclarations(&program, module, 1, 1, program.SourceFiles, nextDeclarationID(program.Declarations))
	if len(invalid) != 0 || !loaded || len(report.Diagnostics) != 0 || !installed || len(diagnostics) != 0 || len(program.Functions) != 5 || !program.Valid() {
		t.Fatalf("invalid fixture:\n%s", program.Dump())
	}
	var get, same Function
	getIndex := -1
	for index, function := range program.Functions {
		declaration, ok := program.Declarations.Find(function.Declaration)
		if !ok {
			continue
		}
		switch declaration.Name {
		case "get":
			get = function
			getIndex = index
		case "same":
			same = function
		}
	}
	if !get.ID.Valid() || !same.ID.Valid() {
		t.Fatalf("missing parsed generic functions: get=%+v same=%+v", get, same)
	}
	call := CallExpr{ID: 1, Scope: 1, Name: "get", Origin: Origin{Primary: Span{File: 1, Start: 150, End: 158}}, Arguments: []CallArgument{{Type: 2}}}
	found := program.FindCallCandidatesWithResolution(call)
	want := FieldProjectionEvidence{Candidate: get.ID, Receiver: 2, Slot: 1, Type: 1, ResultBinder: get.Result}
	if !slices.Equal(found.Functions, []FunctionID{get.ID}) || !slices.Equal(found.FieldEvidence, []FieldProjectionEvidence{want}) || len(found.RequirementFailures) != 0 {
		t.Fatalf("want successful projection at slot one, got %+v", found)
	}
	if len(found.GenericBindings) != 1 || found.GenericBindings[0].Candidate != get.ID || found.GenericBindings[0].Deferred ||
		!slices.Equal(found.GenericBindings[0].TypeArguments, []TypeID{1, 2}) {
		t.Fatalf("want a merged substitution in declaration order [Item, Row], got %+v", found.GenericBindings)
	}
	if arguments, ok := program.BindGenericCallArguments(call, get.ID); !ok || !arguments.Deferred ||
		!slices.Equal(arguments.TypeArguments, []TypeID{0, 2}) {
		t.Fatalf("argument-only bindings must remain separate: %+v, ok=%t", arguments, ok)
	}
	// A requirement on the projected result must see the merged substitution.
	program.Functions[getIndex].Requirements = []OperationRequirement{{Name: "add", Parameters: []TypeID{get.Result, get.Result}, Result: get.Result, Effect: EffectPure, Origin: get.FieldRequirements[0].Origin}}
	if got := program.FindCallCandidatesWithResolution(call); len(got.Functions) != 0 || len(got.GenericBindings) != 0 || len(got.RequirementFailures) != 1 || got.RequirementFailures[0].Diagnostic.Code != "GENERIC_OPERATION_MISSING" {
		t.Errorf("an operation on the projected type must not remain deferred: %+v", got)
	}
	program.Functions[getIndex] = get

	// A bound opaque result has a usable identity even in a partial snapshot.
	program.Functions[getIndex].Parameters = append(program.Functions[getIndex].Parameters, FunctionParameter{Name: "witness", Type: get.Result})
	partial := call
	partial.Arguments = []CallArgument{{Type: 2}, {Type: 1}}
	existing := want
	existing.ResultBinder = 0
	if got := program.FindCallCandidatesWithResolution(partial); !slices.Equal(got.FieldEvidence, []FieldProjectionEvidence{existing}) {
		t.Errorf("a projection must not claim to bind an already-bound result: %+v", got)
	}
	partial.Arguments[1] = CallArgument{Literal: LiteralInteger}
	if got := program.FindCallCandidatesWithResolution(partial); len(got.GenericBindings) != 1 || !got.GenericBindings[0].Deferred ||
		!slices.Equal(got.GenericBindings[0].TypeArguments, []TypeID{1, 2}) {
		t.Fatalf("filling type slots must not hide an unresolved argument: %+v", got)
	}
	partial.Arguments = []CallArgument{{Type: 2}, {Type: 99}}
	if got := program.FindCallCandidatesWithResolution(partial); len(got.Functions) != 0 || len(got.RequirementFailures) != 1 || got.RequirementFailures[0].Diagnostic.Code != "GENERIC_FIELD_TYPE_MISMATCH" {
		t.Errorf("opaque bound result should still match by identity: %+v", got)
	}
	program.Functions[getIndex] = get

	// Evidence is about the declared field, not a concrete result binding.
	program.Types = append(program.Types,
		Type{ID: 101, Kind: TypeAny, Origin: testOrigin()},
		Type{ID: 102, Kind: TypeArray, Element: 101, Origin: testOrigin()},
		Type{ID: 103, Kind: TypeArray, Element: 99, Origin: testOrigin()},
		Type{ID: 104, Kind: TypeArray, Element: 1, Origin: testOrigin()},
	)
	want.ResultBinder = 0
	for _, fieldType := range []TypeID{101, 99, 102, 103, 104} {
		program.Types[1].Elements[1] = fieldType
		want.Type = fieldType
		if fieldType == 104 {
			want.ResultBinder = get.Result
		}
		if got := program.FindCallCandidatesWithResolution(call); !slices.Equal(got.Functions, []FunctionID{get.ID}) || !slices.Equal(got.FieldEvidence, []FieldProjectionEvidence{want}) {
			t.Errorf("field type %d still has a known slot and declared identity: %+v", fieldType, got)
		}
		var applied TypeID
		if want.ResultBinder.Valid() {
			applied = fieldType
		}
		if got := program.FindCallCandidatesWithResolution(call); len(got.GenericBindings) != 1 || got.GenericBindings[0].Deferred == applied.Valid() ||
			!slices.Equal(got.GenericBindings[0].TypeArguments, []TypeID{applied, 2}) {
			t.Errorf("field type %d gave the wrong substitution: %+v", fieldType, got)
		}
	}
	program.Types[1].Elements[1] = 1

	for _, typ := range []TypeID{3, 4} {
		call.Arguments[0].Type = typ
		got := program.FindCallCandidatesWithResolution(call)
		if len(got.Functions) != 0 || len(program.FindCallCandidates(call)) != 0 || len(got.FieldEvidence) != 0 || len(got.RequirementFailures) != 1 {
			t.Fatalf("missing id must reject candidate for tuple %d: %+v", typ, got)
		}
		failure := got.RequirementFailures[0]
		if failure.Candidate != get.ID || failure.RequiredAt.Primary != get.FieldRequirements[0].Origin.Primary ||
			failure.Diagnostic.Code != "GENERIC_FIELD_MISSING" || !failure.Diagnostic.Valid() || failure.Diagnostic.Origin.Primary != call.Origin.Primary {
			t.Fatalf("wrong diagnostic provenance: %+v", failure)
		}
	}
	call.Name, call.Arguments[0].Type = "same", 2
	if got := program.FindCallCandidatesWithResolution(call); len(got.Functions) != 0 || len(got.RequirementFailures) != 1 ||
		got.RequirementFailures[0].Candidate != same.ID || got.RequirementFailures[0].Diagnostic.Code != "GENERIC_FIELD_TYPE_MISMATCH" {
		t.Fatalf("the field type must match the already-bound result: %+v", got)
	}
	program.Types = append(program.Types, Type{ID: 100, Kind: TypeAny, Origin: testOrigin()})
	program.Declarations = append(program.Declarations, Declaration{ID: 100, Scope: 1, Name: "get", Kind: DeclFunction, Origin: testOrigin()})
	program.Functions = append(program.Functions, Function{ID: 100, Declaration: 100, Any: true, Effect: EffectPure, Origin: testOrigin(), Parameters: []FunctionParameter{{Name: "v", Type: 100}}})
	call.Name, call.Arguments[0].Type = "get", 3
	if got := program.FindCallCandidatesWithResolution(call); !slices.Equal(got.Functions, []FunctionID{100}) || len(got.RequirementFailures) != 0 || len(got.GenericBindings) != 0 {
		t.Fatalf("a missing field must not hide an applicable fallback: %+v", got)
	}
	call.Arguments[0] = CallArgument{Literal: LiteralInteger}
	if got := program.FindCallCandidatesWithResolution(call); !slices.Equal(got.Functions, []FunctionID{get.ID}) || len(got.RequirementFailures) != 0 || len(got.FieldEvidence) != 0 {
		t.Fatalf("an unresolved receiver should defer projection checking: %+v", got)
	}
	program.Declarations = append(program.Declarations, Declaration{ID: 106, Scope: 1, Name: "get", Kind: DeclFunction, Origin: testOrigin()})
	program.Functions = append(program.Functions, Function{ID: 106, Declaration: 106, Effect: EffectPure, Result: 1, Origin: testOrigin(), Parameters: []FunctionParameter{{Name: "v", Type: 2}}})
	call.Arguments[0] = CallArgument{Type: 2}
	if got := program.FindCallCandidatesWithResolution(call); !slices.Equal(got.Functions, []FunctionID{106}) || len(got.GenericBindings) != 0 || len(got.FieldEvidence) != 0 {
		t.Fatalf("a lower-tier substitution must not survive selection: %+v", got)
	}
}
