package ir

import "slices"

// ResolveValueReference resolves a bare value name in the indexed lexical
// environment. A selective import returns the original declaration, not a
// consumer binding. A nearer indexed name blocks lookup in parent scopes.
func (p IndexedProgram) ResolveValueReference(scope ScopeID, name string) (DeclID, bool) {
	current, ok := p.Scopes.Find(scope)
	module := current.Module
	for steps := 0; ok && current.Module == module && steps < len(p.Scopes); steps++ {
		var local DeclID
		for _, entry := range current.Entries {
			if entry.Name != name {
				continue
			}
			decl, ok := p.Declarations.Find(entry.Declaration)
			if local.Valid() || !ok || decl.Kind != DeclValue || decl.Scope != current.ID || decl.Name != name ||
				!decl.Valid() || !moduleOwnsOrigin(p.Modules, module, decl.Origin) {
				return 0, false
			}
			local = decl.ID
		}
		if local.Valid() {
			return local, true
		}
		if slices.Contains(current.ParameterShadows, name) {
			return 0, false
		}
		for _, alias := range p.ImportAliases {
			if alias.Scope != current.ID || alias.LocalName != name {
				continue
			}
			if alias.Source == ImportAliasSourceSelective && p.validSelectiveValueAlias(current, alias) {
				return alias.Declaration, true
			}
			return 0, false
		}
		current, ok = p.Scopes.Find(current.Parent)
	}
	return 0, false
}
