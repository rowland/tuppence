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
	p.Declarations = append(p.Declarations, Declaration{
		ID: ctorDecl, Scope: moduleScope, Name: ctorName, Kind: DeclFunction, OwnerType: ownerID, Origin: typ.Origin,
	})
	p.Functions = append(p.Functions, Function{
		ID: ctorFn, Declaration: ctorDecl, Parameters: parameters, Result: typ.ID,
		Effect: EffectPure, GeneratedConstructor: true, Origin: typ.Origin,
	})
	p.Types[typTableIndex(p.Types, typ.ID)].DefaultConstructor = ctorDecl
	p.Scopes[scopeIndex].Entries = append(p.Scopes[scopeIndex].Entries, ScopeEntry{Name: ctorName, Declaration: ctorDecl})
}

// Isolate the tables that on-demand storage constructors append to.
func (p IndexedProgram) constructorProbe() IndexedProgram {
	p.index = nil // growing probes cannot borrow stable positions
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
		p.Declarations = append(p.Declarations, Declaration{ID: nextDecl, Scope: d.Scope, Name: "new", Kind: DeclFunction, OwnerType: d.ID, Origin: v.Origin})
		p.Functions = append(p.Functions, Function{ID: nextFn, Declaration: nextDecl, Result: v.ID, Effect: EffectPure, Parameters: []FunctionParameter{{Storage: v.Representation}}, Storage: v.Representation, Origin: v.Origin})
		p.Scopes[index].Entries = append(p.Scopes[index].Entries, ScopeEntry{Name: "new", Declaration: nextDecl})
		nextDecl++
		nextFn++
	}
}
func (p *IndexedProgram) installAppliedConstructors() {
	nextDecl := nextDeclarationID(p.Declarations)
	nextFn := nextFunctionID(p.Functions)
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

func (p *IndexedProgram) installAnonymousFunctionResultConstructors(moduleScope ScopeID) bool {
	resultTypes := make(map[TypeID]bool)
	for _, function := range p.Functions {
		if function.GeneratedConstructor || !function.Result.Valid() {
			continue
		}
		declaration, ok := p.Declarations.Find(function.Declaration)
		if !ok || declaration.Scope != moduleScope {
			continue
		}
		resultTypes[function.Result] = true
		if function.BodyTuple != nil {
			if result, ok := p.Types.Find(function.Result); ok {
				collectAnonymousTupleTypesInBody(*p, function.BodyTuple, result.Elements, resultTypes)
			}
		}
	}
	if len(resultTypes) == 0 {
		return true
	}
	nextDecl := nextDeclarationID(p.Declarations)
	nextFn := nextFunctionID(p.Functions)
	scopeIndex, scopeOK := p.scopeIndex(moduleScope)
	if !scopeOK {
		return false
	}
	for _, typ := range p.Types {
		if !resultTypes[typ.ID] || typ.Kind != TypeTuple || typ.Declaration.Valid() || typ.DefaultConstructor.Valid() {
			continue
		}
		ownerID := DeclID(typ.ID)
		if _, ok := p.Declarations.Find(ownerID); !ok {
			p.Declarations = append(p.Declarations, Declaration{
				ID: ownerID, Scope: moduleScope, Name: anonymousTypeOwnerName(typ), Kind: DeclType, Origin: typ.Origin,
			})
		}
		p.addTupleConstructor(typ, ownerID, moduleScope, scopeIndex, nextDecl, nextFn)
		nextDecl++
		nextFn++
	}
	return p.Valid()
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
	for _, scope := range p.Scopes {
		if scope.Kind != ScopeModule || !scope.Initial {
			continue
		}
		_ = p.installAnonymousFunctionResultConstructors(scope.ID)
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

func expectedGeneratedConstructorName(_ IndexedProgram, typ Type, declaration Declaration) bool {
	return typ.DefaultConstructor.Valid() && declaration.ID == typ.DefaultConstructor && declaration.Name == "new"
}
