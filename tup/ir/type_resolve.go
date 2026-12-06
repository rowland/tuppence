package ir

// ResolveTypeName resolves one visible nominal type name in lexical scope.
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
	for current, ok := p.Scopes.Find(scope); ok && current.Kind == ScopeFunction; current, ok = p.Scopes.Find(current.Parent) {
		for _, entry := range current.Entries {
			if entry.Name == name {
				if decl, found := p.Declarations.Find(entry.Declaration); found && decl.Kind == DeclType {
					return decl.ID
				}
			}
		}
	}
	return 0
}

func (p IndexedProgram) findFunctionScopedTypeAlias(scope ScopeID, name string) (TypeAlias, bool) {
	if id := p.findFunctionScopedTypeDeclaration(scope, name); id.Valid() {
		return p.Aliases.Find(id)
	}
	return TypeAlias{}, false
}

func (p IndexedProgram) validReferencedTypeName(scope Scope, name string, typ Type) bool {
	resolved, ok := p.ResolveTypeName(scope.ID, name)
	return ok && resolved == typ.ID
}
