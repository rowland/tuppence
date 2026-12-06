package ir

import (
	"github.com/rowland/tuppence/tup/ast"
	"github.com/rowland/tuppence/tup/source"
)

// BuildIndexedProgramReport builds a snapshot and returns its diagnostic report.
func BuildIndexedProgramReport(filenames []string, target CompilationTarget, prolog PrologConfig, sources map[FileID]*source.Source) (IndexedProgram, DiagnosticReport, []string) {
	program, invalid := BuildIndexedProgram(filenames, target, prolog)
	return program, program.DiagnosticReport(sources), invalid
}

// BuildIndexedProgramWithParsedModulesReport builds a snapshot, materializes
// parsed imports and declarations, and returns one source-aware diagnostic report.
func BuildIndexedProgramWithParsedModulesReport(filenames []string, target CompilationTarget, prolog PrologConfig, parsed map[ModuleID]*ast.Module, sources map[FileID]*source.Source) (IndexedProgram, DiagnosticReport, []string) {
	program, invalid := BuildIndexedProgram(filenames, target, prolog)
	program.compileParsedModules(parsed, sources)
	return program, program.DiagnosticReport(sources), invalid
}

func (program *IndexedProgram) compileParsedModules(parsed map[ModuleID]*ast.Module, sources map[FileID]*source.Source) {
	program.collectParsedImports(parsed)
	// Publish all module type batches before resolving function-local aliases.
	// Module type bodies still use the existing per-module resolution rules.
	for _, module := range program.Modules {
		if syntax := parsed[module.ID]; syntax != nil {
			CompileParsedModuleTypeDeclarations(program, syntax, module.ID, ScopeID(module.ID), program.SourceFiles, nextDeclarationID(program.Declarations), sources)
		}
	}
	for _, module := range program.Modules {
		if syntax := parsed[module.ID]; syntax != nil {
			CompileParsedModuleFunctionDeclarations(program, syntax, module.ID, ScopeID(module.ID), program.SourceFiles, nextDeclarationID(program.Declarations))
		}
	}
}

func (program *IndexedProgram) collectParsedImports(parsed map[ModuleID]*ast.Module) {
	for i := range program.Modules {
		module := &program.Modules[i]
		bindings, diagnostics := CollectModuleImports(parsed[module.ID], module.ID, program.Modules, program.ModuleResolution, program.SourceFiles)
		module.Imports = bindings
		program.Diagnostics = append(program.Diagnostics, diagnostics...)
	}
}

func nextDeclarationID(declarations DeclarationTable) DeclID {
	var next DeclID = 1
	for _, declaration := range declarations {
		if declaration.ID >= next {
			next = declaration.ID + 1
		}
	}
	return next
}

func BuildIndexedProgramWithParsedModules(filenames []string, target CompilationTarget, prolog PrologConfig, parsed map[ModuleID]*ast.Module) (IndexedProgram, []string) {
	program, invalid := BuildIndexedProgram(filenames, target, prolog)
	program.collectParsedImports(parsed)
	return program, invalid
}

func BuildIndexedProgramWithTypeReferencesReport(filenames []string, target CompilationTarget, prolog PrologConfig, references []TypeReference, sources map[FileID]*source.Source) (IndexedProgram, DiagnosticReport, []string) {
	program, invalid := BuildIndexedProgramWithTypeReferences(filenames, target, prolog, references)
	return program, program.DiagnosticReport(sources), invalid
}

// BuildInitialScopes creates a synthetic prolog scope and an initial module
// scope for each module. The module scope remains the stable module-derived ID.
func BuildInitialScopes(modules ModuleTable) ScopeTable {
	scopes := make(ScopeTable, 0, len(modules)*2)
	for _, module := range modules {
		prologID := ScopeID(0x80000000) | ScopeID(module.ID)
		scopes = append(scopes,
			Scope{ID: prologID, Module: module.ID, Kind: ScopeProlog, Origin: module.Origin},
			Scope{ID: ScopeID(module.ID), Parent: prologID, Module: module.ID, Kind: ScopeModule, Initial: true, Origin: module.Origin},
		)
	}
	return scopes
}

// BuildIndexedProgramWithTypeReferences builds a snapshot and records the
// parsed type references before returning it to later semantic passes.
func BuildIndexedProgramWithTypeReferences(filenames []string, target CompilationTarget, prolog PrologConfig, references []TypeReference) (IndexedProgram, []string) {
	program, invalid := BuildIndexedProgram(filenames, target, prolog)
	program.ResolveAndRecordTypeReferences(references)
	return program, invalid
}

// BuildIndexedProgram constructs the initial semantic snapshot from one target
// configuration, keeping source selection and import resolution consistent.
func BuildIndexedProgram(filenames []string, target CompilationTarget, prolog PrologConfig) (IndexedProgram, []string) {
	if target.PrimaryPath == "" {
		return IndexedProgram{}, []string{"primary module path is required"}
	}
	files, modules, invalid := BuildModuleIndexForTarget(filenames, target)
	program := IndexedProgram{
		Modules:          modules,
		SourceFiles:      files,
		Scopes:           BuildInitialScopes(modules),
		ModuleResolution: target.ModuleRoots,
		Prolog:           prolog,
	}
	primaryFound := false
	for _, module := range modules {
		if module.ResolutionPath() == target.PrimaryPath {
			program.PrimaryModule = module.ID
			primaryFound = true
			break
		}
	}
	if !primaryFound {
		invalid = append(invalid, target.PrimaryPath)
	}
	if prolog.Enabled && len(target.PrologPaths) > 0 {
		program.Prolog.Modules = nil
		program.Prolog.Architecture = target.Architecture
		roots := append([]string(nil), target.ModuleRoots.SearchPaths...)
		if target.ModuleRoots.ProgramRoot != "" {
			roots = append([]string{target.ModuleRoots.ProgramRoot}, roots...)
		}
		for _, path := range target.PrologPaths {
			found := false
			for _, module := range modules {
				if module.ResolutionPath() == path {
					program.Prolog.Modules = append(program.Prolog.Modules, module.ID)
					found = true
					break
				}
			}
			if !found {
				invalid = append(invalid, path)
				if len(files) > 0 {
					program.Diagnostics = append(program.Diagnostics, NewUnresolvedPrologDiagnostic(Origin{Primary: Span{File: files[0].ID}}, path, roots))
				}
			}
		}
	}
	return program, invalid
}
