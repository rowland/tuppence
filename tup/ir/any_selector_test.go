package ir

import (
	"testing"

	"github.com/rowland/tuppence/tup/ast"
	"github.com/rowland/tuppence/tup/parse"
	"github.com/rowland/tuppence/tup/source"
	"github.com/rowland/tuppence/tup/tok"
)

func TestCompileParsedModuleDoesNotMarkAnySelectorAsAnyFunction(t *testing.T) {
	src := source.NewSource([]byte("run[any] = fn(value: Int) Int { 0 }"), "main.tup")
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
	if !installed || len(diagnostics) != 0 || len(program.Functions) != 1 || program.Functions[0].Any {
		t.Fatalf("any selector was confused with an any parameter: installed=%t diagnostics=%#v functions=%#v", installed, diagnostics, program.Functions)
	}
}
