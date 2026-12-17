package ir

import (
	"slices"
	"strings"
)

// ImportAlias binds one exported member or overload set into a local scope.
type ImportAlias struct {
	Scope       ScopeID
	LocalName   string
	Module      ModuleID
	Declaration DeclID
	Source      ImportAliasSource
	Origin      Origin
	ImportPath  string   // Decoded path, for a selective import.
	ExportName  string   // Source member spelling, before local renaming.
	Overloads   []DeclID // Canonical declarations of a selective or prolog overload set, in declaration order.
}

// Valid reports whether the alias has valid identity and provenance.
func (a ImportAlias) Valid() bool {
	if !a.Scope.Valid() || strings.TrimSpace(a.LocalName) == "" || !a.Module.Valid() || !a.Source.Valid() || !a.Origin.Valid() {
		return false
	}
	if a.Source == ImportAliasSourceProlog && len(a.Overloads) > 0 {
		if len(a.Overloads) < 2 || a.Declaration.Valid() || a.ImportPath != "" || a.ExportName != "" {
			return false
		}
	} else if a.Source == ImportAliasSourceSelective {
		if a.Declaration.Valid() == (len(a.Overloads) != 0) || strings.TrimSpace(a.ImportPath) == "" || strings.TrimSpace(a.ExportName) == "" || a.Origin.Primary.Start >= a.Origin.Primary.End {
			return false
		}
	} else {
		return a.Declaration.Valid() && len(a.Overloads) == 0 && a.ImportPath == "" && a.ExportName == ""
	}
	for i, id := range a.Overloads {
		if !id.Valid() || slices.Contains(a.Overloads[:i], id) {
			return false
		}
	}
	return true
}

func (p IndexedProgram) validImportAliasBinding(alias ImportAlias) bool {
	scope, ok := p.Scopes.Find(alias.Scope)
	if !alias.Valid() || !ok {
		return false
	}
	for _, entry := range scope.Entries {
		if entry.Name == alias.LocalName {
			return false
		}
	}
	if alias.Source == ImportAliasSourceSelective {
		if len(alias.Overloads) != 0 {
			return p.validSelectiveFunctionAlias(scope, alias)
		}
		if decl, ok := p.Declarations.Find(alias.Declaration); ok && decl.Kind == DeclValue {
			return p.validSelectiveValueAlias(scope, alias)
		}
		_, ok := p.selectiveTypeAliasTarget(scope, alias)
		return ok
	}
	if !p.unambiguousImportAlias(alias) {
		return false
	}
	if alias.Source == ImportAliasSourceProlog {
		if !p.Prolog.Enabled || !p.Prolog.Includes(alias.Module) || scope.Kind != ScopeProlog {
			return false
		}
		if len(alias.Overloads) > 0 {
			members, complete := p.findExportedModuleFunctionDeclarations(alias.Module, alias.LocalName)
			return complete && slices.Equal(alias.Overloads, members) && moduleOwnsOrigin(p.Modules, scope.Module, alias.Origin)
		}
	} else if !moduleImports(p.Modules, scope.Module, alias.Module) {
		return false
	}
	declaration, ok := p.Declarations.Find(alias.Declaration)
	if !ok || !declaration.Exported {
		return false
	}
	// A single declaration may not stand in for a whole overload set.
	if alias.Source == ImportAliasSourceProlog && declaration.Kind == DeclFunction {
		for _, other := range p.Declarations {
			if other.ID != declaration.ID && other.Scope == declaration.Scope && other.Name == declaration.Name && other.Exported && other.Kind == DeclFunction {
				return false
			}
		}
	}
	owner, ok := p.Scopes.Find(declaration.Scope)
	return ok && owner.Module == alias.Module && moduleOwnsOrigin(p.Modules, scope.Module, alias.Origin)
}

// Check the selected export, not the canonical type's name or home module.
func (p IndexedProgram) selectiveTypeAliasTarget(scope Scope, alias ImportAlias) (TypeID, bool) {
	if !alias.Declaration.Valid() || !p.validSelectiveAliasSite(scope, alias) {
		return 0, false
	}
	members := p.findExportedModuleTypeDeclarations(alias.Module, alias.ExportName)
	if len(members) != 1 || members[0] != alias.Declaration {
		return 0, false
	}
	return p.selectiveExportTarget(alias.Declaration)
}

func (p IndexedProgram) validSelectiveAliasSite(scope Scope, alias ImportAlias) bool {
	if alias.Source != ImportAliasSourceSelective || !alias.Valid() || scope.ID != alias.Scope || scope.Kind != ScopeModule || !scope.Initial || !moduleOwnsOrigin(p.Modules, scope.Module, alias.Origin) {
		return false
	}
	target, ok := p.Modules.ResolveImport(scope.Module, alias.ImportPath, p.ModuleResolution)
	if !ok || target == scope.Module || target != alias.Module {
		return false
	}
	for _, decl := range p.Declarations {
		if decl.Scope == scope.ID && decl.Name == alias.LocalName {
			return false
		}
	}
	return true
}

func (p IndexedProgram) validSelectiveFunctionAlias(scope Scope, alias ImportAlias) bool {
	if len(alias.Overloads) == 0 || !p.validSelectiveAliasSite(scope, alias) || !p.unambiguousImportAlias(alias) {
		return false
	}
	owner, ok := p.Modules.Find(scope.Module)
	if !ok || slices.ContainsFunc(owner.Imports, func(binding ImportBinding) bool { return binding.LocalName == alias.LocalName }) {
		return false
	}
	members, complete := p.findExportedModuleFunctionDeclarations(alias.Module, alias.ExportName)
	return complete && slices.Equal(alias.Overloads, members)
}

func (p IndexedProgram) validSelectiveValueAlias(scope Scope, alias ImportAlias) bool {
	if !p.validSelectiveAliasSite(scope, alias) || !p.unambiguousImportAlias(alias) {
		return false
	}
	owner, ok := p.Modules.Find(scope.Module)
	if !ok || slices.ContainsFunc(owner.Imports, func(binding ImportBinding) bool { return binding.LocalName == alias.LocalName }) {
		return false
	}
	decl, ok := p.findExportedModuleValue(alias.Module, alias.ExportName)
	return ok && decl.ID == alias.Declaration && decl.hasSupportedValueTemplate()
}

func (p IndexedProgram) findExportedModuleValue(module ModuleID, name string) (Declaration, bool) {
	decl, ok := p.findModuleValue(module, name)
	if !ok || !decl.Exported {
		return Declaration{}, false
	}
	return decl, true
}

func (p IndexedProgram) findModuleValue(module ModuleID, name string) (Declaration, bool) {
	var found Declaration
	for _, owner := range p.Scopes {
		if owner.Module != module || owner.Kind != ScopeModule || !owner.Initial {
			continue
		}
		for _, entry := range owner.Entries {
			if entry.Name != name {
				continue
			}
			decl, ok := p.Declarations.Find(entry.Declaration)
			if found.ID.Valid() || !ok || decl.Scope != owner.ID || decl.Name != name || decl.Kind != DeclValue ||
				decl.OwnerType.Valid() || !decl.Valid() || !moduleOwnsOrigin(p.Modules, module, decl.Origin) {
				return Declaration{}, false
			}
			found = decl
		}
	}
	return found, found.ID.Valid()
}

// A binding's spelling must be unambiguous regardless of the competing row's
// source. A selective overload set is stored in one row, not one per overload.
func (p IndexedProgram) unambiguousImportAlias(alias ImportAlias) bool {
	matches := 0
	for _, binding := range p.ImportAliases {
		if binding.Scope == alias.Scope && binding.LocalName == alias.LocalName {
			matches++
			if matches > 1 {
				return false
			}
		}
	}
	return true
}

// The completeness flag distinguishes an absent export from one whose
// declarations exist but do not all have usable signatures.
func (p IndexedProgram) findExportedModuleFunctionDeclarations(module ModuleID, name string) ([]DeclID, bool) {
	var members []DeclID
	for _, decl := range p.Declarations {
		if decl.Kind != DeclFunction || !decl.Exported || decl.Name != name {
			continue
		}
		owner, ok := p.Scopes.Find(decl.Scope)
		if !ok || owner.Module != module || owner.Kind != ScopeModule || !owner.Initial {
			continue
		}
		if !moduleOwnsOrigin(p.Modules, module, decl.Origin) || !slices.ContainsFunc(p.Functions, func(fn Function) bool {
			return fn.Declaration == decl.ID && fn.Valid() && moduleOwnsOrigin(p.Modules, module, fn.Origin)
		}) {
			return nil, false
		}
		members = append(members, decl.ID)
	}
	return members, true
}

func (p IndexedProgram) selectiveExportTarget(decl DeclID) (TypeID, bool) {
	types := p.appendSelectorTypes(nil, decl)
	if len(types) != 1 {
		return 0, false
	}
	typ, ok := p.Types.Find(types[0])
	// Parsed structural declarations bind their root through a TypeAlias
	// whose target has the declaration-derived ID. Do not admit anonymous
	// signature types or widen named-import RHSs to structured targets.
	return types[0], ok && (typ.Kind == TypeNominal || typ.Kind == TypeTuple && typ.ID == TypeID(decl) && typ.Valid())
}
