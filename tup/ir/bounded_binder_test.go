package ir

import (
	"slices"
	"strings"
	"testing"

	"github.com/rowland/tuppence/tup/ast"
	"github.com/rowland/tuppence/tup/parse"
	"github.com/rowland/tuppence/tup/source"
)

func TestBoundedBinderRequiresOneConcreteType(t *testing.T) {
	const text = "Addable[a] = contract(\n add[a] = fn(a, a) a\n)\nsum[t: Addable] = fn(x: t, y: t) t { x + y }\n"
	p := buildParsedSignatureTestProgram(t, text)
	if len(p.Functions) != 1 || !p.Valid() {
		t.Fatalf("expected one valid function:\n%s", p.Dump())
	}
	f := p.Functions[0]
	if !slices.Equal(f.GenericParameters, []string{"t"}) || len(f.Parameters) != 2 || f.Parameters[0].Type != f.Result || f.Parameters[1].Type != f.Result || len(f.Requirements) != 1 || f.Requirements[0].Name != "add" || !slices.Equal(f.Requirements[0].Parameters, []TypeID{f.Result, f.Result}) || f.Requirements[0].Result != f.Result || f.Requirements[0].Origin.Primary.Start != uint32(strings.Index(text, "add[a]")) {
		t.Fatalf("expected a shared binder and a declared requirement:\n%s", p.Dump())
	}
	for i, name := range []string{"Narrow", "Wide", "NoAdd"} {
		id := TypeID(100 + i)
		p.Declarations = append(p.Declarations, Declaration{ID: DeclID(id), Scope: 1, Kind: DeclType, Name: name, Origin: testOrigin()})
		p.Types = append(p.Types, Type{ID: id, Kind: TypeNominal, Declaration: DeclID(id), Name: name, HomeModule: 1, Origin: testOrigin()})
		if name == "NoAdd" {
			continue
		}
		provider := DeclID(110 + i)
		p.Declarations = append(p.Declarations, Declaration{ID: provider, Scope: 1, Kind: DeclFunction, Name: "add", Origin: testOrigin()})
		p.Functions = append(p.Functions, Function{ID: FunctionID(provider), Declaration: provider, Parameters: []FunctionParameter{{Name: "lhs", Type: id}, {Name: "rhs", Type: id}}, Result: id, Effect: EffectPure, Origin: testOrigin()})
	}
	if !p.Valid() {
		t.Fatalf("invalid providers:\n%s", p.Dump())
	}
	for _, row := range []struct {
		x, y     TypeID
		provider FunctionID
		fail     string
	}{{100, 100, 110, ""}, {101, 101, 111, ""}, {100, 101, 0, ""}, {101, 100, 0, ""}, {102, 102, 0, "GENERIC_OPERATION_MISSING"}} {
		got := p.FindCallCandidatesWithResolution(CallExpr{ID: 1, Scope: 1, Name: "sum", Arguments: []CallArgument{{Name: "y", Type: row.y}, {Name: "x", Type: row.x}}, Origin: testOrigin()})
		if row.provider.Valid() {
			if !slices.Equal(got.Functions, []FunctionID{f.ID}) || !slices.Equal(got.OperationEvidence, []GenericOperationEvidence{{Candidate: f.ID, Operation: row.provider}}) || len(got.GenericBindings) != 1 || got.GenericBindings[0].Deferred || !slices.Equal(got.GenericBindings[0].TypeArguments, []TypeID{row.x}) {
				t.Fatalf("expected a resolved match for %d, %d: %+v", row.x, row.y, got)
			}
		} else if len(got.Functions) != 0 || len(got.GenericBindings) != 0 || len(got.OperationEvidence) != 0 || (row.fail == "" && len(got.RequirementFailures) != 0) || (row.fail != "" && (len(got.RequirementFailures) != 1 || got.RequirementFailures[0].Diagnostic.Code != row.fail)) {
			t.Fatalf("expected rejection for %d, %d: %+v", row.x, row.y, got)
		}
	}
}

func TestBoundedBinderRejectsUncoveredBodyOrUnknownContract(t *testing.T) {
	for _, row := range []struct{ member, bound, code, use string }{
		{"sub", "Addable", "GENERIC_CONTRACT_UNCOVERED", "x + y"},
		{"add", "Missing", "GENERIC_CONTRACT_BOUND_UNSUPPORTED", "Missing"},
	} {
		t.Run(row.code, func(t *testing.T) {
			text := "Addable[a] = contract(\n " + row.member + "[a] = fn(a, a) a\n)\nsum[t: " + row.bound + "] = fn(x: t, y: t) t { x + y }\n"
			mod, err := parse.Module(source.NewSource([]byte(text), "main.tup"), ast.NewModule("main"))
			if err != nil {
				t.Fatal(err)
			}
			p, report, invalid := BuildIndexedProgramWithParsedModulesReport([]string{"main.tup"}, CompilationTarget{OS: "linux", Architecture: "amd64", PrimaryPath: "main"}, PrologConfig{}, map[ModuleID]*ast.Module{1: mod}, nil)
			start := uint32(strings.Index(text, row.use))
			want := Span{File: 1, Start: start, End: start + uint32(len(row.use))}
			if len(invalid) != 0 || len(p.Functions) != 0 || !p.Valid() || len(report.Diagnostics) != 1 || report.Diagnostics[0].Code != row.code || report.Diagnostics[0].Origin.Primary != want {
				t.Fatalf("expected %s at %q:\n%s", row.code, row.use, p.Dump())
			}
		})
	}
}

func TestBoundedBinderRejectsDuplicateFormalNames(t *testing.T) {
	const text = "Addable[a] = contract(\n add[a] = fn(a, a) a\n)\nsum[t: Addable] = fn(x: t, x: t) t { x + x }\n"
	mod, err := parse.Module(source.NewSource([]byte(text), "main.tup"), ast.NewModule("main"))
	if err != nil {
		t.Fatal(err)
	}
	p, report, invalid := BuildIndexedProgramWithParsedModulesReport([]string{"main.tup"}, CompilationTarget{OS: "linux", Architecture: "amd64", PrimaryPath: "main"}, PrologConfig{}, map[ModuleID]*ast.Module{1: mod}, nil)
	start := uint32(strings.LastIndex(text, "x: t"))
	want := Span{File: 1, Start: start, End: start + 1}
	if len(invalid) != 0 || len(report.Diagnostics) != 1 || report.Diagnostics[0].Code != "DUPLICATE_FUNCTION_PARAMETER" || report.Diagnostics[0].Severity != SeverityError || report.Diagnostics[0].Origin.Primary != want {
		t.Errorf("expected a duplicate parameter error at the second x (%+v):\n%s", want, p.Dump())
	}
	if len(p.Functions) != 0 || len(p.TypeReferences) != 0 || !p.Valid() {
		t.Errorf("expected a valid snapshot with no partial signature:\n%s", p.Dump())
	}
	for _, decl := range p.Declarations {
		if decl.Kind == DeclFunction {
			t.Errorf("published rejected function declaration: %+v", decl)
		}
	}
	for _, typ := range p.Types {
		if typ.Kind == TypeGenericParameter {
			t.Errorf("published rejected generic parameter type: %+v", typ)
		}
	}
}

func TestBoundedBinderMustBeTheSharedSignatureType(t *testing.T) {
	const text = "Addable[a] = contract(\n add[a] = fn(a, a) a\n)\nsum[t: Addable] = fn(x: Row, y: Row) Row { x + y }\n"
	mod, err := parse.Module(source.NewSource([]byte(text), "main.tup"), ast.NewModule("main"))
	if err != nil {
		t.Fatal(err)
	}
	p, invalid := BuildIndexedProgram([]string{"main.tup"}, CompilationTarget{OS: "linux", Architecture: "amd64", PrimaryPath: "main"}, PrologConfig{})
	p.Declarations = append(p.Declarations, Declaration{ID: 100, Scope: 1, Kind: DeclType, Name: "Row", Origin: testOrigin()})
	p.Types = append(p.Types, Type{ID: 100, Declaration: 100, Kind: TypeNominal, Name: "Row", HomeModule: 1, Origin: testOrigin()})
	installed, diagnostics := CompileParsedModuleFunctionDeclarations(&p, mod, 1, 1, p.SourceFiles, 101)
	if len(invalid) != 0 || installed || len(p.Functions) != 0 || !p.Valid() || len(diagnostics) != 1 || diagnostics[0].Code != "GENERIC_CONTRACT_BOUND_UNSUPPORTED" {
		t.Fatalf("the operation must constrain the declared binder, not an unrelated signature type:\n%s", p.Dump())
	}
}
