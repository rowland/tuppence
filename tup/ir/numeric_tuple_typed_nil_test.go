package ir

import (
	"testing"

	"github.com/rowland/tuppence/tup/ast"
	"github.com/rowland/tuppence/tup/parse"
	"github.com/rowland/tuppence/tup/source"
)

// A typed-nil exported function in a caller-built module must not panic on a
// valid root scope, even when a numeric tuple preflight runs in the same module.
func TestCompileParsedFunctionsTypedNilExportOnValidRootDoesNotPanic(t *testing.T) {
	module := ast.NewModule("main")
	if _, err := parse.Module(source.NewSource([]byte("x = (0: 1)\n"), "main.tup"), module); err != nil {
		t.Fatal(err)
	}
	var fn *ast.ExportFunctionDeclaration
	module.TopLevelItems = append(module.TopLevelItems, fn)
	program := IndexedProgram{Scopes: []Scope{{ID: 999, Module: 1}}}
	CompileParsedModuleFunctionDeclarations(&program, module, 1, 999, SourceFileTable{{ID: 1, Path: "main.tup"}}, 1)
}
