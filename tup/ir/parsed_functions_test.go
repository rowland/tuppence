package ir

import (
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
	if len(got) != 1 || got[0] != "t" {
		t.Fatalf("parsedFunctionGenericParameters() = %#v, want [t]", got)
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
	if !installed || len(diagnostics) != 0 || len(program.Functions) != 1 || len(program.Types) != 3 || program.Types[1].Kind != TypeNilable || program.Types[2].Kind != TypeNilable || program.Types[1].Element != TypeID(10) || program.Types[2].Element != TypeID(10) {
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
			if !ok || result.Kind != test.wantKind || !result.ErrorPlaceholder || len(result.Elements) != len(test.wantTypes) {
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
