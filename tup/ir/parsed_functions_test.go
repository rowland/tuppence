package ir

import (
	"slices"
	"strings"
	"testing"

	"github.com/rowland/tuppence/tup/ast"
	"github.com/rowland/tuppence/tup/parse"
	"github.com/rowland/tuppence/tup/source"
	"github.com/rowland/tuppence/tup/tok"
)

func TestParsedFunctionGenericParametersFromSelector(t *testing.T) {
	src := source.NewSource([]byte("identity[t] = fn(value: t) t { value }"), "main.tup")
	name := ast.NewFunctionIdentifier("identity", src, 0, 8)
	selector := ast.NewIdentifier("t", src, 9, 1)
	lhs := ast.NewFunctionDeclarationLHS(name, ast.NewFunctionParameterTypes([]ast.FunctionParameterType{selector}))
	got := parsedFunctionGenericParameters(lhs)
	if len(got) != 1 || got[0].Name != "t" {
		t.Fatalf("parsedFunctionGenericParameters() = %#v, want [t]", got)
	}
}

func TestParsedGenericSignaturesBindDefinitionSiteParameters(t *testing.T) {
	module := ast.NewModule("main")
	for _, text := range []string{
		"identity[t] = fn(value: t) t { value }",
		"first[t, u] = fn(choice: t | u, other: u, fallback: t) t { fallback }",
	} {
		tokens, err := tok.Tokenize([]byte(text), "main.tup")
		if err != nil {
			t.Fatal(err)
		}
		declaration, remainder, err := parse.FunctionDeclaration(tokens)
		if err != nil || len(remainder) != 1 || remainder[0].Type != tok.TokEOF {
			t.Fatalf("parse %q: remainder=%v error=%v", text, remainder, err)
		}
		module.AddTopLevelItem(declaration)
	}
	program, report, invalid := BuildIndexedProgramWithParsedModulesReport(
		[]string{"main.tup"}, CompilationTarget{OS: "linux", Architecture: "amd64", PrimaryPath: "main"}, PrologConfig{},
		map[ModuleID]*ast.Module{1: module}, nil,
	)
	if len(invalid) != 0 || len(report.Diagnostics) != 0 || len(program.Functions) != 2 || !program.Valid() {
		t.Fatalf("generic signatures did not produce a valid snapshot: invalid=%v diagnostics=%v\n%s", invalid, report.Formatted, program.Dump())
	}
	identity, first := program.Functions[0], program.Functions[1]
	pair, ok := program.Types.Find(first.Parameters[0].Type)
	if identity.Parameters[0].Type != identity.Result || identity.Result == first.Result ||
		!ok || pair.Kind != TypeUnion || len(pair.Elements) != 2 ||
		pair.Elements[0] != first.Result || pair.Elements[1] != first.Parameters[1].Type || pair.Elements[0] == pair.Elements[1] {
		t.Fatalf("generic parameter identities were not preserved:\n%s", program.Dump())
	}
	if first.Parameters[2].Type != first.Result {
		t.Fatalf("repeated type parameter was not reused:\n%s", program.Dump())
	}
	if _, visible := program.ResolveTypeName(1, "t"); visible {
		t.Fatal("function-local generic parameter leaked into module lookup")
	}
	invalidProgram := program
	invalidProgram.Functions = append(FunctionTable(nil), program.Functions...)
	invalidProgram.Functions[1].Result = identity.Result
	if invalidProgram.Valid() {
		t.Fatal("snapshot accepted a generic parameter owned by another function")
	}
}

func TestParsedGenericSignaturesRejectUndeclaredParameters(t *testing.T) {
	module := ast.NewModule("main")
	for _, text := range []string{
		"identity[t] = fn(value: t) t { value }",
		"other = fn(value: t) t { value }",
	} {
		tokens, err := tok.Tokenize([]byte(text), "main.tup")
		if err != nil {
			t.Fatal(err)
		}
		declaration, remainder, err := parse.FunctionDeclaration(tokens)
		if err != nil || len(remainder) != 1 || remainder[0].Type != tok.TokEOF {
			t.Fatalf("parse %q: remainder=%v error=%v", text, remainder, err)
		}
		module.AddTopLevelItem(declaration)
	}
	program, report, invalid := BuildIndexedProgramWithParsedModulesReport(
		[]string{"main.tup"}, CompilationTarget{OS: "linux", Architecture: "amd64", PrimaryPath: "main"}, PrologConfig{},
		map[ModuleID]*ast.Module{1: module}, nil,
	)
	if len(invalid) != 0 || len(report.Diagnostics) != 2 ||
		report.Diagnostics[0].Code != "TYPE_NOT_FOUND" || report.Diagnostics[1].Code != "TYPE_NOT_FOUND" ||
		len(program.Functions) != 0 || len(program.Types) != 0 || len(program.TypeReferences) != 0 || !program.Valid() {
		t.Fatalf("failed signature batch should only publish the unresolved-name diagnostics:\n%s", program.Dump())
	}
}

func buildParsedSignatureTestProgram(t *testing.T, text string) IndexedProgram {
	t.Helper()
	module, err := parse.Module(source.NewSource([]byte(text), "main.tup"), ast.NewModule("main"))
	if err != nil {
		t.Fatal(err)
	}
	program, report, invalid := BuildIndexedProgramWithParsedModulesReport(
		[]string{"main.tup"}, CompilationTarget{OS: "linux", Architecture: "amd64", PrimaryPath: "main"}, PrologConfig{},
		map[ModuleID]*ast.Module{1: module}, nil,
	)
	if len(invalid) != 0 || len(report.Diagnostics) != 0 {
		t.Fatalf("invalid files=%v diagnostics=%v\n%s", invalid, report.Formatted, program.Dump())
	}
	return program
}

func TestParsedGenericReferenceRejectsSiblingOwner(t *testing.T) {
	program := buildParsedSignatureTestProgram(t, "first[t] = fn(value: t) t { value }\n\nsecond[t] = fn(value: t) t { value }\n")
	if len(program.Functions) != 2 || len(program.TypeReferences) != 4 || !program.Valid() {
		t.Fatalf("expected two valid generic declarations:\n%s", program.Dump())
	}
	first, second := &program.TypeReferences[0], program.TypeReferences[2]
	if first.Reference.Origin.Primary.Start >= second.Reference.Origin.Primary.Start {
		t.Fatal("fixture must have signature references at distinct source offsets")
	}
	first.Type, first.GenericDeclaration = second.Type, second.GenericDeclaration
	if program.Valid() {
		t.Fatal("snapshot accepted a generic occurrence redirected to the sibling binder")
	}
}

func TestParsedGenericDeclarationLimit(t *testing.T) {
	for _, test := range []struct {
		name, second string
		duplicate    bool
	}{
		{"renamed binder", "pick[u] = fn(other: u) u { other }", true},
		{"different arity", "pick[u] = fn(x: u, y: u) u { x }", true},
		{"different parameter shape", "pick[u, v] = fn(x: v | u) u { x }", true},
		{"non-generic overload", "pick = fn() _ { 1 }", false},
	} {
		t.Run(test.name, func(t *testing.T) {
			const first = "pick[t] = fn(value: t) t { value }\n"
			module, err := parse.Module(source.NewSource([]byte(first+test.second+"\n"), "main.tup"), ast.NewModule("main"))
			if err != nil {
				t.Fatal(err)
			}
			p, report, invalid := BuildIndexedProgramWithParsedModulesReport([]string{"main.tup"}, CompilationTarget{OS: "linux", Architecture: "amd64", PrimaryPath: "main"}, PrologConfig{}, map[ModuleID]*ast.Module{1: module}, nil)
			if len(invalid) != 0 {
				t.Fatalf("invalid files: %v", invalid)
			}
			if test.duplicate {
				start := uint32(len(first))
				want := Span{File: 1, Start: start, End: start + uint32(len("pick"))}
				if len(report.Diagnostics) != 1 || report.Diagnostics[0].Code != "DUPLICATE_GENERIC_FUNCTION" || report.Diagnostics[0].Origin.Primary != want || !strings.Contains(report.Diagnostics[0].Message, `"pick"`) || len(p.Functions) != 0 || len(p.TypeReferences) != 0 || len(p.Types) != 0 || !p.Valid() {
					t.Fatalf("expected a declaration-site error and no partial install:\n%s", p.Dump())
				}
				return
			}
			if len(report.Diagnostics) != 0 || len(p.Functions) != 2 || !p.Functions[0].Generic || p.Functions[1].Generic || p.Functions[1].Any || !p.Valid() {
				t.Fatalf("expected the generic and concrete declarations to coexist:\n%s", p.Dump())
			}
			// With either declaration viewed as generic, the snapshot must
			// reject the duplicate independently of the source collector.
			p.Functions[1].Generic = true
			if p.Valid() {
				t.Fatalf("snapshot accepted two generic declarations of pick:\n%s", p.Dump())
			}
		})
	}
}

func TestParsedGenericDeclarationLimitAcrossBatches(t *testing.T) {
	p := buildParsedSignatureTestProgram(t, "pick[t] = fn(value: t) t { value }\n")
	const second = "pick[u] = fn(x: u, y: u) u { x }\n"
	module, err := parse.Module(source.NewSource([]byte(second), "main.tup"), ast.NewModule("main"))
	if err != nil {
		t.Fatal(err)
	}
	installed, diagnostics := CompileParsedModuleFunctionDeclarations(&p, module, 1, 1, p.SourceFiles, 2)
	if installed || len(diagnostics) != 1 || diagnostics[0].Code != "DUPLICATE_GENERIC_FUNCTION" || len(p.Functions) != 1 || !p.Valid() {
		t.Fatalf("expected the installed declaration to block the new one in the same scope:\n%s", p.Dump())
	}
	p.Scopes = append(p.Scopes, Scope{ID: 2, Module: 1, Kind: ScopeBlock, Parent: 1, Origin: testOrigin()})
	installed, diagnostics = CompileParsedModuleFunctionDeclarations(&p, module, 1, 2, p.SourceFiles, 2)
	if !installed || len(diagnostics) != 0 || len(p.Functions) != 2 || !p.Valid() {
		t.Fatalf("expected the same base name to work in a different declaring scope:\n%s", p.Dump())
	}
}

func TestLiteralDefaultsRejectUnspecializedGenericTypes(t *testing.T) {
	program := buildParsedSignatureTestProgram(t, "pick[t] = fn(value: t, optional: ?t) t { value }\n")
	if len(program.Functions) != 1 || !program.Valid() {
		t.Fatalf("expected a valid generic declaration:\n%s", program.Dump())
	}
	parameters := program.Functions[0].Parameters
	for _, test := range []struct {
		name     string
		defaults LiteralDefaults
	}{
		{"direct", LiteralDefaults{Int: parameters[0].Type}},
		{"through structural member", LiteralDefaults{Float: parameters[1].Type}},
	} {
		t.Run(test.name, func(t *testing.T) {
			candidate := program
			candidate.LiteralDefaults = test.defaults
			if candidate.Valid() {
				t.Fatal("snapshot accepted an unspecialized generic literal default")
			}
		})
	}
}

func TestParsedMixedGenericAndAnyUsesGenericTier(t *testing.T) {
	program := buildParsedSignatureTestProgram(t, "pick = fn(value: any, other: any) _ { value }\npick[t] = fn(value: t, other: any) t { value }\n")
	if len(program.Functions) != 2 || !program.Valid() {
		t.Fatalf("expected a valid snapshot with both overloads:\n%s", program.Dump())
	}
	fallback, generic := program.Functions[0], program.Functions[1]
	if !fallback.Any || !generic.Generic || generic.Any {
		t.Fatalf("unexpected overload tiers: fallback=%+v generic=%+v", fallback, generic)
	}
	call := CallExpr{ID: 1, Scope: 1, Name: "pick", Arguments: []CallArgument{{Literal: LiteralInteger}, {Literal: LiteralInteger}}, Origin: testOrigin()}
	if got := program.FindCallCandidates(call); len(got) != 2 {
		t.Fatalf("expected both overloads to be applicable, got %v", got)
	}
	if got := program.FindCallCandidatesWithResolution(call).Functions; len(got) != 1 || got[0] != generic.ID {
		t.Fatalf("selected overloads = %v, want generic overload %v", got, generic.ID)
	}
}

func TestCompileParsedModuleFunctionDeclarationsLowersNilableForms(t *testing.T) {
	src := source.NewSource([]byte("run = fn(?Int) ?Int {}"), "main.tup")
	name := ast.NewFunctionIdentifier("run", src, 0, 3)
	lhs := ast.NewFunctionDeclarationLHS(name, nil)
	inner := ast.NewTypeReference(nil, ast.NewTypeIdentifier("Int", src, 10, 3), src, 10, 3)
	parameter := ast.NewParameter(nil, ast.NewNilableType(inner))
	result := ast.NewNilableType(inner)
	declaration := ast.NewFunctionDeclaration(nil, lhs, ast.NewFunctionDeclarationType(false, []ast.FunctionTypeParameter{parameter}, result, false), nil)
	declaration.SetPos(src, 0, 24)
	module := ast.NewModule("main")
	module.AddTopLevelItem(declaration)
	program := &IndexedProgram{Scopes: ScopeTable{{ID: ScopeID(1), Module: ModuleID(1), Kind: ScopeModule, Initial: true, Origin: testOrigin()}}, Declarations: DeclarationTable{{ID: DeclID(10), Scope: ScopeID(1), Name: "Int", Kind: DeclType, Origin: testOrigin()}}, Types: TypeTable{{ID: TypeID(10), Declaration: DeclID(10), Name: "Int", Kind: TypeNominal, HomeModule: ModuleID(1), Origin: testOrigin()}}}
	installed, diagnostics := CompileParsedModuleFunctionDeclarations(program, module, ModuleID(1), ScopeID(1), SourceFileTable{{ID: FileID(1), Path: "main.tup"}}, DeclID(1))
	if !installed || len(diagnostics) != 0 || len(program.Functions) != 1 || len(program.Types) != 4 || program.Types[1].Kind != TypeImplicitNil || program.Types[2].Kind != TypeUnion || program.Types[3].Kind != TypeUnion || !slices.Equal(program.Types[2].Elements, []TypeID{10, program.Types[1].ID}) || !slices.Equal(program.Types[3].Elements, program.Types[2].Elements) {
		t.Fatalf("optional forms were not materialized: installed=%t diagnostics=%#v program=%#v", installed, diagnostics, program)
	}
}

func TestCompileParsedModuleFunctionDeclarationsLowersFallibleResultsFromParser(t *testing.T) {
	tests := []struct {
		name      string
		source    string
		wantKind  TypeKind
		wantTypes []TypeID
	}{
		{name: "shorthand", source: "run = fn() !Int { 0 }", wantKind: TypeUnion, wantTypes: []TypeID{TypeID(10)}},
		{name: "inline union", source: "run = fn() Int | String | error { 0 }", wantKind: TypeUnion, wantTypes: []TypeID{TypeID(10), TypeID(11)}},
		{name: "multiline union", source: "run = fn() union(\nInt\nString\nerror\n) { 0 }", wantKind: TypeUnion, wantTypes: []TypeID{TypeID(10), TypeID(11)}},
		{name: "bare error", source: "run = fn() error { 0 }", wantKind: TypeUnion, wantTypes: nil},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			src := source.NewSource([]byte(test.source), "main.tup")
			tokens, err := tok.Tokenize(src.Contents, src.Filename)
			if err != nil {
				t.Fatalf("Tokenize() error = %v", err)
			}
			declaration, remainder, err := parse.FunctionDeclaration(tokens)
			if err != nil || len(remainder) != 1 || remainder[0].Type != tok.TokEOF {
				t.Fatalf("FunctionDeclaration() = declaration=%#v remainder=%v error=%v", declaration, remainder, err)
			}
			module := ast.NewModule("main")
			module.AddTopLevelItem(declaration)
			program := &IndexedProgram{
				Scopes: ScopeTable{{ID: ScopeID(1), Module: ModuleID(1), Kind: ScopeModule, Initial: true, Origin: testOrigin()}},
				Declarations: DeclarationTable{
					{ID: DeclID(10), Scope: ScopeID(1), Name: "Int", Kind: DeclType, Origin: testOrigin()},
					{ID: DeclID(11), Scope: ScopeID(1), Name: "String", Kind: DeclType, Origin: testOrigin()},
				},
				Types: TypeTable{
					{ID: TypeID(10), Declaration: DeclID(10), Name: "Int", Kind: TypeNominal, HomeModule: ModuleID(1), Origin: testOrigin()},
					{ID: TypeID(11), Declaration: DeclID(11), Name: "String", Kind: TypeNominal, HomeModule: ModuleID(1), Origin: testOrigin()},
				},
			}
			installed, diagnostics := CompileParsedModuleFunctionDeclarations(program, module, ModuleID(1), ScopeID(1), SourceFileTable{{ID: FileID(1), Path: "main.tup"}}, DeclID(20))
			if !installed || len(diagnostics) != 0 || len(program.Functions) != 1 || len(program.Types) < 2 {
				t.Fatalf("fallible result was not installed: installed=%t diagnostics=%#v program=%#v", installed, diagnostics, program)
			}
			result, ok := program.Types.Find(program.Functions[0].Result)
			if !ok || result.Kind != test.wantKind || !program.Types.HasOpenError(result) || len(result.Elements) != len(test.wantTypes)+1 {
				t.Fatalf("result type = %#v, want kind %v with %v", result, test.wantKind, test.wantTypes)
			}
			for index, want := range test.wantTypes {
				if result.Elements[index] != want {
					t.Fatalf("result member %d = %v, want %v", index, result.Elements[index], want)
				}
			}
		})
	}
}

func TestCompileParsedModuleFunctionDeclarationsLowersAnyParameter(t *testing.T) {
	src := source.NewSource([]byte("run = fn(value: any) Int { 0 }"), "main.tup")
	tokens, err := tok.Tokenize(src.Contents, src.Filename)
	if err != nil {
		t.Fatal(err)
	}
	declaration, remainder, err := parse.FunctionDeclaration(tokens)
	if err != nil || len(remainder) != 1 || remainder[0].Type != tok.TokEOF {
		t.Fatalf("FunctionDeclaration() = declaration=%#v remainder=%v error=%v", declaration, remainder, err)
	}
	module := ast.NewModule("main")
	module.AddTopLevelItem(declaration)
	program := &IndexedProgram{
		Scopes:       ScopeTable{{ID: ScopeID(1), Module: ModuleID(1), Kind: ScopeModule, Initial: true, Origin: testOrigin()}},
		Declarations: DeclarationTable{{ID: DeclID(10), Scope: ScopeID(1), Name: "Int", Kind: DeclType, Origin: testOrigin()}},
		Types:        TypeTable{{ID: TypeID(10), Declaration: DeclID(10), Name: "Int", Kind: TypeNominal, HomeModule: ModuleID(1), Origin: testOrigin()}},
	}
	installed, diagnostics := CompileParsedModuleFunctionDeclarations(program, module, ModuleID(1), ScopeID(1), SourceFileTable{{ID: FileID(1), Path: "main.tup"}}, DeclID(20))
	if !installed || len(diagnostics) != 0 || len(program.Functions) != 1 || !program.Functions[0].Any || len(program.Types) != 2 {
		t.Fatalf("any parameter was not installed: installed=%t diagnostics=%#v program=%#v", installed, diagnostics, program)
	}
	any, ok := program.Types.Find(program.Functions[0].Parameters[0].Type)
	if !ok || any.Kind != TypeAny || !any.Valid() {
		t.Fatalf("any parameter type = %#v", any)
	}
}

func TestCompileParsedModuleFunctionDeclarationsLowersNestedTupleResult(t *testing.T) {
	src := source.NewSource([]byte("run = fn() ((Int, Int), Int) {}"), "main.tup")
	name := ast.NewFunctionIdentifier("run", src, 0, 3)
	lhs := ast.NewFunctionDeclarationLHS(name, nil)
	first := ast.NewTypeReference(nil, ast.NewTypeIdentifier("Int", src, 12, 3), src, 12, 3)
	second := ast.NewTypeReference(nil, ast.NewTypeIdentifier("Int", src, 17, 3), src, 17, 3)
	inner := ast.NewTupleType([]ast.TupleTypeMemberNode{ast.NewTupleTypeMember(nil, first), ast.NewTupleTypeMember(nil, second)})
	outerInt := ast.NewTypeReference(nil, ast.NewTypeIdentifier("Int", src, 24, 3), src, 24, 3)
	result := ast.NewTupleType([]ast.TupleTypeMemberNode{ast.NewTupleTypeMember(nil, inner), ast.NewTupleTypeMember(nil, outerInt)})
	declaration := ast.NewFunctionDeclaration(nil, lhs, ast.NewFunctionDeclarationType(false, nil, result, false), nil)
	declaration.SetPos(src, 0, 33)
	module := ast.NewModule("main")
	module.AddTopLevelItem(declaration)
	program := &IndexedProgram{Scopes: ScopeTable{{ID: ScopeID(1), Module: ModuleID(1), Kind: ScopeModule, Initial: true, Origin: testOrigin()}}, Declarations: DeclarationTable{{ID: DeclID(10), Scope: ScopeID(1), Name: "Int", Kind: DeclType, Origin: testOrigin()}}, Types: TypeTable{{ID: TypeID(10), Declaration: DeclID(10), Name: "Int", Kind: TypeNominal, HomeModule: ModuleID(1), Origin: testOrigin()}}}
	installed, diagnostics := CompileParsedModuleFunctionDeclarations(program, module, ModuleID(1), ScopeID(1), SourceFileTable{{ID: FileID(1), Path: "main.tup"}}, DeclID(1))
	if !installed || len(diagnostics) != 0 || len(program.Functions) != 1 || len(program.Types) != 3 {
		t.Fatalf("nested tuple result was not lowered: installed=%t diagnostics=%#v types=%#v", installed, diagnostics, program.Types)
	}
	innerTuple, ok := program.Types.Find(program.Functions[0].Result)
	if !ok || innerTuple.Kind != TypeTuple || len(innerTuple.Elements) != 2 {
		t.Fatalf("outer result = %#v", innerTuple)
	}
	nested, ok := program.Types.Find(innerTuple.Elements[0])
	if !ok || nested.Kind != TypeTuple || len(nested.Elements) != 2 || nested.Elements[0] != TypeID(10) || nested.Elements[1] != TypeID(10) {
		t.Fatalf("inner tuple member = %#v", nested)
	}
	if innerTuple.Elements[1] != TypeID(10) {
		t.Fatalf("scalar tail = %v want %v", innerTuple.Elements[1], TypeID(10))
	}
}

func TestCompileParsedModuleFunctionDeclarationsLowersNestedTupleParameter(t *testing.T) {
	// run = fn(((Int, Int), Int)) Int {}
	src := source.NewSource([]byte("run = fn(((Int, Int), Int)) Int {}"), "main.tup")
	name := ast.NewFunctionIdentifier("run", src, 0, 3)
	lhs := ast.NewFunctionDeclarationLHS(name, nil)
	first := ast.NewTypeReference(nil, ast.NewTypeIdentifier("Int", src, 11, 3), src, 11, 3)
	second := ast.NewTypeReference(nil, ast.NewTypeIdentifier("Int", src, 16, 3), src, 16, 3)
	inner := ast.NewTupleType([]ast.TupleTypeMemberNode{ast.NewTupleTypeMember(nil, first), ast.NewTupleTypeMember(nil, second)})
	outerInt := ast.NewTypeReference(nil, ast.NewTypeIdentifier("Int", src, 23, 3), src, 23, 3)
	paramType := ast.NewTupleType([]ast.TupleTypeMemberNode{ast.NewTupleTypeMember(nil, inner), ast.NewTupleTypeMember(nil, outerInt)})
	parameter := ast.NewParameter(nil, paramType)
	result := ast.NewTypeReference(nil, ast.NewTypeIdentifier("Int", src, 29, 3), src, 29, 3)
	declaration := ast.NewFunctionDeclaration(nil, lhs, ast.NewFunctionDeclarationType(false, []ast.FunctionTypeParameter{parameter}, result, false), nil)
	declaration.SetPos(src, 0, 34)
	module := ast.NewModule("main")
	module.AddTopLevelItem(declaration)
	program := &IndexedProgram{Scopes: ScopeTable{{ID: ScopeID(1), Module: ModuleID(1), Kind: ScopeModule, Initial: true, Origin: testOrigin()}}, Declarations: DeclarationTable{{ID: DeclID(10), Scope: ScopeID(1), Name: "Int", Kind: DeclType, Origin: testOrigin()}}, Types: TypeTable{{ID: TypeID(10), Declaration: DeclID(10), Name: "Int", Kind: TypeNominal, HomeModule: ModuleID(1), Origin: testOrigin()}}}
	installed, diagnostics := CompileParsedModuleFunctionDeclarations(program, module, ModuleID(1), ScopeID(1), SourceFileTable{{ID: FileID(1), Path: "main.tup"}}, DeclID(1))
	if !installed || len(diagnostics) != 0 || len(program.Functions) != 1 || len(program.Types) != 3 || program.Functions[0].Result != TypeID(10) {
		t.Fatalf("nested tuple parameter was not lowered: installed=%t diagnostics=%#v types=%#v", installed, diagnostics, program.Types)
	}
	outerParam, ok := program.Types.Find(program.Functions[0].Parameters[0].Type)
	if !ok || outerParam.Kind != TypeTuple || len(outerParam.Elements) != 2 {
		t.Fatalf("outer parameter = %#v", outerParam)
	}
	nested, ok := program.Types.Find(outerParam.Elements[0])
	if !ok || nested.Kind != TypeTuple || len(nested.Elements) != 2 || nested.Elements[0] != TypeID(10) || nested.Elements[1] != TypeID(10) {
		t.Fatalf("inner tuple member = %#v", nested)
	}
	if outerParam.Elements[1] != TypeID(10) {
		t.Fatalf("scalar tail = %v want %v", outerParam.Elements[1], TypeID(10))
	}
}

func TestCompileParsedModuleFunctionDeclarationsLowersTupleParameter(t *testing.T) {
	src := source.NewSource([]byte("run = fn((Int, Int)) Int {}"), "main.tup")
	name := ast.NewFunctionIdentifier("run", src, 0, 3)
	lhs := ast.NewFunctionDeclarationLHS(name, nil)
	first := ast.NewTypeReference(nil, ast.NewTypeIdentifier("Int", src, 10, 3), src, 10, 3)
	second := ast.NewTypeReference(nil, ast.NewTypeIdentifier("Int", src, 15, 3), src, 15, 3)
	tuple := ast.NewTupleType([]ast.TupleTypeMemberNode{ast.NewTupleTypeMember(nil, first), ast.NewTupleTypeMember(nil, second)})
	parameter := ast.NewParameter(nil, tuple)
	result := ast.NewTypeReference(nil, ast.NewTypeIdentifier("Int", src, 21, 3), src, 21, 3)
	declaration := ast.NewFunctionDeclaration(nil, lhs, ast.NewFunctionDeclarationType(false, []ast.FunctionTypeParameter{parameter}, result, false), nil)
	declaration.SetPos(src, 0, 29)
	module := ast.NewModule("main")
	module.AddTopLevelItem(declaration)
	program := &IndexedProgram{Scopes: ScopeTable{{ID: ScopeID(1), Module: ModuleID(1), Kind: ScopeModule, Initial: true, Origin: testOrigin()}}, Declarations: DeclarationTable{{ID: DeclID(10), Scope: ScopeID(1), Name: "Int", Kind: DeclType, Origin: testOrigin()}}, Types: TypeTable{{ID: TypeID(10), Declaration: DeclID(10), Name: "Int", Kind: TypeNominal, HomeModule: ModuleID(1), Origin: testOrigin()}}}
	installed, diagnostics := CompileParsedModuleFunctionDeclarations(program, module, ModuleID(1), ScopeID(1), SourceFileTable{{ID: FileID(1), Path: "main.tup"}}, DeclID(1))
	if !installed || len(diagnostics) != 0 || len(program.Types) != 2 || program.Types[1].Kind != TypeTuple || len(program.Types[1].Elements) != 2 || program.Types[1].Elements[0] != TypeID(10) || program.Functions[0].Parameters[0].Type != program.Types[1].ID {
		t.Fatalf("tuple parameter was not lowered: installed=%t diagnostics=%#v program=%#v", installed, diagnostics, program)
	}
}

func TestCompileParsedModuleFunctionDeclarationsLowersDynamicArrayParameter(t *testing.T) {
	src := source.NewSource([]byte("run = fn([]Int) Int {}"), "main.tup")
	name := ast.NewFunctionIdentifier("run", src, 0, 3)
	lhs := ast.NewFunctionDeclarationLHS(name, nil)
	element := ast.NewTypeReference(nil, ast.NewTypeIdentifier("Int", src, 10, 3), src, 10, 3)
	array := ast.NewDynamicArrayType(element)
	parameter := ast.NewParameter(nil, array)
	result := ast.NewTypeReference(nil, ast.NewTypeIdentifier("Int", src, 15, 3), src, 15, 3)
	functionType := ast.NewFunctionDeclarationType(false, []ast.FunctionTypeParameter{parameter}, result, false)
	declaration := ast.NewFunctionDeclaration(nil, lhs, functionType, nil)
	declaration.SetPos(src, 0, 24)
	module := ast.NewModule("main")
	module.AddTopLevelItem(declaration)
	program := &IndexedProgram{Scopes: ScopeTable{{ID: ScopeID(1), Module: ModuleID(1), Kind: ScopeModule, Initial: true, Origin: testOrigin()}}, Declarations: DeclarationTable{{ID: DeclID(10), Scope: ScopeID(1), Name: "Int", Kind: DeclType, Origin: testOrigin()}}, Types: TypeTable{{ID: TypeID(10), Declaration: DeclID(10), Name: "Int", Kind: TypeNominal, HomeModule: ModuleID(1), Origin: testOrigin()}}}
	installed, diagnostics := CompileParsedModuleFunctionDeclarations(program, module, ModuleID(1), ScopeID(1), SourceFileTable{{ID: FileID(1), Path: "main.tup"}}, DeclID(1))
	if !installed || len(diagnostics) != 0 || len(program.Functions) != 1 || len(program.Types) != 2 || program.Functions[0].Parameters[0].Type != program.Types[1].ID || program.Types[1].Kind != TypeArray || program.Types[1].Element != TypeID(10) {
		t.Fatalf("dynamic structured parameter was not installed: installed=%t diagnostics=%#v program=%#v", installed, diagnostics, program)
	}
}

func TestCompileParsedModuleFunctionDeclarationsInstallsIdentity(t *testing.T) {
	src := source.NewSource([]byte("run = fn() _ {}"), "main.tup")
	name := ast.NewFunctionIdentifier("run", src, 0, 3)
	lhs := ast.NewFunctionDeclarationLHS(name, nil)
	intType := ast.NewTypeReference(nil, ast.NewTypeIdentifier("Int", src, 7, 3), src, 7, 3)
	parameter := ast.NewLabeledParameter(nil, ast.NewIdentifier("value", src, 11, 5), intType)
	result := ast.NewTypeReference(nil, ast.NewTypeIdentifier("Int", src, 17, 3), src, 17, 3)
	functionType := ast.NewFunctionDeclarationType(false, []ast.FunctionTypeParameter{parameter}, result, false)
	declaration := ast.NewFunctionDeclaration(nil, lhs, functionType, nil)
	declaration.SetPos(src, 0, 16)
	module := ast.NewModule("main")
	module.AddTopLevelItem(declaration)
	program := &IndexedProgram{Scopes: ScopeTable{{ID: ScopeID(1), Module: ModuleID(1), Kind: ScopeModule, Initial: true, Origin: testOrigin()}}, Declarations: DeclarationTable{{ID: DeclID(10), Scope: ScopeID(1), Name: "Int", Kind: DeclType, Origin: testOrigin()}}, Types: TypeTable{{ID: TypeID(10), Declaration: DeclID(10), Name: "Int", Kind: TypeNominal, HomeModule: ModuleID(1), Origin: testOrigin()}}}
	installed, diagnostics := CompileParsedModuleFunctionDeclarations(program, module, ModuleID(1), ScopeID(1), SourceFileTable{{ID: FileID(1), Path: "main.tup"}}, DeclID(1))
	if !installed || len(diagnostics) != 0 || len(program.Declarations) != 2 || program.Declarations[1].Name != "run" || len(program.Functions) != 1 || len(program.Functions[0].Parameters) != 1 || program.Functions[0].Parameters[0].Name != "value" || program.Functions[0].Parameters[0].Type != TypeID(10) || program.Functions[0].Result != TypeID(10) || program.Functions[0].Effect != EffectPure || program.Functions[0].Origin.Primary.File != FileID(1) {
		t.Fatalf("parsed function identity was not installed: installed=%t diagnostics=%#v program=%#v", installed, diagnostics, program)
	}
}
