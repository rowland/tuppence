package ir

import "strings"

// ImportAlias binds one exported member of an imported module into a local scope.
type ImportAlias struct {
	Scope       ScopeID
	LocalName   string
	Module      ModuleID
	Declaration DeclID
	Source      ImportAliasSource
	Origin      Origin
	ImportPath  string // Decoded path, for a selective import.
	ExportName  string // Source member spelling, before local renaming.
}

// Valid reports whether the alias has valid identity and provenance.
func (a ImportAlias) Valid() bool {
	if !a.Scope.Valid() || strings.TrimSpace(a.LocalName) == "" || !a.Module.Valid() || !a.Declaration.Valid() || !a.Source.Valid() || !a.Origin.Valid() {
		return false
	}
	if a.Source == ImportAliasSourceSelective {
		return strings.TrimSpace(a.ImportPath) != "" && strings.TrimSpace(a.ExportName) != "" && a.Origin.Primary.Start < a.Origin.Primary.End
	}
	return a.ImportPath == "" && a.ExportName == ""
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
		_, ok := p.selectiveTypeAliasTarget(scope, alias)
		return ok
	}
	if alias.Source == ImportAliasSourceProlog {
		if !p.Prolog.Enabled || !p.Prolog.Includes(alias.Module) || scope.Kind != ScopeProlog {
			return false
		}
	} else if !moduleImports(p.Modules, scope.Module, alias.Module) {
		return false
	}
	declaration, ok := p.Declarations.Find(alias.Declaration)
	if !ok || !declaration.Exported {
		return false
	}
	owner, ok := p.Scopes.Find(declaration.Scope)
	return ok && owner.Module == alias.Module && moduleOwnsOrigin(p.Modules, scope.Module, alias.Origin)
}

// Check the selected export, not the canonical type's name or home module.
func (p IndexedProgram) selectiveTypeAliasTarget(scope Scope, alias ImportAlias) (TypeID, bool) {
	if alias.Source != ImportAliasSourceSelective || !alias.Valid() || scope.ID != alias.Scope || scope.Kind != ScopeModule || !scope.Initial || !moduleOwnsOrigin(p.Modules, scope.Module, alias.Origin) {
		return 0, false
	}
	target, ok := p.Modules.ResolveImport(scope.Module, alias.ImportPath, p.ModuleResolution)
	if !ok || target == scope.Module || target != alias.Module {
		return 0, false
	}
	for _, decl := range p.Declarations {
		if decl.Scope == scope.ID && decl.Name == alias.LocalName {
			return 0, false
		}
	}
	members := p.findExportedModuleTypeDeclarations(target, alias.ExportName)
	if len(members) != 1 || members[0] != alias.Declaration {
		return 0, false
	}
	return p.selectiveExportTarget(members[0])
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
