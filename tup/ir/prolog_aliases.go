package ir

import (
	"fmt"
	"slices"
)

// AddPrologAliases installs a batch atomically after declarations are indexed.
func (p *IndexedProgram) AddPrologAliases(aliases []ImportAlias) bool {
	if p == nil {
		return false
	}
	originalLength := len(p.ImportAliases)
	for _, alias := range aliases {
		if !p.AddPrologAlias(alias) {
			p.ImportAliases = p.ImportAliases[:originalLength]
			return false
		}
	}
	return true
}

// Declaration and module ownership are validated later by IndexedProgram.Valid.
func (p *IndexedProgram) AddPrologAlias(alias ImportAlias) bool {
	if p == nil || !p.Prolog.Enabled || !p.Prolog.Includes(alias.Module) {
		return false
	}
	scope, ok := p.Scopes.Find(alias.Scope)
	if !ok || scope.Kind != ScopeProlog {
		return false
	}
	alias.Source = ImportAliasSourceProlog
	p.ImportAliases = append(p.ImportAliases, alias)
	return true
}

// Publish types before consumer type resolution, then values and functions
// once their declarations exist. Check uniqueness across both phases.
func (p *IndexedProgram) installPrologExports(exclusions []string, typesOnly bool) error {
	if p == nil || !p.Prolog.Enabled {
		return nil
	}
	for _, consumer := range p.Modules {
		if slices.Contains(exclusions, consumer.ResolutionPath()) {
			continue
		}
		moduleScope, ok := p.Scopes.Find(ScopeID(consumer.ID))
		if !ok || !moduleScope.Parent.Valid() {
			return fmt.Errorf("module %q has no prolog scope", consumer.Path)
		}
		var aliases []ImportAlias
		seen := make(map[string]bool)
		for _, providerID := range p.Prolog.Modules {
			for _, declaration := range p.Declarations {
				if !declaration.Exported || declaration.Scope != ScopeID(providerID) {
					continue
				}
				if seen[declaration.Name] {
					return fmt.Errorf("prolog name %q is overloaded or ambiguous; unsupported in this initial prolog slice", declaration.Name)
				}
				seen[declaration.Name] = true
				if (declaration.Kind == DeclType) != typesOnly {
					continue
				}
				aliases = append(aliases, ImportAlias{
					Scope: moduleScope.Parent, LocalName: declaration.Name,
					Module: providerID, Declaration: declaration.ID, Origin: moduleScope.Origin,
				})
			}
		}
		if len(aliases) != 0 && !p.AddPrologAliases(aliases) {
			return fmt.Errorf("cannot install prolog aliases for module %q", consumer.Path)
		}
	}
	return nil
}
