package ir

func (p IndexedProgram) bodyScopeFunction(scope Scope) (Function, bool) {
	fn, ok := p.Functions.Find(scope.Function)
	if !ok {
		return Function{}, false
	}
	decl, ok := p.Declarations.Find(fn.Declaration)
	return fn, ok && decl.Kind == DeclFunction && decl.Scope == scope.Parent &&
		decl.Origin.Primary == scope.Origin.Primary && fn.Origin.Primary == scope.Origin.Primary
}

// ResolveValueReference resolves a bare value name in the indexed lexical
// environment. A selective or prolog import returns the original declaration, not a
// consumer binding. A nearer indexed name blocks lookup in parent scopes.
func (p IndexedProgram) ResolveValueReference(scope ScopeID, name string) (DeclID, bool) {
	if name == "" {
		return 0, false
	}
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
		if current.Function.Valid() {
			fn, ok := p.bodyScopeFunction(current)
			if !ok {
				return 0, false
			}
			if namedParameterIndex(fn.Parameters, name) >= 0 {
				return 0, false
			}
		}
		for _, alias := range p.ImportAliases {
			if alias.Scope != current.ID || alias.LocalName != name {
				continue
			}
			if alias.Source == ImportAliasSourceProlog && p.validImportAliasBinding(alias) {
				decl, found := p.Declarations.Find(alias.Declaration)
				if !found || decl.Kind != DeclValue || !decl.Valid() || !decl.hasSupportedValueTemplate() || !moduleOwnsOrigin(p.Modules, alias.Module, decl.Origin) {
					return 0, false
				}
				return decl.ID, true
			}
			if alias.Source == ImportAliasSourceSelective && p.validSelectiveValueAlias(current, alias) {
				return alias.Declaration, true
			}
			return 0, false
		}
		// A named module import also shadows the outer value.
		if current.Initial {
			if count, _, _ := p.lexicalNameBindings(current, name); count != 0 {
				return 0, false
			}
		}
		current, ok = p.Scopes.Find(current.Parent)
	}
	return 0, false
}
