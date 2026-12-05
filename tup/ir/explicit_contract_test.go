package ir

import (
	"strings"
	"testing"

	"github.com/rowland/tuppence/tup/ast"
	"github.com/rowland/tuppence/tup/parse"
	"github.com/rowland/tuppence/tup/source"
)

func TestExplicitOperationBoundChecksGenericBody(t *testing.T) {
	for _, test := range []struct{ member, extra, body, code string }{
		{"add", "", "v + v", ""},
		{"add", "  sub[a] = fn(a, a) a\n", "v + v", ""},
		{"sub", "", "v + v", "GENERIC_CONTRACT_UNCOVERED"},
		{"add", "", "v.id", "GENERIC_CONTRACT_UNCOVERED"},
		{"add", "", "other(v)", "GENERIC_CONTRACT_BODY_UNSUPPORTED"},
	} {
		t.Run(test.member+test.extra+test.body, func(t *testing.T) {
			text := "double[Bound] = fn(v: Bound) Bound { " + test.body + " }\nBound[a] = contract(\n  " + test.member + "[a] = fn(a, a) a\n" + test.extra + ")\n"
			mod, err := parse.Module(source.NewSource([]byte(text), "main.tup"), ast.NewModule("main"))
			if err != nil {
				t.Fatal(err)
			}
			p, report, invalid := BuildIndexedProgramWithParsedModulesReport([]string{"main.tup"}, CompilationTarget{OS: "linux", Architecture: "amd64", PrimaryPath: "main"}, PrologConfig{}, map[ModuleID]*ast.Module{1: mod}, nil)
			if len(invalid) != 0 || !p.Valid() {
				t.Fatalf("invalid snapshot: %v\n%s", invalid, p.Dump())
			}
			if test.code != "" {
				start := uint32(strings.Index(text, test.body))
				if len(p.Functions) != 0 || len(report.Diagnostics) != 1 || report.Diagnostics[0].Code != test.code || test.code == "GENERIC_CONTRACT_UNCOVERED" && report.Diagnostics[0].Origin.Primary != (Span{File: 1, Start: start, End: start + uint32(len(test.body))}) {
					t.Fatalf("expected %s at the body use:\n%s", test.code, p.Dump())
				}
				return
			}
			if len(report.Diagnostics) != 0 || len(p.Functions) != 1 {
				t.Fatalf("expected bound function:\n%s", p.Dump())
			}
			f := p.Functions[0]
			count := 1
			if test.extra != "" {
				count++
			}
			if !f.Generic || len(f.Requirements) != count || len(p.EffectiveGenericContracts(f.ID)) != 1 || f.Requirements[0].Origin.Primary.Start != uint32(strings.Index(text, test.member+"[a]")) {
				t.Fatalf("want declared effective contract:\n%s", p.Dump())
			}
			p.Types = append(p.Types, Type{ID: 99, Kind: TypeTuple, Elements: []TypeID{}, Origin: f.Origin})
			structuralCall := CallExpr{ID: 1, Scope: 1, Name: "double", Arguments: []CallArgument{{Type: 99}}, Origin: testOrigin()}
			if got := p.FindCallCandidatesWithResolution(structuralCall); len(got.Functions) != 0 || len(got.RequirementFailures) != 1 || got.RequirementFailures[0].Diagnostic.Code != "GENERIC_OPERATION_MISSING" {
				t.Errorf("known structural type must not bypass the contract: %+v", got)
			}

			if test.extra != "" {
				p.Declarations = append(p.Declarations,
					Declaration{ID: 100, Name: "Number", Kind: DeclType, Scope: 1, Origin: testOrigin()},
					Declaration{ID: 101, Name: "add", Kind: DeclFunction, Scope: 1, Origin: testOrigin()})
				p.Types = append(p.Types, Type{ID: 100, Name: "Number", Kind: TypeNominal, Declaration: 100, HomeModule: 1, Origin: testOrigin()})
				p.Functions = append(p.Functions, Function{ID: 101, Declaration: 101, Effect: EffectPure, Result: 100, Origin: testOrigin(),
					Parameters: []FunctionParameter{{Name: "left", Type: 100}, {Name: "right", Type: 100}}})
				call := CallExpr{ID: 1, Scope: 1, Name: "double", Arguments: []CallArgument{{Type: 100}}, Origin: testOrigin()}
				got := p.FindCallCandidatesWithResolution(call)
				if len(got.Functions) != 0 || len(got.OperationEvidence) != 0 || len(got.RequirementFailures) != 1 ||
					got.RequirementFailures[0].Diagnostic.Code != "GENERIC_OPERATION_MISSING" || got.RequirementFailures[0].RequiredAt.Primary != f.Requirements[1].Origin.Primary {
					t.Fatalf("unused declared operation must still be checked at the call: %+v", got)
				}
			}
		})
	}
}

func TestExplicitBoundDoesNotDropUnsupportedSelectors(t *testing.T) {
	for _, text := range []string{
		"double[a, []Bound] = fn(v: a) a { v + v }\nBound[a] = contract(\n  sub[a] = fn(a, a) a\n)\n",
		"double[a, Bound] = fn(v: a) a { v + v }\nBound[a]: contract(\n  sub[a] = fn(a, a) a\n)\n",
		"double[a, !Bound[a]] = fn(v: a) a { v + v }\nBound[a]: contract(\n  sub[a] = fn(a, a) a\n)\n",
		"double[a, !Bound(a)] = fn(v: a) a { v + v }\nBound[a]: contract(\n  sub[a] = fn(a, a) a\n)\n",
	} {
		mod, err := parse.Module(source.NewSource([]byte(text), "main.tup"), ast.NewModule("main"))
		if err != nil {
			t.Fatal(err)
		}
		p, report, _ := BuildIndexedProgramWithParsedModulesReport([]string{"main.tup"}, CompilationTarget{OS: "linux", Architecture: "amd64", PrimaryPath: "main"}, PrologConfig{}, map[ModuleID]*ast.Module{1: mod}, nil)
		if len(p.Functions) != 0 || len(report.Diagnostics) != 1 || report.Diagnostics[0].Code != "GENERIC_CONTRACT_BOUND_UNSUPPORTED" {
			t.Errorf("unsupported selector must not be ignored:\n%s", p.Dump())
		}
	}
}
