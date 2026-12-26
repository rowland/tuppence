package ir

// EntryTypes resolves the process result identities outside the primary
// module's shadowing declarations. Each unavailable identity is zero.
func (p IndexedProgram) EntryTypes() (integer, nilType TypeID) {
	for _, scope := range p.Scopes {
		if scope.Module != p.PrimaryModule || !scope.Initial || scope.Kind != ScopeModule {
			continue
		}
		parent, ok := p.findScope(scope.Parent)
		if !ok || parent.Kind != ScopeProlog || parent.Module != scope.Module || parent.Parent.Valid() {
			return 0, 0
		}
		integer, _ = p.ResolveTypeName(parent.ID, "Int")
		nilType, _ = p.ResolveTypeName(parent.ID, "Nil")
		if typ, ok := p.findType(integer); !ok || !typ.Valid() || typ.Kind != TypeNominal || typ.Representation != StorageI64 || typ.Template != nil {
			integer = 0
		}
		if typ, ok := p.findType(nilType); !ok || !typ.Valid() || len(typ.Elements) != 0 || typ.IsError || !p.entryDeclaredTuple(typ) {
			nilType = 0
		}
		return integer, nilType
	}
	return 0, 0
}

// EntryResult returns the unique success identity of a resolved process
// result. Named unions contribute their values, not their wrapper identity.
func (p IndexedProgram) EntryResult(result TypeID) (success TypeID, ok bool) {
	check := typeCheck{seen: make(map[TypeID]bool)}
	if !result.Valid() || !check.accepts(p, result) || check.openError {
		return 0, false
	}
	integer, nilType := p.EntryTypes()
	for _, id := range p.valueMembers([]TypeID{result}) {
		member, found := p.findType(id)
		if !found || !member.Valid() {
			return 0, false
		}
		if member.IsError {
			if !p.entryDeclaredTuple(member) {
				return 0, false
			}
			continue
		}
		if success.Valid() || (id != integer && id != nilType) {
			return 0, false
		}
		success = id
	}
	return success, success.Valid()
}

// Nil and declared errors are represented by tuples owned through type aliases.
func (p IndexedProgram) entryDeclaredTuple(t Type) bool {
	if t.Kind != TypeTuple || t.Application != nil {
		return false
	}
	owner, declared := p.typeDeclaration(t)
	alias, named := p.findTypeAlias(owner.ID)
	return declared && named && alias.validStructuredOrigin(owner, t)
}
