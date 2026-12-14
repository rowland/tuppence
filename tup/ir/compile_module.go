package ir

import (
	"maps"

	"github.com/rowland/tuppence/tup/ast"
	"github.com/rowland/tuppence/tup/source"
)

// CollectModuleTypeDeclarations extracts type declarations from a parsed module.
func CollectModuleTypeDeclarations(module *ast.Module, moduleID ModuleID, scope ScopeID, file FileID, first DeclID) []*ast.TypeDeclaration {
	declarations, _ := moduleTypeDeclarations(module)
	return declarations
}

func moduleTypeDeclarations(module *ast.Module) ([]*ast.TypeDeclaration, map[*ast.TypeDeclaration]bool) {
	if module == nil {
		return nil, nil
	}
	declarations := make([]*ast.TypeDeclaration, 0)
	var exported map[*ast.TypeDeclaration]bool
	for _, item := range module.TopLevelItems {
		switch item := item.(type) {
		case *ast.TypeDeclaration:
			declarations = append(declarations, item)
		case *ast.ExportTypeDeclaration:
			if item == nil {
				continue
			}
			declaration := item.Type
			declarations = append(declarations, &declaration)
			if exported == nil {
				exported = make(map[*ast.TypeDeclaration]bool)
			}
			exported[&declaration] = true
		}
	}
	return declarations, exported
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
	collected := CollectedTypeDeclarations{syntax: module}
	internalVisible := moduleHasInternalNamespace(module)
	decls, _ := moduleTypeDeclarations(module)
	contracts := contractNames(decls)
	next := uint32(first)
	fallback := FileID(0)
	if len(files) != 0 {
		fallback = files[0].ID
	}
	for _, item := range module.TopLevelItems {
		// Index the name before resolving signatures so forward references
		// and arrays of named functions work in either source order.
		if fn, public := namedFunctionType(item); fn != nil && fn.Name != nil {
			next++
			origin := parsedFunctionOriginNode(fn.Name, files)
			d := Declaration{ID: DeclID(next), Name: fn.Name.Name, Scope: scope, Kind: DeclType, Exported: public, Origin: origin}
			collected.Declarations = append(collected.Declarations, d)
			collected.Entries = append(collected.Entries, ScopeEntry{Name: d.Name, Declaration: d.ID})
			collected.Types = append(collected.Types, Type{ID: TypeID(d.ID), Name: d.Name, Kind: TypeNominal, Declaration: d.ID, HomeModule: moduleID, Origin: origin})
			continue
		}
		var declaration *ast.TypeDeclaration
		var exported bool
		switch item := item.(type) {
		case *ast.TypeDeclaration:
			declaration = item
		case *ast.ExportTypeDeclaration:
			if item == nil {
				continue
			}
			copy := item.Type
			declaration = &copy
			exported = true
		}
		if declaration == nil || declaration.LHS != nil && declaration.LHS.Name != nil && contracts[declaration.LHS.Name.Name] {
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
		part := collectTypeDeclarations(moduleID, scope, file, DeclID(next), []*ast.TypeDeclaration{declaration}, map[*ast.TypeDeclaration]bool{declaration: exported}, internalVisible)
		for j := range part.Declarations {
			part.Declarations[j].Exported = exported
		}
		collected.Declarations = append(collected.Declarations, part.Declarations...)
		collected.Entries = append(collected.Entries, part.Entries...)
		collected.Types = append(collected.Types, part.Types...)
		collected.templates = append(collected.templates, part.templates...)
		collected.References = append(collected.References, part.References...)
		if part.importRHS != nil {
			if collected.importRHS == nil {
				collected.importRHS = make(map[TypeReferenceID]collectedTypeImport)
			}
			maps.Copy(collected.importRHS, part.importRHS)
		}
		collected.Structured = append(collected.Structured, part.Structured...)
		collected.PendingDefaults = append(collected.PendingDefaults, part.PendingDefaults...)
		collected.Diagnostics = append(collected.Diagnostics, part.Diagnostics...)
		next++
	}
	return collected
}

func (p *IndexedProgram) installParsedModuleTypes(module ModuleID, collected CollectedTypeDeclarations, dependencyErrors map[TypeReferenceID]Diagnostic) bool {
	before := len(p.Diagnostics)
	installed := p.installCollectedTypeDeclarations(module, collected, dependencyErrors)
	if !installed && collected.importRHS != nil && len(p.Diagnostics) == before && len(collected.Declarations) != 0 {
		p.Diagnostics = append(p.Diagnostics, Diagnostic{Severity: SeverityError, Code: "MODULE_TYPE_BATCH_INVALID",
			Message: "module type declarations could not be installed as a valid batch", Origin: collected.Declarations[0].Origin})
	}
	return installed
}

// CompileModuleTypeDeclarations compiles type declarations directly from a parsed module.
func CompileModuleTypeDeclarations(program *IndexedProgram, module *ast.Module, moduleID ModuleID, scope ScopeID, file FileID, first DeclID, sources map[FileID]*source.Source) (bool, DiagnosticReport) {
	declarations, exported := moduleTypeDeclarations(module)
	collected := collectTypeDeclarations(moduleID, scope, file, first, declarations, exported, moduleHasInternalNamespace(module))
	if program == nil {
		return false, NewDiagnosticReport(collected.Diagnostics, sources)
	}
	return program.InstallCollectedTypeDeclarationsReport(moduleID, collected, sources)
}
