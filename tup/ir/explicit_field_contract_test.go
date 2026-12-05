package ir

import (
	"strings"
	"testing"

	"github.com/rowland/tuppence/tup/ast"
	"github.com/rowland/tuppence/tup/parse"
	"github.com/rowland/tuppence/tup/source"
)

func TestExplicitFieldBoundChecksBodyAndCall(t *testing.T) {
	for _, tc := range []struct{ field, result, code string }{
		{"id", "Number", ""},
		{"id", "!Number", ""},
		{"other", "Number", "GENERIC_CONTRACT_UNCOVERED"},
		{"id", "Text", "GENERIC_CONTRACT_RETURN_TYPE_MISMATCH"},
		{"id", "!Text", "GENERIC_CONTRACT_RETURN_TYPE_MISMATCH"},
	} {
		t.Run(tc.field+"/"+tc.result, func(t *testing.T) {
			text := "HasID = contract(\n  " + tc.field + ": Number\n)\nget[HasID] = fn(v: HasID) " + tc.result + " { return v.id }\n"
			module, err := parse.Module(source.NewSource([]byte(text), "main.tup"), ast.NewModule("main"))
			if err != nil {
				t.Fatal(err)
			}
			p, invalid := BuildIndexedProgram([]string{"main.tup"}, CompilationTarget{OS: "linux", Architecture: "amd64", PrimaryPath: "main"}, PrologConfig{})
			if len(invalid) != 0 {
				t.Fatal(invalid)
			}
			for i, name := range []string{"Number", "Text"} {
				id := DeclID(100 + i)
				p.Declarations = append(p.Declarations, Declaration{ID: id, Name: name, Kind: DeclType, Scope: 1, Origin: testOrigin()})
				p.Types = append(p.Types, Type{ID: TypeID(id), Name: name, Kind: TypeNominal, Declaration: id, HomeModule: 1, Origin: testOrigin()})
			}
			installed, diagnostics := CompileParsedModuleFunctionDeclarations(&p, module, 1, 1, p.SourceFiles, 102)
			if tc.code != "" {
				start := uint32(strings.Index(text, "v.id"))
				if installed || len(p.Functions) != 0 || len(p.Types) != 2 || len(diagnostics) != 1 || diagnostics[0].Code != tc.code || diagnostics[0].Origin.Primary != (Span{File: 1, Start: start, End: start + 4}) {
					t.Fatalf("expected body diagnostic at v.id:\n%s", p.Dump())
				}
				return
			}
			if !installed || len(diagnostics) != 0 || !p.Valid() || len(p.Functions) != 1 {
				t.Fatalf("expected a valid field-bound function:\n%s", p.Dump())
			}
			f := p.Functions[0]
			if len(f.FieldRequirements) != 1 || len(f.Requirements) != 0 || len(p.EffectiveGenericContracts(f.ID)) != 1 {
				t.Fatalf("expected one declared field requirement:\n%s", p.Dump())
			}
			field := f.FieldRequirements[0]
			if field.Name != "id" || field.Result != 100 || field.Receiver != f.Parameters[0].Type || field.Origin.Primary.Start != uint32(strings.Index(text, "id:")) {
				t.Fatalf("wrong declared requirement: %+v", field)
			}
			if tc.result == "!Number" {
				result, ok := p.Types.Find(f.Result)
				if !ok || result.Kind != TypeUnion || !result.ErrorPlaceholder || len(result.Elements) != 1 || result.Elements[0] != field.Result {
					t.Fatalf("want a fallible result without widening the field requirement: %+v", result)
				}
			}
			for _, actual := range []struct {
				name string
				typ  TypeID
				code string
			}{{"id", 100, ""}, {"other", 100, "GENERIC_FIELD_MISSING"}, {"id", 101, "GENERIC_FIELD_TYPE_MISMATCH"}} {
				p.Types = append(p.Types, Type{ID: 110, Kind: TypeTuple, Elements: []TypeID{actual.typ}, ElementNames: []string{actual.name}, Origin: testOrigin()})
				call := CallExpr{ID: 1, Scope: 1, Name: "get", Arguments: []CallArgument{{Type: 110}}, Origin: testOrigin()}
				got := p.FindCallCandidatesWithResolution(call)
				if actual.code == "" {
					if len(got.Functions) != 1 || len(got.FieldEvidence) != 1 || got.FieldEvidence[0].Type != 100 || len(got.RequirementFailures) != 0 {
						t.Errorf("expected covered tuple: %+v", got)
					}
				} else if len(got.Functions) != 0 || len(got.RequirementFailures) != 1 || got.RequirementFailures[0].Diagnostic.Code != actual.code || got.RequirementFailures[0].RequiredAt.Primary != field.Origin.Primary {
					t.Errorf("expected call-site failure %s: %+v", actual.code, got)
				}
				p.Types = p.Types[:len(p.Types)-1]
			}
		})
	}
}
