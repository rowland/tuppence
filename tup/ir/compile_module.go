package ir

import (
	"github.com/rowland/tuppence/tup/ast"
	"github.com/rowland/tuppence/tup/source"
)

// CollectModuleTypeDeclarations extracts type declarations from a parsed module.
func CollectModuleTypeDeclarations(module *ast.Module, moduleID ModuleID, scope ScopeID, file FileID, first DeclID) []*ast.TypeDeclaration {
	if module == nil {
		return nil
	}
	declarations := make([]*ast.TypeDeclaration, 0)
	for _, item := range module.TopLevelItems {
		switch item := item.(type) {
		case *ast.TypeDeclaration:
			declarations = append(declarations, item)
		case *ast.ExportTypeDeclaration:
			declaration := item.Type
			declarations = append(declarations, &declaration)
		}
	}
	return declarations
}

// CompileModuleTypeDeclarations compiles type declarations directly from a parsed module.
func CompileModuleTypeDeclarations(program *IndexedProgram, module *ast.Module, moduleID ModuleID, scope ScopeID, file FileID, first DeclID, sources map[FileID]*source.Source) (bool, DiagnosticReport) {
	declarations := CollectModuleTypeDeclarations(module, moduleID, scope, file, first)
	return CompileTypeDeclarations(program, moduleID, scope, file, first, declarations, sources)
}
