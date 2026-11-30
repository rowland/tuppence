package ir

import (
	"github.com/rowland/tuppence/tup/ast"
	"github.com/rowland/tuppence/tup/source"
)

// CompileTypeDeclarations collects, installs, and reports type declarations as one semantic step.
func CompileTypeDeclarations(program *IndexedProgram, module ModuleID, scope ScopeID, file FileID, first DeclID, declarations []*ast.TypeDeclaration, sources map[FileID]*source.Source) (bool, DiagnosticReport) {
	collected := CollectTypeDeclarations(module, scope, file, first, declarations)
	if program == nil {
		return false, NewDiagnosticReport(collected.Diagnostics, sources)
	}
	return program.InstallCollectedTypeDeclarationsReport(module, collected, sources)
}
