package ir

import (
	"slices"
	"strconv"
)

func collectAnonymousTupleTypesInBody(p IndexedProgram, body *TupleBody, slotTypes []TypeID, out map[TypeID]bool) {
	if body == nil {
		return
	}
	for i, slot := range slotTypes {
		source := i
		if body.LogicalSlots != nil {
			source = int(body.LogicalSlots[i])
		}
		if body.Nested == nil || source < 0 || source >= len(body.Nested) || body.Nested[source] == nil {
			continue
		}
		typ, ok := p.Types.Find(slot)
		if !ok || typ.Kind != TypeTuple {
			continue
		}
		if !typ.Declaration.Valid() {
			out[typ.ID] = true
		}
		collectAnonymousTupleTypesInBody(p, body.Nested[source], typ.Elements, out)
	}
}

// anonymousTypeOwnerName is the compiler-internal declaration spelling for an
// interned anonymous tuple type. It is not a user binding.
func anonymousTypeOwnerName(typ Type) string {
	return "$tuple_" + strconv.FormatUint(uint64(typ.ID), 16)
}

func (p *IndexedProgram) addTupleConstructor(typ Type, ownerID DeclID, moduleScope ScopeID, scopeIndex int, ctorDecl DeclID, ctorFn FunctionID) {
	const ctorName = "new"
	parameters := make([]FunctionParameter, len(typ.Elements))
	for i, element := range typ.Elements {
		label := ""
		if typ.ElementNames != nil {
			label = typ.ElementNames[i]
		}
		defaultID := DefaultID(0)
		if typ.ElementDefaults != nil {
			defaultID = typ.ElementDefaults[i]
		}
		parameters[i] = FunctionParameter{Name: label, Type: element, Default: defaultID}
	}
	d := Declaration{
		ID: ctorDecl, Scope: moduleScope, Name: ctorName, Kind: DeclFunction, OwnerType: ownerID, Origin: typ.Origin,
	}
	f := Function{
		ID: ctorFn, Declaration: ctorDecl, Parameters: parameters, Result: typ.ID,
		Effect: EffectPure, GeneratedConstructor: true, Origin: typ.Origin,
	}
	if p.index != nil {
		f.OverloadSelectors = canonicalOverloadSelectors(f)
	}
	p.installConstructor(constructorRow{d, f}, scopeIndex)
	p.Types[typTableIndex(p.Types, typ.ID)].DefaultConstructor = ctorDecl
}

// Isolate the tables that on-demand storage constructors append to.
func (p IndexedProgram) constructorProbe() IndexedProgram {
	// Sibling candidates can materialize different applications at the same ID.
	p.Types = slices.Clip(p.Types)
	if p.index != nil {
		var delta constructorDelta
		if p.delta != nil {
			delta.rows = slices.Clip(p.delta.rows)
		}
		p.delta = &delta
		return p
	}
	p.Functions = slices.Clip(p.Functions)
	p.Declarations = slices.Clip(p.Declarations)
	p.Scopes = slices.Clone(p.Scopes)
	for i := range p.Scopes {
		p.Scopes[i].Entries = slices.Clip(p.Scopes[i].Entries)
	}
	return p
}

// A storage wrapper has an ordinary type-owned new(storage) overload.
// Let the standard literal resolver choose it, including magnitude checks.
// Materialize on demand for a concrete target, not for every declared scalar.
func (p *IndexedProgram) ensureStorageConstructor(target TypeID) {
	p.ensureStorageConstructorFrom(target, 0)
}

func (p *IndexedProgram) ensureStorageConstructorFrom(target TypeID, floor DeclID) {
	if p.index != nil {
		p.provideStorage(target, floor)
		return
	}
	for _, fn := range p.Functions {
		if fn.Result == target && fn.Storage.Valid() {
			return
		}
	}
	nextDecl := max(floor, nextDeclarationID(p.Declarations))
	nextFn := nextFunctionID(p.Functions)
	for _, v := range p.Types {
		if v.ID != target || !v.Representation.Valid() {
			continue
		}
		d, ok := p.typeDeclaration(v)
		if !ok {
			continue
		}
		index, ok := p.scopeIndex(d.Scope)
		if !ok {
			continue
		}
		p.installConstructor(storageRow(v, d, nextDecl, nextFn), index)
		nextDecl++
		nextFn++
	}
}
func (p *IndexedProgram) installAppliedConstructors() {
	nextDecl := nextDeclarationID(p.Declarations)
	nextFn := nextFunctionID(p.Functions)
	if p.delta != nil && len(p.delta.rows) > 0 {
		last := p.delta.rows[len(p.delta.rows)-1]
		nextDecl, nextFn = last.decl.ID+1, last.fn.ID+1
	}
	for _, v := range p.Types {
		if v.Application == nil || v.DefaultConstructor.Valid() || !p.validTypeForGenericOwner(v.ID, 0, map[TypeID]bool{}, false) {
			continue
		}
		d, _ := p.typeDeclaration(v)
		index, ok := p.scopeIndex(d.Scope)
		if !ok {
			continue
		}
		p.addTupleConstructor(v, d.ID, d.Scope, index, nextDecl, nextFn)
		nextDecl++
		nextFn++
	}
}

// Group before installation: only generated functions are appended below.
// Preserve scope iteration order when assigning shared anonymous owners.
func (p IndexedProgram) anonymousResultsByScope(decls map[DeclID]int) map[ScopeID]map[TypeID]bool {
	byScope := make(map[ScopeID]map[TypeID]bool)
	for i := range p.Functions {
		function := &p.Functions[i]
		if function.GeneratedConstructor || !function.Result.Valid() {
			continue
		}
		declaration, ok := row(p.Declarations, decls, function.Declaration)
		if !ok {
			continue
		}
		resultTypes := byScope[declaration.Scope]
		if resultTypes == nil {
			resultTypes = make(map[TypeID]bool)
			byScope[declaration.Scope] = resultTypes
		}
		resultTypes[function.Result] = true
		if function.BodyTuple != nil {
			if result, ok := p.Types.Find(function.Result); ok {
				collectAnonymousTupleTypesInBody(p, function.BodyTuple, result.Elements, resultTypes)
			}
		}
	}
	return byScope
}

func (p *IndexedProgram) installAnonymousFunctionResultConstructors(moduleScope ScopeID, resultTypes map[TypeID]bool, decls map[DeclID]int, nextDecl DeclID) DeclID {
	if len(resultTypes) == 0 {
		return nextDecl
	}
	nextFn := nextFunctionID(p.Functions)
	scopeIndex, scopeOK := p.scopeIndex(moduleScope)
	if !scopeOK {
		return nextDecl
	}
	for _, typ := range p.Types {
		if !resultTypes[typ.ID] || typ.Kind != TypeTuple || typ.Declaration.Valid() || typ.DefaultConstructor.Valid() {
			continue
		}
		// A generated new has its own declaration and cannot use the
		// enclosing function's generic parameters, even in nested slots.
		// Opaque references are not themselves evidence of an open binder.
		if !p.validTypeForGenericOwner(typ.ID, 0, map[TypeID]bool{}, true) {
			continue
		}
		ownerID := DeclID(typ.ID)
		if _, ok := decls[ownerID]; !ok {
			decls[ownerID] = len(p.Declarations)
			p.Declarations = append(p.Declarations, Declaration{
				ID: ownerID, Scope: moduleScope, Name: anonymousTypeOwnerName(typ), Kind: DeclType, Origin: typ.Origin,
			})
		}
		p.addTupleConstructor(typ, ownerID, moduleScope, scopeIndex, nextDecl, nextFn)
		decls[nextDecl] = len(p.Declarations) - 1
		nextDecl++
		nextFn++
	}
	return nextDecl
}

func (p IndexedProgram) scopeIndex(scope ScopeID) (int, bool) {
	for i, candidate := range p.Scopes {
		if candidate.ID == scope {
			return i, true
		}
	}
	return 0, false
}

func typTableIndex(types TypeTable, id TypeID) int {
	for i, typ := range types {
		if typ.ID == id {
			return i
		}
	}
	return -1
}

func (p *IndexedProgram) installAnonymousResultConstructorsAndAttachBodies() {
	decls := positions(p.Declarations, func(d Declaration) DeclID { return d.ID })
	byScope := p.anonymousResultsByScope(decls)
	// Allocate constructors in one sequence across modules. Recomputing the
	// maximum after adding synthetic tuple owners can reuse the next owner ID.
	nextDecl := nextDeclarationID(p.Declarations)
	for _, scope := range p.Scopes {
		if scope.Kind != ScopeModule || !scope.Initial {
			continue
		}
		nextDecl = p.installAnonymousFunctionResultConstructors(scope.ID, byScope[scope.ID], decls, nextDecl)
	}
	for i := range p.Functions {
		p.attachReturnConstructor(&p.Functions[i])
	}
}

func (p *IndexedProgram) attachReturnConstructor(fn *Function) {
	if fn == nil || fn.BodyTuple == nil {
		return
	}
	result, ok := p.Types.Find(fn.Result)
	if !ok || !result.DefaultConstructor.Valid() {
		return
	}
	constructor, ok := p.functionByDeclaration(result.DefaultConstructor)
	if !ok {
		return
	}
	fn.BodyConstructor = constructor.ID
}

func (p IndexedProgram) validGeneratedConstructor(typ Type) bool {
	declaration, ok := p.findDeclaration(typ.DefaultConstructor)
	typeDeclaration, typeOK := p.typeDeclaration(typ)
	if !ok || !typeOK || declaration.Kind != DeclFunction || declaration.OwnerType != typeDeclaration.ID || !expectedGeneratedConstructorName(p, typ, declaration) {
		return false
	}
	function, ok := p.functionByDeclaration(declaration.ID)
	if !ok || !function.GeneratedConstructor || !function.Valid() || function.Result != typ.ID || function.Effect != EffectPure || function.Generic || function.ResultPending || !overloadSelectorsMatchCanonical(function) {
		return false
	}
	// Both generated rows inherit the tuple's origin, not the (potentially
	// wider) source declaration that owns it.
	scope, ok := p.findScope(typeDeclaration.Scope)
	if !ok || declaration.Scope != typeDeclaration.Scope || !typeDeclaration.Origin.Valid() ||
		!p.moduleOwnsOrigin(scope.Module, typ.Origin) ||
		declaration.Origin.Primary != typ.Origin.Primary || !slices.Equal(declaration.Origin.DerivedFrom, typ.Origin.DerivedFrom) ||
		function.Origin.Primary != typ.Origin.Primary || !slices.Equal(function.Origin.DerivedFrom, typ.Origin.DerivedFrom) {
		return false
	}
	if alias, named := p.findTypeAlias(typeDeclaration.ID); named {
		if !alias.validStructuredOrigin(typeDeclaration, typ) {
			return false
		}
	} else if !typeDeclaration.Origin.Primary.contains(typ.Origin.Primary) {
		// Synthetic owners of anonymous tuples can share the tuple's span.
		return false
	}
	if len(function.GenericParameters) != 0 || function.Any || function.Cast || function.Storage != 0 ||
		function.StraightLine != nil || function.BodyReference != 0 || function.BodyTuple != nil ||
		function.BodyCall != 0 || function.BodyConstructor != 0 || function.BodyArray != nil ||
		function.ArrayReturn != nil || function.ArrayTail != 0 || function.ArrayTailParameter != "" || function.ReturnedArray != 0 ||
		function.DeclaredArrayUnion || len(function.ArrayLocals)+len(function.ArrayTransfers)+len(function.ArrayGuards) != 0 {
		return false
	}
	if typ.Kind != TypeTuple || !typ.Valid() || len(function.Parameters) != len(typ.Elements) {
		return false
	}
	for i, parameter := range function.Parameters {
		if !parameter.Valid() || parameter.Rest || parameter.Type != typ.Elements[i] ||
			typ.ElementNames == nil && parameter.Name != "" || typ.ElementNames != nil && parameter.Name != typ.ElementNames[i] ||
			typ.ElementDefaults == nil && parameter.Default != 0 || typ.ElementDefaults != nil && parameter.Default != typ.ElementDefaults[i] {
			return false
		}
	}
	return true
}

func expectedGeneratedConstructorName(_ IndexedProgram, typ Type, declaration Declaration) bool {
	return typ.DefaultConstructor.Valid() && declaration.ID == typ.DefaultConstructor && declaration.Name == "new"
}
