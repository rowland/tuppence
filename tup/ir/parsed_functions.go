package ir

import (
	"github.com/rowland/tuppence/tup/ast"
)

// CompileParsedModuleFunctionDeclarations installs parsed function identities.
// Parameter and result type lowering is intentionally a later pass.
func CompileParsedModuleFunctionDeclarations(program *IndexedProgram, module *ast.Module, moduleID ModuleID, scope ScopeID, files SourceFileTable, first DeclID) (bool, []Diagnostic) {
	if program == nil || module == nil {
		return false, nil
	}
	var declarations DeclarationTable
	var entries []ScopeEntry
	var functions FunctionTable
	var diagnostics []Diagnostic
	nextDecl := first
	nextFunction := nextFunctionID(program.Functions)
	for _, item := range module.TopLevelItems {
		declaration, ok := item.(*ast.FunctionDeclaration)
		if !ok || declaration.LHS == nil || declaration.LHS.Name == nil {
			continue
		}
		name := declaration.LHS.Name.Name
		origin := parsedFunctionOrigin(item, files)
		declarations = append(declarations, Declaration{ID: nextDecl, Scope: scope, Name: name, Kind: DeclFunction, Origin: origin})
		entries = append(entries, ScopeEntry{Name: name, Declaration: nextDecl, Offset: origin.Primary.Start})
		effect := EffectPure
		if declaration.Type != nil && declaration.Type.HasSideEffects {
			effect = Effectful
		}
		functions = append(functions, Function{ID: nextFunction, Declaration: nextDecl, Effect: effect, Origin: origin})
		nextDecl++
		nextFunction++
	}
	if len(diagnostics) != 0 {
		program.Diagnostics = append(program.Diagnostics, diagnostics...)
		return false, diagnostics
	}
	if len(declarations) == 0 {
		return true, nil
	}
	for i := range declarations {
		for _, existing := range program.Declarations {
			if existing.ID == declarations[i].ID || (existing.Scope == scope && existing.Name == declarations[i].Name) {
				return false, nil
			}
		}
	}
	for _, function := range functions {
		if _, exists := program.Functions.Find(function.ID); exists {
			return false, nil
		}
	}
	for i := range program.Scopes {
		if program.Scopes[i].ID == scope {
			program.Declarations = append(program.Declarations, declarations...)
			program.Scopes[i].Entries = append(program.Scopes[i].Entries, entries...)
			program.Functions = append(program.Functions, functions...)
			return true, nil
		}
	}
	return false, nil
}

func nextFunctionID(functions FunctionTable) FunctionID {
	var next FunctionID = 1
	for _, function := range functions {
		if function.ID >= next {
			next = function.ID + 1
		}
	}
	return next
}

func parsedFunctionOrigin(item ast.TopLevelItem, files SourceFileTable) Origin {
	file := FileID(0)
	if item != nil {
		for _, candidate := range files {
			if candidate.Path == item.Pos().Filename {
				file = candidate.ID
				break
			}
		}
		return Origin{Primary: Span{File: file, Start: uint32(item.Pos().Offset), End: uint32(item.End().Offset)}}
	}
	return Origin{}
}
