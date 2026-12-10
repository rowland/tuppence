package ir

import (
	"slices"
	"strings"
	"testing"

	"github.com/rowland/tuppence/tup/ast"
	"github.com/rowland/tuppence/tup/parse"
	"github.com/rowland/tuppence/tup/source"
)

func TestAnonymousStructuralTuplesShareOneType(t *testing.T) {
	const input = "" +
		"a = fn() (Int, Int) { 1 }\n" +
		"b = fn() (Int, Int) { 1 }\n" +
		"c = fn() (x: Int, y: Int) { 1 }\n" +
		"d = fn() (y: Int, x: Int) { 1 }\n"
	src := source.NewSource([]byte(input), "main.tup")
	module, err := parse.Module(src, ast.NewModule("main"))
	if err != nil {
		t.Fatal(err)
	}
	declared := Type{ID: TypeID(11), Kind: TypeTuple, Elements: []TypeID{10, 10}, Origin: testOrigin()}
	program := &IndexedProgram{
		Scopes:       ScopeTable{{ID: ScopeID(1), Module: ModuleID(1), Kind: ScopeModule, Initial: true, Origin: testOrigin()}},
		Declarations: DeclarationTable{{ID: DeclID(10), Scope: ScopeID(1), Name: "Int", Kind: DeclType, Origin: testOrigin()}},
		Types:        TypeTable{{ID: TypeID(10), Declaration: DeclID(10), Name: "Int", Kind: TypeNominal, HomeModule: ModuleID(1), Origin: testOrigin()}, declared},
	}
	installed, diagnostics := CompileParsedModuleFunctionDeclarations(program, module, ModuleID(1), ScopeID(1), SourceFileTable{{ID: FileID(1), Path: "main.tup"}}, DeclID(1))
	if !installed || len(diagnostics) != 0 {
		t.Fatalf("functions were not installed: installed=%t diagnostics=%#v", installed, diagnostics)
	}
	result := func(name string) Type {
		t.Helper()
		for _, function := range program.Functions {
			decl, ok := program.Declarations.Find(function.Declaration)
			if !ok || decl.Name != name {
				continue
			}
			typ, ok := program.Types.Find(function.Result)
			if !ok {
				t.Fatalf("%s result type is missing", name)
			}
			return typ
		}
		t.Fatalf("function %s was not installed\n%s", name, program.Dump())
		return Type{}
	}
	positional := result("a")
	if positional.ID == declared.ID || positional.Kind != TypeTuple || positional.ElementNames != nil || !slices.Equal(positional.Elements, []TypeID{10, 10}) {
		t.Fatalf("positional result reused a declared tuple or dropped its shape: %#v", positional)
	}
	if result("b").ID != positional.ID {
		t.Fatalf("repeated positional tuples did not share an identity: %s", program.Dump())
	}
	labeled := result("c")
	reversed := result("d")
	if labeled.ID == positional.ID || reversed.ID == positional.ID || labeled.ID == reversed.ID {
		t.Fatalf("field names did not distinguish anonymous tuples: labeled=%#v reversed=%#v", labeled, reversed)
	}
	if !slices.Equal(labeled.ElementNames, []string{"x", "y"}) || !slices.Equal(reversed.ElementNames, []string{"y", "x"}) {
		t.Fatalf("anonymous tuple labels = %#v and %#v", labeled.ElementNames, reversed.ElementNames)
	}
	tupleCount := 0
	for _, typ := range program.Types {
		if typ.Kind == TypeTuple && typ.ID != declared.ID {
			tupleCount++
		}
	}
	if tupleCount != 3 {
		t.Fatalf("anonymous tuple count = %d, want 3\n%s", tupleCount, program.Dump())
	}
}

func TestAnonymousTupleRejectsDuplicateFieldNames(t *testing.T) {
	const input = "a = fn() (x: Int, x: Int) { 1 }\n"
	src := source.NewSource([]byte(input), "main.tup")
	module, err := parse.Module(src, ast.NewModule("main"))
	if err != nil {
		t.Fatal(err)
	}
	program := &IndexedProgram{
		Scopes:       ScopeTable{{ID: ScopeID(1), Module: ModuleID(1), Kind: ScopeModule, Initial: true, Origin: testOrigin()}},
		Declarations: DeclarationTable{{ID: DeclID(10), Scope: ScopeID(1), Name: "Int", Kind: DeclType, Origin: testOrigin()}},
		Types:        TypeTable{{ID: TypeID(10), Declaration: DeclID(10), Name: "Int", Kind: TypeNominal, HomeModule: ModuleID(1), Origin: testOrigin()}},
	}
	installed, diagnostics := CompileParsedModuleFunctionDeclarations(program, module, ModuleID(1), ScopeID(1), SourceFileTable{{ID: FileID(1), Path: "main.tup"}}, DeclID(1))
	if installed || len(program.Functions) != 0 || len(program.Types) != 1 {
		t.Fatalf("duplicate field names were published: installed=%t diagnostics=%#v\n%s", installed, diagnostics, program.Dump())
	}
	if len(diagnostics) != 1 || diagnostics[0].Code != "TUPLE_FIELD_NAMES_INVALID" {
		t.Fatalf("diagnostics = %#v", diagnostics)
	}
	start := uint32(strings.LastIndex(input, "x:"))
	if want := (Span{File: 1, Start: start, End: start + 1}); diagnostics[0].Origin.Primary != want {
		t.Fatalf("duplicate label diagnostic = %+v, want %+v", diagnostics[0].Origin.Primary, want)
	}
}

func TestAnonymousEmptyTupleIsValidAndShared(t *testing.T) {
	const input = "" +
		"a = fn() () { 1 }\n" +
		"b = fn() () { 1 }\n"
	src := source.NewSource([]byte(input), "main.tup")
	module, err := parse.Module(src, ast.NewModule("main"))
	if err != nil {
		t.Fatal(err)
	}
	declared := Type{ID: TypeID(11), Kind: TypeTuple, Elements: []TypeID{}, DefaultConstructor: DeclID(12), Origin: testOrigin()}
	program := &IndexedProgram{
		Scopes:       ScopeTable{{ID: ScopeID(1), Module: ModuleID(1), Kind: ScopeModule, Initial: true, Origin: testOrigin()}},
		Declarations: DeclarationTable{{ID: DeclID(10), Scope: ScopeID(1), Name: "Int", Kind: DeclType, Origin: testOrigin()}},
		Types:        TypeTable{{ID: TypeID(10), Declaration: DeclID(10), Name: "Int", Kind: TypeNominal, HomeModule: ModuleID(1), Origin: testOrigin()}, declared},
	}
	installed, diagnostics := CompileParsedModuleFunctionDeclarations(program, module, ModuleID(1), ScopeID(1), SourceFileTable{{ID: FileID(1), Path: "main.tup"}}, DeclID(1))
	if !installed || len(diagnostics) != 0 {
		t.Fatalf("empty tuple results were not installed: installed=%t diagnostics=%#v", installed, diagnostics)
	}
	result := func(name string) Type {
		t.Helper()
		for _, function := range program.Functions {
			decl, ok := program.Declarations.Find(function.Declaration)
			if !ok || decl.Name != name {
				continue
			}
			typ, ok := program.Types.Find(function.Result)
			if !ok {
				t.Fatalf("%s result type is missing", name)
			}
			return typ
		}
		t.Fatalf("function %s was not installed\n%s", name, program.Dump())
		return Type{}
	}
	empty := result("a")
	if empty.ID == declared.ID || !empty.Valid() || empty.Kind != TypeTuple || empty.Elements == nil || len(empty.Elements) != 0 || empty.ElementNames != nil || empty.DefaultConstructor.Valid() {
		t.Fatalf("empty result = %#v", empty)
	}
	if result("b").ID != empty.ID {
		t.Fatalf("repeated empty tuples did not share an identity: %s", program.Dump())
	}
	count := 0
	for _, typ := range program.Types {
		if typ.Kind == TypeTuple && typ.ID != declared.ID {
			count++
		}
	}
	if count != 1 || len(program.Functions) != 2 {
		t.Fatalf("empty tuple count = %d\n%s", count, program.Dump())
	}
}

func TestParameterTupleTypesShareAnonymousIdentity(t *testing.T) {
	const input = "" +
		"a = fn(p: (Int, Int)) Int { 1 }\n" +
		"b = fn() (Int, Int) { 1 }\n" +
		"c = fn(p: (x: Int, y: Int)) Int { 1 }\n" +
		"d = fn(p: ()) Int { 1 }\n" +
		"e = fn() () { 1 }\n"
	src := source.NewSource([]byte(input), "main.tup")
	module, err := parse.Module(src, ast.NewModule("main"))
	if err != nil {
		t.Fatal(err)
	}
	program := &IndexedProgram{
		Scopes:       ScopeTable{{ID: ScopeID(1), Module: ModuleID(1), Kind: ScopeModule, Initial: true, Origin: testOrigin()}},
		Declarations: DeclarationTable{{ID: DeclID(10), Scope: ScopeID(1), Name: "Int", Kind: DeclType, Origin: testOrigin()}},
		Types:        TypeTable{{ID: TypeID(10), Declaration: DeclID(10), Name: "Int", Kind: TypeNominal, HomeModule: ModuleID(1), Origin: testOrigin()}},
	}
	installed, diagnostics := CompileParsedModuleFunctionDeclarations(program, module, ModuleID(1), ScopeID(1), SourceFileTable{{ID: FileID(1), Path: "main.tup"}}, DeclID(1))
	if !installed || len(diagnostics) != 0 {
		t.Fatalf("parameter tuples were not installed: installed=%t diagnostics=%#v\n%s", installed, diagnostics, program.Dump())
	}
	function := func(name string) Function {
		t.Helper()
		for _, function := range program.Functions {
			decl, ok := program.Declarations.Find(function.Declaration)
			if ok && decl.Name == name {
				return function
			}
		}
		t.Fatalf("function %s was not installed", name)
		return Function{}
	}
	typ := func(id TypeID) Type {
		t.Helper()
		found, ok := program.Types.Find(id)
		if !ok || !found.Valid() {
			t.Fatalf("type %d is missing or invalid", id)
		}
		return found
	}
	parameter := typ(function("a").Parameters[0].Type)
	result := typ(function("b").Result)
	if parameter.ID != result.ID || parameter.ElementNames != nil || !slices.Equal(parameter.Elements, []TypeID{10, 10}) {
		t.Fatalf("positional parameter and result did not share an identity: %#v %#v", parameter, result)
	}
	labeled := typ(function("c").Parameters[0].Type)
	if labeled.ID == parameter.ID || !slices.Equal(labeled.ElementNames, []string{"x", "y"}) {
		t.Fatalf("labeled parameter tuple = %#v", labeled)
	}
	emptyParameter := typ(function("d").Parameters[0].Type)
	emptyResult := typ(function("e").Result)
	if emptyParameter.ID != emptyResult.ID || emptyParameter.Elements == nil || len(emptyParameter.Elements) != 0 {
		t.Fatalf("empty parameter and result did not share a valid identity: %#v %#v", emptyParameter, emptyResult)
	}
}
