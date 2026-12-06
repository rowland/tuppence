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
}

// Valid reports whether the alias has valid identity and provenance.
func (a ImportAlias) Valid() bool {
	return a.Scope.Valid() && strings.TrimSpace(a.LocalName) != "" && a.Module.Valid() && a.Declaration.Valid() && a.Source.Valid() && a.Origin.Valid()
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
