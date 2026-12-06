package ir

import (
	"maps"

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
	collected := collectParsedModuleTypes(module, moduleID, scope, files, first)
	if program == nil {
		return false, NewDiagnosticReport(collected.Diagnostics, sources)
	}
	installed := program.installParsedModuleTypes(moduleID, collected, nil)
	return installed, program.DiagnosticReport(sources)
}

func collectParsedModuleTypes(module *ast.Module, moduleID ModuleID, scope ScopeID, files SourceFileTable, first DeclID) CollectedTypeDeclarations {
	collected := CollectedTypeDeclarations{}
	next := uint32(first)
	fallback := FileID(0)
	if len(files) != 0 {
		fallback = files[0].ID
	}
	for _, item := range module.TopLevelItems {
		var declaration *ast.TypeDeclaration
		var exported bool
		switch item := item.(type) {
		case *ast.TypeDeclaration:
			declaration = item
		case *ast.ExportTypeDeclaration:
			copy := item.Type
			declaration = &copy
			exported = true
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
			if filename == "" && declaration.LHS != nil && declaration.LHS.Name != nil {
				filename = declaration.LHS.Name.Pos().Filename
			}
			for _, candidate := range files {
				if candidate.Path == filename {
					file = candidate.ID
					break
				}
			}
		}
		part := CollectTypeDeclarations(moduleID, scope, file, DeclID(next), []*ast.TypeDeclaration{declaration})
		for j := range part.Declarations {
			part.Declarations[j].Exported = exported
		}
		collected.Declarations = append(collected.Declarations, part.Declarations...)
		collected.Entries = append(collected.Entries, part.Entries...)
		collected.Types = append(collected.Types, part.Types...)
		collected.References = append(collected.References, part.References...)
		if part.qualifiers != nil {
			if collected.qualifiers == nil {
				collected.qualifiers = make(map[TypeReferenceID]string)
			}
			maps.Copy(collected.qualifiers, part.qualifiers)
		}
		collected.Structured = append(collected.Structured, part.Structured...)
		collected.Diagnostics = append(collected.Diagnostics, part.Diagnostics...)
		next++
	}
	return collected
}

func (p *IndexedProgram) installParsedModuleTypes(module ModuleID, collected CollectedTypeDeclarations, dependencyErrors map[TypeReferenceID]Diagnostic) bool {
	before := len(p.Diagnostics)
	installed := p.installCollectedTypeDeclarations(module, collected, dependencyErrors)
	if !installed && collected.qualifiers != nil && len(p.Diagnostics) == before && len(collected.Declarations) != 0 {
		p.Diagnostics = append(p.Diagnostics, Diagnostic{Severity: SeverityError, Code: "MODULE_TYPE_BATCH_INVALID",
			Message: "module type declarations could not be installed as a valid batch", Origin: collected.Declarations[0].Origin})
	}
	return installed
}

// CompileModuleTypeDeclarations compiles type declarations directly from a parsed module.
func CompileModuleTypeDeclarations(program *IndexedProgram, module *ast.Module, moduleID ModuleID, scope ScopeID, file FileID, first DeclID, sources map[FileID]*source.Source) (bool, DiagnosticReport) {
	declarations := CollectModuleTypeDeclarations(module, moduleID, scope, file, first)
	return CompileTypeDeclarations(program, moduleID, scope, file, first, declarations, sources)
}
