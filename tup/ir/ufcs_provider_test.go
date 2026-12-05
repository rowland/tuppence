package ir

import (
	"slices"
	"testing"
)

func TestNestedUFCSProviderPrecedence(t *testing.T) {
	for _, test := range []struct {
		name, body         string
		imported, exported bool
		result             TypeID
		pending            bool
		want               FunctionID
	}{
		{"receiver module wins", "v.id.add(rhs: v.id)", true, true, 100, false, 103},
		{"direct call stays lexical", "add(v.id, v.id)", true, true, 100, false, 102},
		{"operator stays lexical", "v.id + v.id", true, true, 100, false, 102},
		{"inapplicable provider falls back", "v.id.add(v.id)", true, true, 0, false, 102},
		{"private provider falls back", "v.id.add(v.id)", true, false, 100, false, 102},
		{"unimported provider falls back", "v.id.add(v.id)", false, true, 100, false, 102},
		{"pending receiver provider defers", "v.id.add(v.id)", true, true, 0, true, 0},
	} {
		t.Run(test.name, func(t *testing.T) {
			input := "HasID = contract(\n  id[a]: Addable[a]\n)\nget[HasID] = fn(v: HasID) _ { " + test.body + " }\nAddable[x] = contract(\n  add[x] = fn(lhs: x, rhs: x) x\n)\n"
			p := buildParsedSignatureTestProgram(t, input)
			local, home := testOrigin(), Origin{Primary: Span{File: 2, Start: 0, End: 1}}
			p.Modules = append(p.Modules, Module{ID: 2, Name: "numbers", Path: "numbers", Files: []FileID{2}, Origin: home})
			p.SourceFiles = append(p.SourceFiles, SourceFile{ID: 2, Path: "numbers.tup", Module: ModuleFileName{ModuleName: "numbers"}})
			if test.imported {
				p.Modules[0].Imports = []ImportBinding{{LocalName: "numbers", Path: "numbers", Target: 2, Origin: local}}
			}
			p.Scopes = append(p.Scopes, Scope{ID: 2, Module: 2, Kind: ScopeModule, Origin: home})
			p.Declarations = append(p.Declarations,
				Declaration{ID: 100, Scope: 2, Name: "Number", Kind: DeclType, Exported: true, Origin: home},
				Declaration{ID: 102, Scope: 1, Name: "add", Kind: DeclFunction, Origin: local},
				Declaration{ID: 103, Scope: 2, Name: "add", Kind: DeclFunction, Exported: test.exported, Origin: home})
			p.Types = append(p.Types,
				Type{ID: 100, Kind: TypeNominal, Name: "Number", Declaration: 100, HomeModule: 2, Origin: home},
				Type{ID: 101, Kind: TypeTuple, Elements: []TypeID{100}, ElementNames: []string{"id"}, Origin: local})
			parameters := []FunctionParameter{{Name: "left", Type: 100}, {Name: "right", Type: 100}}
			p.Functions = append(p.Functions,
				Function{ID: 102, Declaration: 102, Parameters: parameters, Result: 100, Effect: EffectPure, Origin: local},
				Function{ID: 103, Declaration: 103, Parameters: parameters, Result: test.result, ResultPending: test.pending, Effect: EffectPure, Origin: home})
			if !p.Valid() {
				t.Fatalf("invalid fixture:\n%s", p.Dump())
			}
			id := p.Functions[0].ID
			got := p.FindCallCandidatesWithResolution(CallExpr{ID: 1, Scope: 1, Name: "get", Arguments: []CallArgument{{Type: 101}}, Origin: local})
			var evidence []GenericOperationEvidence
			if test.want.Valid() {
				evidence = []GenericOperationEvidence{{Candidate: id, Operation: test.want}}
			}
			if !slices.Equal(got.Functions, []FunctionID{id}) || !slices.Equal(got.OperationEvidence, evidence) || len(got.RequirementFailures) != 0 || len(got.GenericBindings) != 1 || got.GenericBindings[0].Deferred != test.pending {
				t.Fatalf("want provider %d (deferred=%t), got %+v", test.want, test.pending, got)
			}
		})
	}
}
