package ir

import (
	"testing"

	"github.com/rowland/tuppence/tup/ast"
	"github.com/rowland/tuppence/tup/source"
)

func TestCompileParsedModuleFunctionDeclarationsInstallsIdentity(t *testing.T) {
	src := source.NewSource([]byte("run = fn() _ {}"), "main.tup")
	name := ast.NewFunctionIdentifier("run", src, 0, 3)
	lhs := ast.NewFunctionDeclarationLHS(name, nil)
	functionType := ast.NewFunctionDeclarationType(false, nil, nil, true)
	declaration := ast.NewFunctionDeclaration(nil, lhs, functionType, nil)
	declaration.SetPos(src, 0, 16)
	module := ast.NewModule("main")
	module.AddTopLevelItem(declaration)
	program := &IndexedProgram{Scopes: ScopeTable{{ID: ScopeID(1), Module: ModuleID(1), Kind: ScopeModule, Initial: true, Origin: testOrigin()}}}
	installed, diagnostics := CompileParsedModuleFunctionDeclarations(program, module, ModuleID(1), ScopeID(1), SourceFileTable{{ID: FileID(1), Path: "main.tup"}}, DeclID(1))
	if !installed || len(diagnostics) != 0 || len(program.Declarations) != 1 || program.Declarations[0].Name != "run" || len(program.Functions) != 1 || program.Functions[0].Effect != EffectPure || program.Functions[0].Origin.Primary.File != FileID(1) {
		t.Fatalf("parsed function identity was not installed: installed=%t diagnostics=%#v program=%#v", installed, diagnostics, program)
	}
}
