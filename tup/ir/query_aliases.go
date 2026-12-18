package ir

import (
	"iter"
	"slices"
)

type moduleFileKey struct {
	module ModuleID
	file   FileID
}
type importEdge struct{ source, target ModuleID }

type aliasNames struct {
	scopedDeclarations map[scopedFunctionName][]int
	moduleExports      map[moduleSpelling][]int
	extraSignatures    map[DeclID][]int
	modulePaths        map[string]int
	moduleFiles        map[moduleFileKey]bool
	importedModules    map[importEdge]bool
	prologModules      map[ModuleID]bool
}

func (x *aliasNames) buildAliasNames(p IndexedProgram) {
	x.scopedDeclarations = make(map[scopedFunctionName][]int)
	x.moduleExports = make(map[moduleSpelling][]int)
	// Entries need not cover declarations on partial snapshots. In particular,
	// an export missing its signature must still participate in completeness.
	for i, d := range p.Declarations {
		key := scopedFunctionName{d.Scope, d.Name}
		x.scopedDeclarations[key] = append(x.scopedDeclarations[key], i)
		if !d.Exported {
			continue
		}
		if s, ok := p.findScope(d.Scope); ok && s.Kind == ScopeModule {
			k := moduleSpelling{s.Module, d.Name}
			x.moduleExports[k] = append(x.moduleExports[k], i)
		}
	}
	// Raw completeness accepts any usable signature, not only the first.
	for i, f := range p.Functions {
		if p.index.byDeclaration[f.Declaration] != i {
			if x.extraSignatures == nil {
				x.extraSignatures = make(map[DeclID][]int)
			}
			x.extraSignatures[f.Declaration] = append(x.extraSignatures[f.Declaration], i)
		}
	}
	x.modulePaths = positions(p.Modules, Module.ResolutionPath)
	x.moduleFiles = make(map[moduleFileKey]bool)
	x.importedModules = make(map[importEdge]bool)
	for i, m := range p.Modules {
		if p.index.modules[m.ID] != i {
			continue
		}
		for _, file := range m.Files {
			x.moduleFiles[moduleFileKey{m.ID, file}] = true
		}
		for _, b := range m.Imports {
			x.importedModules[importEdge{m.ID, b.Target}] = true
		}
	}
	x.prologModules = make(map[ModuleID]bool)
	for _, id := range p.Prolog.Modules {
		x.prologModules[id] = true
	}
}

func (p IndexedProgram) scopedDecls(scope ScopeID, name string) iter.Seq[Declaration] {
	if p.index == nil {
		return slices.Values(p.Declarations)
	}
	return p.declarationRows(p.index.scopedDeclarations[scopedFunctionName{scope, name}])
}
func (p IndexedProgram) exportDecls(module ModuleID, name string) iter.Seq[Declaration] {
	if p.index == nil {
		return slices.Values(p.Declarations)
	}
	return p.declarationRows(p.index.moduleExports[moduleSpelling{module, name}])
}
func (p IndexedProgram) declarationRows(rows []int) iter.Seq[Declaration] {
	return func(yield func(Declaration) bool) {
		for _, i := range rows {
			if !yield(p.Declarations[i]) {
				return
			}
		}
	}
}

func (p IndexedProgram) hasExportSignature(module ModuleID, id DeclID) bool {
	usable := func(fn Function) bool {
		return fn.Declaration == id && fn.Valid() && p.moduleOwnsOrigin(module, fn.Origin)
	}
	if p.index == nil {
		return slices.ContainsFunc(p.Functions, usable)
	}
	if i, ok := p.index.byDeclaration[id]; ok && usable(p.Functions[i]) {
		return true
	}
	for _, i := range p.index.extraSignatures[id] {
		if usable(p.Functions[i]) {
			return true
		}
	}
	return false
}

func (p IndexedProgram) moduleOwnsOrigin(id ModuleID, o Origin) bool {
	if p.index == nil {
		return moduleOwnsOrigin(p.Modules, id, o)
	}
	return p.index.moduleFiles[moduleFileKey{id, o.Primary.File}]
}
func (p IndexedProgram) moduleImports(source, target ModuleID) bool {
	if p.index == nil {
		return moduleImports(p.Modules, source, target)
	}
	return p.index.importedModules[importEdge{source, target}]
}
func (p IndexedProgram) prologIncludes(module ModuleID) bool {
	if p.index == nil {
		return p.Prolog.Includes(module)
	}
	return p.Prolog.Enabled && p.index.prologModules[module]
}
func (p IndexedProgram) resolveAliasImport(current ModuleID, requested string) (ModuleID, bool) {
	if p.index == nil {
		return p.Modules.ResolveImport(current, requested, p.ModuleResolution)
	}
	m, ok := p.findModule(current)
	if !ok || !current.Valid() {
		return 0, false
	}
	for _, path := range p.ModuleResolution.Candidates(m.ResolutionPath(), requested) {
		if i, ok := p.index.modulePaths[path]; ok {
			return p.Modules[i].ID, true
		}
	}
	return 0, false
}
