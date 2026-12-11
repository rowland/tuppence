package ir

import (
	"fmt"
	"strconv"
	"strings"
)

// anonymousTypeOwnerName is the compiler-internal declaration spelling for an
// interned anonymous tuple type. It is not a user binding.
func anonymousTypeOwnerName(typ Type) string {
	return "$tuple_" + strconv.FormatUint(uint64(typ.ID), 16)
}

// anonymousResultConstructorBaseName names the generated constructor for an
// interned function-result tuple, for example left_right_new.
func anonymousResultConstructorBaseName(typ Type) string {
	if typ.Kind != TypeTuple {
		return ""
	}
	if len(typ.Elements) == 0 {
		return "tuple0_new"
	}
	if typ.ElementNames != nil {
		return strings.Join(typ.ElementNames, "_") + "_new"
	}
	return fmt.Sprintf("tuple%d_new", len(typ.Elements))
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
	}
	if len(resultTypes) == 0 {
		return true
	}
	usedNames := make(map[string]bool)
	for _, entry := range p.scopeEntries(moduleScope) {
		usedNames[entry.Name] = true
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
		base := anonymousResultConstructorBaseName(typ)
		if base == "" {
			return false
		}
		name := base
		for usedNames[name] {
			name = base + "_" + strconv.FormatUint(uint64(typ.ID), 16)
		}
		usedNames[name] = true
		ctorDecl := nextDecl
		nextDecl++
		ctorFn := nextFn
		nextFn++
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
			ID: ctorDecl, Scope: moduleScope, Name: name, Kind: DeclFunction, OwnerType: ownerID, Origin: typ.Origin,
		})
		p.Functions = append(p.Functions, Function{
			ID: ctorFn, Declaration: ctorDecl, Parameters: parameters, Result: typ.ID,
			Effect: EffectPure, GeneratedConstructor: true, Origin: typ.Origin,
		})
		p.Types[typTableIndex(p.Types, typ.ID)].DefaultConstructor = ctorDecl
		p.Scopes[scopeIndex].Entries = append(p.Scopes[scopeIndex].Entries, ScopeEntry{Name: name, Declaration: ctorDecl})
	}
	return p.Valid()
}

func (p IndexedProgram) scopeEntries(scope ScopeID) []ScopeEntry {
	scopeIndex, ok := p.scopeIndex(scope)
	if !ok {
		return nil
	}
	return p.Scopes[scopeIndex].Entries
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
	if !typ.DefaultConstructor.Valid() || declaration.ID != typ.DefaultConstructor {
		return false
	}
	if declaration.Name == "new" {
		return true
	}
	if typ.Declaration.Valid() {
		return false
	}
	base := anonymousResultConstructorBaseName(typ)
	if declaration.Name == base {
		return true
	}
	return declaration.Name == base+"_"+strconv.FormatUint(uint64(typ.ID), 16)
}
