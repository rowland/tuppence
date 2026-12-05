package ir

import (
	"slices"
	"strings"
	"testing"

	"github.com/rowland/tuppence/tup/ast"
	"github.com/rowland/tuppence/tup/parse"
	"github.com/rowland/tuppence/tup/source"
)

func TestNestedFieldContractCoversBodyOperation(t *testing.T) {
	for _, test := range []struct {
		name, member, body, missing, use string
	}{
		{"covered addition", "add", "(v.id) + v.id", "", ""},
		{"covered subtraction", "sub", "v.id - v.id", "", ""},
		{"uncovered operation", "add", "v.id - v.id", `operation "sub"`, "v.id - v.id"},
		{"uncovered second field", "add", "v.id + v.other", `field "other"`, "v.other"},
	} {
		t.Run(test.name, func(t *testing.T) {
			input := "Arithmetic[x] = contract(\n  " + test.member + "[x] = fn(x, x) x\n)\nHasID = contract(\n  id[a]: Arithmetic[a]\n)\ncombine[HasID] = fn(v: HasID) _ { return " + test.body + " }\n"
			module, err := parse.Module(source.NewSource([]byte(input), "main.tup"), ast.NewModule("main"))
			if err != nil {
				t.Fatal(err)
			}
			p, report, invalid := BuildIndexedProgramWithParsedModulesReport([]string{"main.tup"}, CompilationTarget{OS: "linux", Architecture: "amd64", PrimaryPath: "main"}, PrologConfig{}, map[ModuleID]*ast.Module{1: module}, nil)
			if len(invalid) != 0 || !p.Valid() {
				t.Fatalf("invalid snapshot: %v\n%s", invalid, p.Dump())
			}
			if test.missing != "" {
				start := uint32(strings.Index(input, test.use))
				want := Span{File: 1, Start: start, End: start + uint32(len(test.use))}
				if len(p.Functions) != 0 || len(report.Diagnostics) != 1 || report.Diagnostics[0].Code != "GENERIC_CONTRACT_UNCOVERED" || report.Diagnostics[0].Origin.Primary != want || !strings.Contains(report.Diagnostics[0].Message, test.missing) {
					t.Fatalf("want a definition-site error for %s:\n%s", test.missing, p.Dump())
				}
				return
			}
			if len(report.Diagnostics) != 0 || len(p.Functions) != 1 {
				t.Fatalf("expected a valid covered body:\n%s", p.Dump())
			}
			f := p.Functions[0]
			if len(f.FieldRequirements) != 1 || f.FieldRequirements[0].Result != f.Result || len(f.Requirements) != 1 || f.Requirements[0].Name != test.member || f.Requirements[0].Result != f.Result || f.Requirements[0].Origin.Primary.Start != uint32(strings.Index(input, test.member+"[x]")) {
				t.Fatalf("expected the declared field and operation, with declaration provenance:\n%s", p.Dump())
			}
		})
	}
}

func TestNestedFieldContractChecksProjectedOperation(t *testing.T) {
	for _, body := range []string{"v.id", "v.id + v.id"} {
		t.Run(body, func(t *testing.T) { checkNestedFieldContractCall(t, body) })
	}
}

func checkNestedFieldContractCall(t *testing.T, body string) {
	t.Helper()
	input := "HasAddableID = contract(\n  id[a]: Addable[a]\n)\nget[HasAddableID] = fn(v: HasAddableID) _ { " + body + " }\nAddable[x] = contract(\n  add[x] = fn(x, x) x\n)\n"
	p := buildParsedSignatureTestProgram(t, input)
	if !p.Valid() || len(p.Functions) != 1 {
		t.Fatalf("invalid fixture:\n%s", p.Dump())
	}
	f := p.Functions[0]
	if len(f.FieldRequirements) != 1 || len(f.Requirements) != 1 || f.Requirements[0].Result != f.FieldRequirements[0].Result {
		t.Fatalf("expected operation on field term:\n%s", p.Dump())
	}
	views := p.EffectiveGenericContracts(f.ID)
	if len(views) != 1 || len(views[0].Terms) != 2 || len(views[0].Terms[0].Operations) != 0 || !slices.Equal(views[0].Terms[1].Operations, []int{0}) {
		t.Fatalf("operation must be nested under the field: %+v", views)
	}
	p.Declarations = append(p.Declarations, Declaration{ID: 100, Scope: 1, Name: "Number", Kind: DeclType, Origin: testOrigin()})
	p.Types = append(p.Types, Type{ID: 100, Kind: TypeNominal, Name: "Number", Declaration: 100, HomeModule: 1, Origin: testOrigin()}, Type{ID: 101, Kind: TypeTuple, Elements: []TypeID{100}, ElementNames: []string{"id"}, Origin: testOrigin()})
	call := CallExpr{ID: 1, Scope: 1, Name: "get", Arguments: []CallArgument{{Type: 101}}, Origin: testOrigin()}
	got := p.FindCallCandidatesWithResolution(call)
	if len(got.Functions) != 0 || len(got.FieldEvidence) != 0 || len(got.RequirementFailures) != 1 || got.RequirementFailures[0].Diagnostic.Code != "GENERIC_OPERATION_MISSING" || got.RequirementFailures[0].Diagnostic.Origin.Primary != call.Origin.Primary || got.RequirementFailures[0].RequiredAt.Primary.Start != uint32(strings.Index(input, "add[x]")) {
		t.Fatalf("want call-site diagnostic for the nested operation: %+v", got)
	}
	p.Declarations = append(p.Declarations, Declaration{ID: 102, Scope: 1, Name: "add", Kind: DeclFunction, Origin: testOrigin()})
	p.Functions = append(p.Functions, Function{ID: 102, Declaration: 102, ResultPending: true, Effect: EffectPure, Origin: testOrigin(), Parameters: []FunctionParameter{{Name: "x", Type: 100}, {Name: "y", Type: 100}}})
	got = p.FindCallCandidatesWithResolution(call)
	if !slices.Equal(got.Functions, []FunctionID{f.ID}) || len(got.OperationEvidence) != 0 || len(got.RequirementFailures) != 0 || len(got.GenericBindings) != 1 ||
		got.GenericBindings[0].ProjectedResult != 100 || !got.GenericBindings[0].Deferred {
		t.Fatalf("a known field type must not hide a pending operation check: %+v", got)
	}
	p.Functions[1].Result, p.Functions[1].ResultPending = 100, false
	got = p.FindCallCandidatesWithResolution(call)
	if !slices.Equal(got.Functions, []FunctionID{f.ID}) || !slices.Equal(got.OperationEvidence, []GenericOperationEvidence{{Candidate: f.ID, Operation: 102}}) || len(got.GenericBindings) != 1 || got.GenericBindings[0].ProjectedResult != 100 || got.GenericBindings[0].Deferred {
		t.Fatalf("want result and concrete operation evidence: %+v", got)
	}
}
