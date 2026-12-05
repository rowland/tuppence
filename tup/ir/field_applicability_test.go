package ir

import (
	"slices"
	"testing"

	"github.com/rowland/tuppence/tup/ast"
	"github.com/rowland/tuppence/tup/parse"
	"github.com/rowland/tuppence/tup/source"
)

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
	program.Types = append(program.Types, Type{ID: 1, Name: "Item", Kind: TypeNominal, Declaration: 1, HomeModule: 1, Origin: testOrigin()})
	loaded, report := CompileParsedModuleTypeDeclarations(&program, module, 1, 1, program.SourceFiles, 1, nil)
	installed, diagnostics := CompileParsedModuleFunctionDeclarations(&program, module, 1, 1, program.SourceFiles, nextDeclarationID(program.Declarations))
	if len(invalid) != 0 || !loaded || len(report.Diagnostics) != 0 || !installed || len(diagnostics) != 0 || len(program.Functions) != 2 || !program.Valid() {
		t.Fatalf("invalid fixture:\n%s", program.Dump())
	}
	get, same := program.Functions[0], program.Functions[1]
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
	program.Functions[0].Requirements = []OperationRequirement{{Name: "add", Parameters: []TypeID{get.Result, get.Result}, Result: get.Result, Effect: EffectPure, Origin: get.FieldRequirements[0].Origin}}
	if got := program.FindCallCandidatesWithResolution(call); len(got.Functions) != 0 || len(got.GenericBindings) != 0 || len(got.RequirementFailures) != 1 || got.RequirementFailures[0].Diagnostic.Code != "GENERIC_OPERATION_MISSING" {
		t.Errorf("an operation on the projected type must not remain deferred: %+v", got)
	}
	program.Functions[0] = get

	// A bound opaque result has a usable identity even in a partial snapshot.
	program.Functions[0].Parameters = append(program.Functions[0].Parameters, FunctionParameter{Name: "witness", Type: get.Result})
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
	program.Functions[0] = get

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
