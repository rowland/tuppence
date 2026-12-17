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
		// A nonnegative entry indexes a function row in this batch. Other
		// names are reserved, including types installed in the first pass.
		seen := make(map[string]int)
		for _, providerID := range p.Prolog.Modules {
			for _, declaration := range p.Declarations {
				if !declaration.Exported || declaration.Scope != ScopeID(providerID) {
					continue
				}
				if index, found := seen[declaration.Name]; found {
					if index < 0 || declaration.Kind != DeclFunction || aliases[index].Module != providerID {
						return fmt.Errorf("ambiguous prolog name %q", declaration.Name)
					}
					alias := &aliases[index]
					if alias.Declaration.Valid() {
						alias.Overloads = []DeclID{alias.Declaration}
						alias.Declaration = 0
					}
					alias.Overloads = append(alias.Overloads, declaration.ID)
					continue
				}
				seen[declaration.Name] = -1
				if (declaration.Kind == DeclType) != typesOnly {
					continue
				}
				if declaration.Kind == DeclFunction {
					seen[declaration.Name] = len(aliases)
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
