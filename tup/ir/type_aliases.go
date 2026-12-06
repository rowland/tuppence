package ir

import "slices"

// TypeAlias is a declaration-level name for an existing semantic type. It
// does not introduce a new TypeID.
type TypeAlias struct {
	Declaration    DeclID
	Target         TypeID
	Origin         Origin
	NamedImportRHS TypeReferenceID // Required RHS of a module-level named-import alias, if any.
}

// Valid reports whether the alias has its declaration, target, and provenance.
func (a TypeAlias) Valid() bool {
	return a.Declaration.Valid() && a.Target.Valid() && a.Origin.Valid() &&
		(!a.NamedImportRHS.Valid() || a.NamedImportRHS == TypeReferenceID(a.Declaration))
}

// TypeAliasTable is an ordered collection indexed by the alias declaration.
type TypeAliasTable []TypeAlias

// Find returns the alias attached to the requested declaration.
func (t TypeAliasTable) Find(id DeclID) (TypeAlias, bool) {
	for _, alias := range t {
		if alias.Declaration == id {
			return alias, true
		}
	}
	return TypeAlias{}, false
}

// Valid reports whether every alias is valid and declarations are unique.
func (t TypeAliasTable) Valid() bool {
	seen := make(map[DeclID]struct{}, len(t))
	for _, alias := range t {
		if !alias.Valid() {
			return false
		}
		if _, exists := seen[alias.Declaration]; exists {
			return false
		}
		seen[alias.Declaration] = struct{}{}
	}
	return true
}

// Match a local RHS to exactly one alias by its target, span, and scope.
// localAliasDependency proves the forward edge and the RHS binding itself.
func (p IndexedProgram) ownsLocalAliasRHS(rhs ResolvedTypeReference) bool {
	owned := false
	for _, alias := range p.Aliases {
		if alias.Target != rhs.Type || alias.Origin.Primary != rhs.Reference.Origin.Primary {
			continue
		}
		if decl, ok := p.Declarations.Find(alias.Declaration); ok && decl.Scope == rhs.Reference.Scope {
			if owned {
				return false
			}
			owned = true
		}
	}
	return owned
}

// Named-import module RHS references use the declaration-derived reference ID.
// Matching the ID alone is insufficient: require the exact RHS span and scope.
func (p IndexedProgram) qualifiedModuleAliasRHS(alias TypeAlias, decl Declaration) (ResolvedTypeReference, bool) {
	if !alias.NamedImportRHS.Valid() || alias.Declaration != decl.ID || decl.Kind != DeclType || alias.NamedImportRHS != TypeReferenceID(decl.ID) {
		return ResolvedTypeReference{}, false
	}
	scope, ok := p.Scopes.Find(decl.Scope)
	span := alias.Origin.Primary
	if !ok || scope.Kind != ScopeModule || !scope.Initial ||
		span.Start <= decl.Origin.Primary.Start || span.Start >= span.End ||
		span.End != decl.Origin.Primary.End || !decl.Origin.Primary.contains(span) ||
		!slices.ContainsFunc(scope.Entries, func(entry ScopeEntry) bool { return entry.Declaration == decl.ID && entry.Name == decl.Name }) {
		return ResolvedTypeReference{}, false
	}
	var rhs ResolvedTypeReference
	for _, candidate := range p.TypeReferences {
		if candidate.Reference.ID != alias.NamedImportRHS {
			continue
		}
		if rhs.Reference.ID.Valid() || !candidate.Valid() || candidate.Qualifier == "" || candidate.Type != alias.Target ||
			candidate.Reference.Scope != decl.Scope || candidate.Reference.Origin.Primary != span {
			return ResolvedTypeReference{}, false
		}
		rhs = candidate
	}
	return rhs, rhs.Reference.ID.Valid()
}

// localAliasDependency proves the exact RHS binding and returns the next local
// alias, if any. The reference must belong to this declaration, not just name
// the same type somewhere else in the function.
func (p IndexedProgram) localAliasDependency(alias TypeAlias, decl Declaration, scope Scope, target Type) (DeclID, bool) {
	span := alias.Origin.Primary
	if target.Kind != TypeNominal || decl.Exported ||
		span.Start <= decl.Origin.Primary.Start || span.Start >= span.End ||
		span.End != decl.Origin.Primary.End || !decl.Origin.Primary.contains(span) {
		return 0, false
	}
	if registered := p.findFunctionScopedTypeDeclaration(scope.ID, decl.Name); registered != decl.ID {
		return 0, false
	}
	var rhs ResolvedTypeReference
	for _, resolved := range p.TypeReferences {
		ref := resolved.Reference
		if ref.Scope != scope.ID || ref.Origin.Primary != span {
			continue
		}
		if rhs.Reference.ID.Valid() || !resolved.Valid() || resolved.Type != target.ID || resolved.GenericDeclaration.Valid() {
			return 0, false
		}
		rhs = resolved
	}
	if !rhs.Reference.ID.Valid() {
		return 0, false
	}
	if rhs.moduleAliasRHS() {
		// The import and exported member, not the original nominal
		// spelling or the presence of any import of its home, prove access.
		return 0, p.validModuleAliasTarget(rhs, target)
	}
	name := rhs.Reference.Name
	if dependency := p.findFunctionScopedTypeDeclaration(scope.ID, name); dependency.Valid() {
		local, found := p.Aliases.Find(dependency)
		return dependency, found && local.Target == target.ID
	}
	bindings := p.findSelectorTypeBindings(scope.ID, name)
	if len(bindings) != 1 || bindings[0].typ != target.ID {
		return 0, false
	}
	if imported := bindings[0].imported; imported != nil && imported.Source == ImportAliasSourceSelective {
		// The lexical selection already proved the path and visible export,
		// which can name a private canonical nominal through a public alias.
		return 0, true
	}
	if bindings[0].imported == nil {
		decl, _ := p.Declarations.Find(bindings[0].declaration)
		if moduleAlias, ok := p.Aliases.Find(decl.ID); ok {
			if qualified, ok := p.qualifiedModuleAliasRHS(moduleAlias, decl); ok {
				return 0, p.validModuleAliasTarget(qualified, target)
			}
		}
	}
	if target.HomeModule != scope.Module {
		owner, ok := p.Declarations.Find(target.Declaration)
		ownerScope, scopeOK := p.Scopes.Find(owner.Scope)
		if !ok || owner.Kind != DeclType || !owner.Exported || !scopeOK || ownerScope.Kind != ScopeModule || ownerScope.Module != target.HomeModule {
			return 0, false
		}
	}
	imported := bindings[0].imported
	if imported == nil {
		// The matching module declaration may itself be a module-level alias.
		return 0, target.HomeModule == scope.Module || moduleImports(p.Modules, scope.Module, target.HomeModule)
	}
	exported, _ := p.Declarations.Find(imported.Declaration)
	exportScope, _ := p.Scopes.Find(exported.Scope)
	if exported.Kind != DeclType || exportScope.Kind != ScopeModule || !p.validImportAliasBinding(*imported) {
		return 0, false
	}
	if imported.Source != ImportAliasSourceProlog {
		return 0, target.HomeModule == scope.Module || moduleImports(p.Modules, scope.Module, target.HomeModule)
	}
	// A prolog binding is evidence only on the caller's actual lexical path,
	// immediately outside that module's initial scope.
	for current, ok := scope, true; ok && current.Module == scope.Module; current, ok = p.Scopes.Find(current.Parent) {
		if current.Initial {
			return 0, current.Kind == ScopeModule && current.Parent == imported.Scope
		}
		if current.ID == imported.Scope {
			break
		}
	}
	return 0, false
}

func (p IndexedProgram) validModuleAliasTarget(rhs ResolvedTypeReference, target Type) bool {
	ref := rhs.Reference
	var matches []TypeID
	if rhs.ImportModule.Valid() {
		scope, ok := p.Scopes.Find(ref.Scope)
		if !ok {
			return false
		}
		module, resolved := p.Modules.ResolveImport(scope.Module, rhs.ImportPath, p.ModuleResolution)
		if !resolved || module == scope.Module || module != rhs.ImportModule {
			return false
		}
		matches = p.findExportedModuleTypeCandidates(module, ref.Name)
	} else {
		matches = p.findQualifiedSelectorTypeCandidates(ref.Scope, rhs.Qualifier, ref.Name)
	}
	return target.Kind == TypeNominal && len(matches) == 1 && matches[0] == target.ID
}

func typeAliasDependenciesAcyclic(dependencies map[DeclID]DeclID) bool {
	visiting := make(map[DeclID]bool)
	done := make(map[DeclID]bool)
	var visit func(DeclID) bool
	visit = func(id DeclID) bool {
		if !id.Valid() || done[id] {
			return true
		}
		if visiting[id] {
			return false
		}
		visiting[id] = true
		if !visit(dependencies[id]) {
			return false
		}
		done[id] = true
		return true
	}
	for id := range dependencies {
		if !visit(id) {
			return false
		}
	}
	return true
}
