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

// CompileParsedModuleTypeDeclarations compiles a parsed module while deriving
// each declaration's source file from its AST node and the indexed file table.
func CompileParsedModuleTypeDeclarations(program *IndexedProgram, module *ast.Module, moduleID ModuleID, scope ScopeID, files SourceFileTable, first DeclID, sources map[FileID]*source.Source) (bool, DiagnosticReport) {
	if module == nil {
		if program == nil {
			return false, NewDiagnosticReport(nil, sources)
		}
		return false, program.DiagnosticReport(sources)
	}
	var declarations []*ast.TypeDeclaration
	var declarationFiles []FileID
	fallback := FileID(0)
	if len(files) != 0 {
		fallback = files[0].ID
	}
	for _, item := range module.TopLevelItems {
		var declaration *ast.TypeDeclaration
		switch item := item.(type) {
		case *ast.TypeDeclaration:
			declaration = item
		case *ast.ExportTypeDeclaration:
			copy := item.Type
			declaration = &copy
		}
		if declaration == nil {
			continue
		}
		file := fallback
		if item != nil {
			filename := item.Pos().Filename
			if filename == "" {
				filename = declaration.Pos().Filename
			}
			for _, candidate := range files {
				if candidate.Path == filename {
					file = candidate.ID
					break
				}
			}
		}
		declarations = append(declarations, declaration)
		declarationFiles = append(declarationFiles, file)
	}
	collected := CollectedTypeDeclarations{}
	next := uint32(first)
	for i, declaration := range declarations {
		part := CollectTypeDeclarations(moduleID, scope, declarationFiles[i], DeclID(next), []*ast.TypeDeclaration{declaration})
		collected.Declarations = append(collected.Declarations, part.Declarations...)
		collected.Entries = append(collected.Entries, part.Entries...)
		collected.Types = append(collected.Types, part.Types...)
		collected.References = append(collected.References, part.References...)
		collected.Structured = append(collected.Structured, part.Structured...)
		collected.Diagnostics = append(collected.Diagnostics, part.Diagnostics...)
		next++
	}
	if program == nil {
		return false, NewDiagnosticReport(collected.Diagnostics, sources)
	}
	return program.InstallCollectedTypeDeclarationsReport(moduleID, collected, sources)
}

// CompileModuleTypeDeclarations compiles type declarations directly from a parsed module.
func CompileModuleTypeDeclarations(program *IndexedProgram, module *ast.Module, moduleID ModuleID, scope ScopeID, file FileID, first DeclID, sources map[FileID]*source.Source) (bool, DiagnosticReport) {
	declarations := CollectModuleTypeDeclarations(module, moduleID, scope, file, first)
	return CompileTypeDeclarations(program, moduleID, scope, file, first, declarations, sources)
}
