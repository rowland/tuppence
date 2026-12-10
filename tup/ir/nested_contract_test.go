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
		{"covered direct call", "add", "add((v.id), v.id)", "", ""},
		{"uncovered direct call", "add", "sub(v.id, v.id) # trailing\n", `operation "sub"`, "sub(v.id, v.id)"},
		{"uncovered direct call argument", "add", "add(v.id, v.other)", `field "other"`, "v.other"},
		{"covered arbitrary member", "combineIDs", "combineIDs(v.id, v.id)", "", ""},
		{"numeric arguments in reverse order", "add", "add(1: v.id, 0: v.id)", "", ""},
		{"UFCS numeric argument", "add", "v.id.add(1: v.id)", "", ""},
		{"numeric duplicate", "add", "add(1: v.id, 1: v.id)", `operation "add"`, "add(1: v.id, 1: v.id)"},
		{"numeric named duplicate", "add", "add(1: v.id, rhs: v.id)", `operation "add"`, "add(1: v.id, rhs: v.id)"},
		{"numeric positional duplicate", "add", "add(v.id, 0: v.id)", `operation "add"`, "add(v.id, 0: v.id)"},
		{"numeric out of bounds", "add", "add(2: v.id, 0: v.id)", `operation "add"`, "add(2: v.id, 0: v.id)"},
		{"numeric overflow", "add", "add(184467440737095516160: v.id, 0: v.id)", "cannot check this body", ""},
		{"UFCS numeric receiver duplicate", "add", "v.id.add(0: v.id)", `operation "add"`, "v.id.add(0: v.id)"},
		{"named arguments in reverse order", "add", "add(rhs: v.id, lhs: v.id)", "", ""},
		{"positional prefix and named suffix", "add", "add(v.id, rhs: v.id)", "", ""},
		{"unknown label", "add", "add(rhs: v.id, extra: v.id)", `operation "add"`, "add(rhs: v.id, extra: v.id)"},
		{"duplicate label", "add", "add(rhs: v.id, rhs: v.id)", `operation "add"`, "add(rhs: v.id, rhs: v.id)"},
		{"duplicate positional slot", "add", "add(v.id, lhs: v.id)", `operation "add"`, "add(v.id, lhs: v.id)"},
		{"named operands preserve source order", "add", "add(rhs: v.first, lhs: v.second)", `field "first"`, "v.first"},
		{"covered UFCS", "add", "(v.id).add(v.id)", "", ""},
		{"UFCS selector can share the formal name", "v", "v.id.v(v.id)", "", ""},
		{"covered UFCS with named argument", "add", "v.id.add(rhs: v.id)", "", ""},
		{"UFCS cannot name the receiver slot again", "add", "v.id.add(lhs: v.id)", `operation "add"`, "v.id.add(lhs: v.id)"},
		{"uncovered UFCS operation", "add", "v.id.sub(v.id) # trailing\n", `operation "sub"`, "v.id.sub(v.id)"},
		{"UFCS checks receiver before argument", "add", "v.first.add(v.second)", `field "first"`, "v.first"},
		{"qualified call is not UFCS on the field", "add", "other.id.add(v.id)", "cannot check this body", ""},
		{"UFCS partial application is not a binary call", "add", "v.id.add(v.id, *)", "cannot check this body", ""},
		{"partial application is not a binary call", "add", "add(v.id, v.id, *)", "cannot check this body", ""},
		{"receiver shadows member name", "v", "v(v.id, v.id)", "cannot check this body", ""},
	} {
		t.Run(test.name, func(t *testing.T) {
			input := "Arithmetic[x] = contract(\n  " + test.member + "[x] = fn(lhs: x, rhs: x) x\n)\nHasID = contract(\n  id[a]: Arithmetic[a]\n)\ncombine[HasID] = fn(v: HasID) _ { return " + test.body + " }\n"
			module, err := parse.Module(source.NewSource([]byte(input), "main.tup"), ast.NewModule("main"))
			if err != nil {
				t.Fatal(err)
			}
			p, report, invalid := BuildIndexedProgramWithParsedModulesReport([]string{"main.tup"}, CompilationTarget{OS: "linux", Architecture: "amd64", PrimaryPath: "main"}, PrologConfig{}, map[ModuleID]*ast.Module{1: module}, nil)
			if len(invalid) != 0 || !p.Valid() {
				t.Fatalf("invalid snapshot: %v\n%s", invalid, p.Dump())
			}
			if test.missing != "" {
				code := "GENERIC_CONTRACT_BODY_UNSUPPORTED"
				if test.use != "" {
					code = "GENERIC_CONTRACT_UNCOVERED"
				}
				if len(p.Functions) != 0 || len(report.Diagnostics) != 1 || report.Diagnostics[0].Code != code || !strings.Contains(report.Diagnostics[0].Message, test.missing) {
					t.Fatalf("want a definition-site error for %s:\n%s", test.missing, p.Dump())
				}
				if test.use != "" {
					start := uint32(strings.Index(input, test.use))
					want := Span{File: 1, Start: start, End: start + uint32(len(test.use))}
					if report.Diagnostics[0].Origin.Primary != want {
						t.Fatalf("want span %+v for %q, got %+v", want, test.use, report.Diagnostics[0].Origin.Primary)
					}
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

func TestNestedFieldContractRejectsFloatLabel(t *testing.T) {
	input := "Arithmetic[x] = contract(\n add[x] = fn(lhs: x, rhs: x) x\n)\nHasID = contract(\n id[a]: Arithmetic[a]\n)\ncombine[HasID] = fn(v: HasID) _ { add(1.0: v.id, 0: v.id) }\n"
	_, err := parse.Module(source.NewSource([]byte(input), "main.tup"), ast.NewModule("main"))
	if err == nil {
		t.Fatal("float argument label must not parse")
	}
}

func TestDirectFieldContractCallStaysWithinSupportedScope(t *testing.T) {
	for _, test := range []struct{ name, fieldType, result string }{
		{"unconstrained field", "a", "_"},
		{"explicit result", "Addable[a]", "HasID"},
	} {
		t.Run(test.name, func(t *testing.T) {
			const prefix = "Addable[a] = contract(\n  add[a] = fn(a, a) a\n)\n"
			input := prefix + "HasID = contract(\n  id[a]: " + test.fieldType + "\n)\nget[HasID] = fn(v: HasID) " + test.result + " { add(v.id, v.id) }\n"
			module, err := parse.Module(source.NewSource([]byte(input), "main.tup"), ast.NewModule("main"))
			if err != nil {
				t.Fatal(err)
			}
			p, report, invalid := BuildIndexedProgramWithParsedModulesReport([]string{"main.tup"}, CompilationTarget{OS: "linux", Architecture: "amd64", PrimaryPath: "main"}, PrologConfig{}, map[ModuleID]*ast.Module{1: module}, nil)
			if len(invalid) != 0 || len(p.Functions) != 0 || len(report.Diagnostics) != 1 || report.Diagnostics[0].Code != "GENERIC_CONTRACT_BODY_UNSUPPORTED" {
				t.Fatalf("expected the direct-call body to remain unsupported:\n%s", p.Dump())
			}
		})
	}
}

func TestNestedFieldContractChecksProjectedOperation(t *testing.T) {
	for _, body := range []string{"v.id", "v.id + v.id", "add(v.id, v.id)", "add(rhs: v.id, lhs: v.id)", "add(1: v.id, 0: v.id)", "v.id.add(v.id)", "v.id.add(rhs: v.id)", "v.id.add(1: v.id)"} {
		t.Run(body, func(t *testing.T) { checkNestedFieldContractCall(t, body) })
	}
}

func checkNestedFieldContractCall(t *testing.T, body string) {
	t.Helper()
	input := "HasAddableID = contract(\n  id[a]: Addable[a]\n)\nget[HasAddableID] = fn(v: HasAddableID) _ { " + body + " }\nAddable[x] = contract(\n  add[x] = fn(lhs: x, rhs: x) x\n)\n"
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
