package ir

// lexicalNameBindings counts bindings before their kind or provenance is checked.
func (p IndexedProgram) lexicalNameBindings(scope Scope, name string) (int, ScopeEntry, ImportAlias) {
	count := 0
	var entry ScopeEntry
	var imported ImportAlias
	for _, candidate := range p.namedEntries(scope, name) {
		if candidate.Name == name {
			count++
			entry = candidate
		}
	}
	for _, alias := range p.namedAliases(scope.ID, name) {
		if alias.Scope == scope.ID && alias.LocalName == name {
			count++
			imported = alias
		}
	}
	if scope.Kind == ScopeModule && scope.Initial {
		if module, ok := p.findModule(scope.Module); ok {
			for _, binding := range p.namedImports(module, name) {
				if binding.LocalName == name {
					count++
				}
			}
		}
	}
	return count, entry, imported
}

func (p IndexedProgram) moduleScopeTypeDeclaration(moduleScope ScopeID, name string) (DeclID, bool) {
	module, ok := p.findScope(moduleScope)
	if !ok || !module.Initial || name == "" {
		return 0, false
	}
	for _, entry := range module.Entries {
		if entry.Name != name {
			continue
		}
		decl, found := p.findDeclaration(entry.Declaration)
		if found && decl.Kind == DeclType {
			return decl.ID, true
		}
	}
	return 0, false
}

// ResolveTypeName resolves one visible type name in lexical scope.
// Ambiguous names are rejected rather than selecting by storage or table order.
func (p IndexedProgram) ResolveTypeName(scope ScopeID, name string) (TypeID, bool) {
	matches := p.FindTypeCandidates(scope, name)
	if len(matches) != 1 {
		return 0, false
	}
	return matches[0], true
}

// Find the nearest modeled local type declaration, including aliases whose RHS
// has not been resolved yet. Module-level type lookup remains unchanged.
func (p IndexedProgram) findFunctionScopedTypeDeclaration(scope ScopeID, name string) DeclID {
	seen := make(map[ScopeID]bool)
	for current, ok := p.findScope(scope); ok; current, ok = p.findScope(current.Parent) {
		if seen[current.ID] {
			return 0
		}
		seen[current.ID] = true
		switch current.Kind {
		case ScopeBlock, ScopeLoop:
			// These scopes can enclose a use even though local type alias
			// declarations are currently modeled only in function scopes.
			continue
		case ScopeFunction:
		default:
			return 0
		}
		for _, entry := range p.namedEntries(current, name) {
			if entry.Name == name {
				if decl, found := p.findDeclaration(entry.Declaration); found && decl.Kind == DeclType {
					return decl.ID
				}
			}
		}
	}
	return 0
}

func (p IndexedProgram) findFunctionScopedTypeAlias(scope ScopeID, name string) (TypeAlias, bool) {
	if id := p.findFunctionScopedTypeDeclaration(scope, name); id.Valid() {
		return p.findTypeAlias(id)
	}
	return TypeAlias{}, false
}

func (p IndexedProgram) validReferencedTypeName(scope Scope, name string, typ Type) bool {
	resolved, ok := p.ResolveTypeName(scope.ID, name)
	return ok && resolved == typ.ID
}
