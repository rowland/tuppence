package ir

// ArgumentAdaptation identifies how a source argument reaches a formal parameter.
type ArgumentAdaptation uint8

const (
	AdaptExact ArgumentAdaptation = iota + 1
	AdaptCast
	AdaptLiteral
	AdaptFixedToSlice // Source retains the fixed value; ResolvedType is the slice formal.
	AdaptUnion        // A member or subset enters a wider union without narrowing the source.
)

// ResolvedCallArgument records one source-to-parameter mapping after candidate
// selection. Cast identifies an existing cast function inserted by the compiler.
type ResolvedCallArgument struct {
	Parameter    int
	Source       CallArgument
	Adaptation   ArgumentAdaptation
	Cast         FunctionID
	Constructor  FunctionID
	Storage      StorageKind
	ResolvedType TypeID
}

// LiteralDefaults identifies the architecture-selected semantic defaults for
// ambiguous integer and float literals.
type LiteralDefaults struct {
	Int              TypeID
	Float            TypeID
	IntConstructor   FunctionID
	FloatConstructor FunctionID
}

type ResolvedDefaultArgument struct {
	Parameter int
	Default   DefaultID
}

// RestPack describes a source-ordered group of adapted arguments, including zero items.
type RestPack struct {
	Parameter int
	Element   TypeID
	Count     int
}
type ResolvedCallPlan struct {
	Rest      *RestPack
	Function  FunctionID
	Arguments []ResolvedCallArgument
	Defaults  []ResolvedDefaultArgument
}

// ResolveCallPlan resolves argument mappings for one already-selected function.
// It inserts only a unique suitable existing cast function; it does not rank
// overloads or synthesize cast functions.
func (p IndexedProgram) ResolveCallPlan(call CallExpr, functionID FunctionID) (ResolvedCallPlan, bool) {
	for _, argument := range call.Arguments {
		if !argument.Valid() {
			return ResolvedCallPlan{}, false
		}
	}
	function, ok := p.findFunction(functionID)
	if !ok || call.Indirect != nil || call.Indexed != nil || call.DeferredOwner.Valid() || call.Name == "" || !p.callArgumentsHaveNoGenericTypes(call.Arguments) {
		return ResolvedCallPlan{}, false
	}
	declaration, ok := p.findDeclaration(function.Declaration)
	if !ok {
		return ResolvedCallPlan{}, false
	}
	if _, visible := p.callVisibilityDistance(call, declaration); !visible {
		return ResolvedCallPlan{}, false
	}
	var generic genericArgumentMatch
	if function.Generic && len(function.GenericParameters) != 0 {
		var matched bool
		generic, matched = p.matchGenericCallArguments(call, function)
		if !matched {
			return ResolvedCallPlan{}, false
		}
	}
	return p.planArguments(call, function, generic)
}

// Both direct and indirect calls use the same slot and conversion rules.
func (p IndexedProgram) planArguments(call CallExpr, function Function, generic genericArgumentMatch) (ResolvedCallPlan, bool) {
	plan := ResolvedCallPlan{Function: function.ID, Arguments: make([]ResolvedCallArgument, 0, len(call.Arguments))}
	if !mapCallArgumentSlots(call, function.Parameters, func(argument CallArgument, index int) bool {
		parameter := function.Parameters[index]
		if formal, ok := p.findType(parameter.Type); ok && formal.Kind == TypeGenericParameter && formal.Declaration == function.Declaration {
			for i, name := range function.GenericParameters {
				if name == formal.Name && i < len(generic.TypeArguments) && generic.TypeArguments[i].Valid() {
					parameter.Type = generic.TypeArguments[i]
					// An exact typed argument can have a different module-local ID.
					// Literals still need the established binding as their target.
					if argument.Type.Valid() && p.sameGenericTypeArgument(parameter.Type, argument.Type) {
						parameter.Type = argument.Type
					}
					break
				}
			}
		}
		// Generic matching already checked the application head and each
		// argument, or the array shape and its binder. Keep the actual type
		// instead of looking up a cast to a pattern containing open terms.
		if function.Generic && len(function.GenericParameters) > 0 {
			formal, _ := p.findType(function.Parameters[index].Type)
			if formal.Kind == TypeUnion {
				parameter.Type = p.boundUnionFormal(function, generic, formal.ID, nil, call)
				if !parameter.Type.Valid() {
					return false
				}
			} else if formal.Application != nil && argument.Type.Valid() {
				actual, ok := p.findType(argument.Type)
				if !ok || actual.Application == nil || !p.ordinaryResult(actual.ID) {
					return false
				}
				parameter.Type = actual.ID
			} else if _, pattern := p.Types.arrayBinder(formal, function); pattern {
				actual, ok := p.findType(argument.Type)
				if !ok || actual.Kind != TypeArray {
					return false
				}
				parameter.Type = actual.ID
			}
		}
		resolved := ResolvedCallArgument{Parameter: index, Source: argument}
		if parameter.Storage.Valid() && argument.Literal.Valid() && literalStorageAllowed(argument, parameter.Storage) {
			resolved.Adaptation = AdaptLiteral
			resolved.Storage = parameter.Storage
		} else if argument.Type.Valid() && p.exactArgumentType(argument.Type, parameter.Type) {
			resolved.Adaptation = AdaptExact
		} else if argument.Type.Valid() && p.fitsUnion(argument.Type, parameter.Type) {
			resolved.Adaptation = AdaptUnion
			resolved.ResolvedType = parameter.Type
		} else if p.fixedToSlice(argument.Type, parameter.Type) {
			resolved.Adaptation = AdaptFixedToSlice
			resolved.ResolvedType = parameter.Type
		} else if argument.Type.Valid() {
			casts := p.FindCastFunctions(call.Scope, argument.Type, parameter.Type)
			if len(casts) != 1 {
				return false
			}
			resolved.Adaptation = AdaptCast
			resolved.Cast = casts[0]
		} else if argument.Literal.Valid() && p.literalTargetsGenericParameter(parameter.Type) {
			defaultType, ok := p.defaultLiteralType(call.Scope, argument)
			if !ok {
				return false
			}
			constructor, ok := p.defaultLiteralConstructor(call, argument, defaultType)
			if !ok {
				return false
			}
			resolved.Adaptation = AdaptLiteral
			resolved.Constructor = constructor
			selected, _ := p.findFunction(constructor)
			resolved.Storage = selected.Storage
			resolved.ResolvedType = defaultType
		} else if argument.Literal.Valid() && argument.LiteralAmbiguous {
			defaultType, ok := p.defaultLiteralType(call.Scope, argument)
			if !ok {
				return false
			}
			constructor, ok := p.defaultLiteralConstructor(call, argument, defaultType)
			if !ok {
				return false
			}
			resolved.Constructor = constructor
			selected, _ := p.findFunction(constructor)
			resolved.Storage = selected.Storage
			resolved.ResolvedType = defaultType
			if defaultType == parameter.Type {
				resolved.Adaptation = AdaptLiteral
			} else {
				casts := p.FindCastFunctions(call.Scope, defaultType, parameter.Type)
				if len(casts) != 1 {
					return false
				}
				resolved.Adaptation = AdaptCast
				resolved.Cast = casts[0]
			}
		} else if argument.Literal.Valid() {
			if constructor, storage, ok := p.literalConstructor(call.Scope, parameter.Type, argument); ok {
				if !p.literalTypeVisible(call.Scope, parameter.Type) {
					return false
				}
				resolved.Adaptation = AdaptLiteral
				resolved.Constructor = constructor
				resolved.Storage = storage
			} else if constructor, storage, ok := p.literalNominalConstructorForParameter(call.Scope, parameter.Type, argument); ok {
				resolved.Adaptation = AdaptLiteral
				resolved.Constructor = constructor
				resolved.Storage = storage
			} else {
				return false
			}
		} else {
			return false
		}
		plan.Arguments = append(plan.Arguments, resolved)
		return true
	}) {
		return ResolvedCallPlan{}, false
	}
	if !call.Curry {
		matched := make([]bool, len(function.Parameters))
		for _, argument := range plan.Arguments {
			matched[argument.Parameter] = true
		}
		for index, parameter := range function.Parameters {
			if parameter.Rest {
				pack := &RestPack{Parameter: index, Element: parameter.Type}
				for _, a := range plan.Arguments {
					if a.Parameter == index {
						pack.Count++
					}
				}
				plan.Rest = pack
			} else if !matched[index] {
				if _, ok := p.Defaults.Find(parameter.Default); !ok {
					return ResolvedCallPlan{}, false
				}
				plan.Defaults = append(plan.Defaults, ResolvedDefaultArgument{Parameter: index, Default: parameter.Default})
			}
		}
	}
	return plan, true
}

func (p IndexedProgram) literalTypeVisible(scope ScopeID, typeID TypeID) bool {
	if !typeID.Valid() {
		return false
	}
	typ, ok := p.findType(typeID)
	if !ok || !typ.Valid() {
		return false
	}
	targetDeclaration, ok := p.findDeclaration(typ.Declaration)
	if !ok || !targetDeclaration.Valid() || targetDeclaration.Kind != DeclType || targetDeclaration.Name != typ.Name {
		return false
	}
	if len(p.Scopes) == 0 {
		return false
	}
	targetScope, ok := p.findScope(targetDeclaration.Scope)
	if !ok || targetScope.Module != typ.HomeModule {
		return false
	}
	if !p.typeVisible(scope, typeID) {
		return false
	}
	for current := range p.lexicalScopes(scope) {
		var entries []ScopeEntry
		for _, entry := range p.namedEntries(current, typ.Name) {
			if entry.Name == typ.Name {
				entries = append(entries, entry)
			}
		}
		var aliases []ImportAlias
		for _, alias := range p.namedAliases(current.ID, typ.Name) {
			if alias.Scope == current.ID && alias.LocalName == typ.Name {
				aliases = append(aliases, alias)
			}
		}
		// Select the nearest binding by spelling before checking what it
		// denotes. A nearer wrong-target alias must shadow an outer match.
		if len(entries) != 0 || len(aliases) != 0 {
			if len(entries)+len(aliases) != 1 {
				return false
			}
			if len(entries) == 1 {
				entry := entries[0]
				if alias, ok := p.findTypeAlias(entry.Declaration); ok {
					declaration, declarationOK := p.findDeclaration(entry.Declaration)
					switch current.Kind {
					case ScopeFunction:
						if !declarationOK || !p.validLocalLiteralAlias(alias, declaration, current, typ) {
							return false
						}
					case ScopeModule:
						if !declarationOK || !p.validModuleLiteralAlias(alias, declaration, current, typ) {
							return false
						}
					default:
						// TypeAlias provenance is only modeled and validated for
						// function and initial-module declarations. Never let an
						// alias in a block, loop, or prolog scope fall through to
						// its target TypeID alone.
						return false
					}
					return alias.Target == typeID
				}
				return entry.Declaration == typ.Declaration
			}
			alias := aliases[0]
			return alias.Declaration == typ.Declaration && p.validImportAliasBinding(alias)
		}
	}
	return false
}

func (p IndexedProgram) validLocalLiteralAlias(alias TypeAlias, declaration Declaration, scope Scope, target Type) bool {
	if alias.Target != target.ID || declaration.Kind != DeclType || declaration.Scope != scope.ID {
		return false
	}
	seen := make(map[DeclID]bool)
	for {
		if seen[alias.Declaration] || !alias.Valid() || alias.Target != target.ID {
			return false
		}
		seen[alias.Declaration] = true
		dependency, ok := p.localAliasDependency(alias, declaration, scope, target)
		if !ok || !dependency.Valid() {
			return ok
		}
		alias, ok = p.findTypeAlias(dependency)
		if !ok {
			return false
		}
		declaration, ok = p.findDeclaration(dependency)
		if !ok {
			return false
		}
		scope, ok = p.findScope(declaration.Scope)
		if !ok {
			return false
		}
		if scope.Kind == ScopeModule {
			return p.validModuleLiteralAliasChain(alias, declaration, scope, target, seen)
		}
		if scope.Kind != ScopeFunction {
			return false
		}
	}
}

func (p IndexedProgram) validModuleLiteralAlias(alias TypeAlias, declaration Declaration, scope Scope, target Type) bool {
	return p.validModuleLiteralAliasChain(alias, declaration, scope, target, make(map[DeclID]bool))
}

func (p IndexedProgram) validModuleLiteralAliasChain(alias TypeAlias, declaration Declaration, scope Scope, target Type, seen map[DeclID]bool) bool {
	if seen[declaration.ID] {
		return false
	}
	seen[declaration.ID] = true
	if !alias.Valid() || alias.Target != target.ID || declaration.Kind != DeclType || declaration.Scope != scope.ID ||
		scope.Kind != ScopeModule || !scope.Initial {
		return false
	}
	targetDeclID := target.Declaration
	if !targetDeclID.Valid() && (target.Kind == TypeTuple || target.Kind == TypeArray || target.Kind == TypeUnion) {
		targetDeclID = DeclID(target.ID)
	}
	targetDeclaration, ok := p.findDeclaration(targetDeclID)
	targetScope, scopeOK := p.findScope(targetDeclaration.Scope)
	if !ok || targetDeclaration.Kind != DeclType || !scopeOK || targetScope.Kind != ScopeModule {
		return false
	}
	if declaration.ID == targetDeclID {
		return alias.Valid()
	}
	if alias.importRHS().Valid() {
		rhs, ok := p.moduleImportAliasRHS(alias, declaration)
		if !ok {
			return false
		}
		if alias.NamedImportRHS.Valid() {
			return p.validModuleAliasTarget(rhs, target)
		}
		return true
	}
	span := alias.Origin.Primary
	if span.Start <= declaration.Origin.Primary.Start || span.Start >= span.End ||
		span.End > declaration.Origin.Primary.End || !declaration.Origin.Primary.contains(span) {
		return false
	}
	var rhs ResolvedTypeReference
	for _, candidate := range p.TypeReferences {
		if candidate.Reference.ID != TypeReferenceID(declaration.ID) {
			continue
		}
		if rhs.Reference.ID.Valid() || !candidate.Valid() || candidate.Type != target.ID ||
			candidate.Reference.Scope != scope.ID || candidate.Reference.Origin.Primary != span ||
			candidate.ImportModule.Valid() || candidate.Qualifier != "" {
			return false
		}
		rhs = candidate
	}
	if !rhs.Reference.ID.Valid() {
		return false
	}
	bindings := p.findSelectorTypeBindings(scope.ID, rhs.Reference.Name)
	if len(bindings) != 1 || bindings[0].typ != target.ID {
		return false
	}
	if bindings[0].imported != nil && bindings[0].imported.Source == ImportAliasSourceProlog {
		imported := *bindings[0].imported
		return scope.Parent == imported.Scope && p.validImportAliasBinding(imported) && p.validReferencedTypeName(scope, rhs.Reference.Name, target)
	}
	if bindings[0].imported != nil {
		if target.HomeModule != scope.Module && (!targetDeclaration.Exported || !moduleImports(p.Modules, scope.Module, target.HomeModule)) {
			return false
		}
		return p.validReferencedTypeName(scope, rhs.Reference.Name, target)
	}
	dep, found := p.findTypeAlias(bindings[0].declaration)
	if !found {
		return p.validReferencedTypeName(scope, rhs.Reference.Name, target)
	}
	decl, found := p.findDeclaration(dep.Declaration)
	if !found {
		return false
	}
	depScope, found := p.findScope(decl.Scope)
	return found && p.validModuleLiteralAliasChain(dep, decl, depScope, target, seen)
}

func (p IndexedProgram) literalConstructor(scope ScopeID, target TypeID, argument CallArgument) (FunctionID, StorageKind, bool) {
	byStorage := make(map[StorageKind]FunctionID)
	ambiguous := make(map[StorageKind]bool)

	typ, found := p.findType(target)
	owner, owned := p.findDeclaration(typ.Declaration)
	if !found || !owned || owner.Kind != DeclType {
		return 0, 0, false
	}
	var bucket []int
	if p.index != nil {
		bucket = p.ownedPositions(memberName{typ.Declaration, "new"})
	}
	var admissible []StorageKind
	for i := range p.functionPositions(bucket) {
		function := p.functionAt(i)
		if function.Storage == 0 || !function.Storage.Valid() {
			continue
		}
		if _, ok := p.ordinaryLiteralConstructor(function.ID, target); !ok {
			continue
		}
		if len(function.Parameters) != 1 || function.Parameters[0].Storage != function.Storage || !literalStorageAllowed(argument, function.Storage) {
			continue
		}
		declaration, ok := p.findDeclaration(function.Declaration)
		if !ok {
			continue
		}
		if declaration.OwnerType != typ.Declaration || declaration.Name != "new" || declaration.Scope != owner.Scope {
			continue
		}
		if _, exists := byStorage[function.Storage]; !exists {
			admissible = append(admissible, function.Storage)
			byStorage[function.Storage] = function.ID
		} else {
			ambiguous[function.Storage] = true
		}
	}
	storage, ok := SelectLiteralStorage(argument.Literal, admissible)
	if !ok || ambiguous[storage] || !p.typeVisible(scope, target) {
		return 0, 0, false
	}
	return byStorage[storage], storage, true
}

func (p IndexedProgram) literalNominalConstructorForParameter(scope ScopeID, parameterType TypeID, argument CallArgument) (FunctionID, StorageKind, bool) {
	if constructor, ok := p.defaultLiteralConstructor(CallExpr{Scope: scope}, argument, parameterType); ok {
		selected, found := p.findFunction(constructor)
		if found {
			return constructor, selected.Storage, true
		}
	}
	typ, ok := p.findType(parameterType)
	if !ok || !typ.DefaultConstructor.Valid() {
		return 0, 0, false
	}
	defaultType, ok := p.defaultLiteralType(scope, argument)
	if !ok || defaultType != parameterType {
		return 0, 0, false
	}
	selected, ok := p.functionByDeclaration(typ.DefaultConstructor)
	if !ok {
		return 0, 0, false
	}
	return selected.ID, selected.Storage, true
}

// literalConstructorForParameter resolves a literal argument to a type-owned constructor,
// including nominal default constructors used for string literals.
func (p IndexedProgram) literalConstructorForParameter(scope ScopeID, parameterType TypeID, argument CallArgument) (FunctionID, StorageKind, bool) {
	if constructor, storage, ok := p.literalConstructor(scope, parameterType, argument); ok {
		return constructor, storage, true
	}
	return p.literalNominalConstructorForParameter(scope, parameterType, argument)
}

func (p IndexedProgram) literalResolvedTypeVisible(scope ScopeID, resolved TypeID, argument CallArgument) bool {
	if p.typeVisible(scope, resolved) {
		return true
	}
	_, _, ok := p.literalConstructorForParameter(scope, resolved, argument)
	return ok
}

func (p IndexedProgram) literalConstructorOwnsResolvedType(constructorDecl Declaration, resolved Type) bool {
	if !constructorDecl.OwnerType.Valid() {
		return false
	}
	if resolved.Declaration.Valid() {
		return constructorDecl.OwnerType == resolved.Declaration
	}
	if alias, ok := p.findTypeAlias(constructorDecl.OwnerType); ok && alias.Target == resolved.ID {
		return true
	}
	return TypeID(constructorDecl.OwnerType) == resolved.ID
}

func (p IndexedProgram) defaultLiteralConstructor(call CallExpr, argument CallArgument, target TypeID) (FunctionID, bool) {
	if resolved, ok := p.defaultLiteralType(call.Scope, argument); !ok || resolved != target {
		return 0, false
	}
	constructor, _, ok := p.literalConstructor(call.Scope, target, argument)
	return constructor, ok
}

func (p IndexedProgram) ordinaryLiteralConstructor(id FunctionID, target TypeID) (Function, bool) {
	function, ok := p.findFunction(id)
	if !ok || !function.Valid() || function.ResultPending || function.Generic || function.Any || function.Cast || function.Effect != EffectPure || len(function.Parameters) != 1 || function.Result != target || !(function.Parameters[0].Type == target && function.Parameters[0].Storage == 0 || function.Storage.Valid() && function.Parameters[0].Storage == function.Storage && function.Parameters[0].Valid()) {
		return Function{}, false
	}
	declaration, ok := p.findDeclaration(function.Declaration)
	if !ok || declaration.Kind != DeclFunction {
		return Function{}, false
	}
	return function, true
}

func (p IndexedProgram) literalTargetsGenericParameter(typeID TypeID) bool {
	typ, ok := p.findType(typeID)
	return ok && typ.Kind == TypeGenericParameter
}

func (p IndexedProgram) defaultLiteralType(scope ScopeID, argument CallArgument) (TypeID, bool) {
	defaultKind, ok := DefaultLiteralKind(argument.Literal, argument.LiteralOutOfIntegerRange)
	if !ok {
		return 0, false
	}
	name := "Int"
	if defaultKind == LiteralDefaultFloat {
		name = "Float"
	} else if defaultKind == LiteralDefaultString {
		name = "String"
	} else if defaultKind == LiteralDefaultBool {
		name = "Bool"
	}
	// Reject cyclic ancestry before resolving any binding: alias validation also
	// walks parent scopes and must never see a malformed cyclic path.
	ancestry := make(map[ScopeID]bool)
	for current, found := p.findScope(scope); found; current, found = p.findScope(current.Parent) {
		if ancestry[current.ID] {
			return 0, false
		}
		ancestry[current.ID] = true
	}
	// The first binding shadows all outer bindings, including wrong-kind ones.
	seen := make(map[ScopeID]bool)
	for current, found := p.findScope(scope); found; current, found = p.findScope(current.Parent) {
		if seen[current.ID] {
			return 0, false
		}
		seen[current.ID] = true
		count, selected, selectedImport := p.lexicalNameBindings(current, name)
		if count > 0 {
			if count != 1 {
				return 0, false
			}
			if selectedImport.Declaration.Valid() {
				return p.resolveImportedType(current, selectedImport)
			}
			decl, ok := p.findDeclaration(selected.Declaration)
			if !ok || !decl.Valid() || decl.Kind != DeclType || decl.Scope != current.ID || decl.Name != name {
				return 0, false
			}
			if alias, found := p.findTypeAlias(decl.ID); found {
				typ, ok := p.findType(alias.Target)
				if !ok || !typ.Valid() {
					return 0, false
				}
				if current.Kind == ScopeModule && p.validModuleLiteralAlias(alias, decl, current, typ) {
					resolved, ok := p.ResolveTypeName(scope, name)
					return resolved, ok && resolved == typ.ID
				}
				if current.Kind == ScopeFunction && p.validLocalLiteralAlias(alias, decl, current, typ) {
					return typ.ID, true
				}
				return 0, false
			}
			id, ok := p.ResolveTypeName(scope, name)
			return id, ok && p.literalTypeVisible(scope, id)
		}
	}
	return 0, false
}

// resolveImportedType validates the binding and its exported type provenance.
func (p IndexedProgram) resolveImportedType(current Scope, selectedImport ImportAlias) (TypeID, bool) {
	if !p.validImportAliasBinding(selectedImport) {
		return 0, false
	}
	decl, ok := p.findDeclaration(selectedImport.Declaration)
	if !ok || !decl.Valid() || decl.Kind != DeclType {
		return 0, false
	}
	if selectedImport.Source == ImportAliasSourceSelective {
		id, ok := p.selectiveTypeAliasTarget(current, selectedImport)
		if !ok {
			return 0, false
		}
		typ, ok := p.findType(id)
		if !ok || !typ.Valid() {
			return 0, false
		}
		if exportedAlias, found := p.findTypeAlias(decl.ID); found {
			owner, ownerOK := p.findScope(decl.Scope)
			if !ownerOK || !p.validModuleLiteralAlias(exportedAlias, decl, owner, typ) {
				return 0, false
			}
		}
		return id, true
	}
	if exportedAlias, found := p.findTypeAlias(decl.ID); found {
		typ, typeOK := p.findType(exportedAlias.Target)
		owner, ownerOK := p.findScope(decl.Scope)
		if typeOK && typ.Valid() && ownerOK && p.validModuleLiteralAlias(exportedAlias, decl, owner, typ) {
			return typ.ID, true
		}
		return 0, false
	}
	owner, ownerOK := p.findScope(decl.Scope)
	for typ := range p.typesForDeclaration(decl.ID) {
		if typ.Declaration == decl.ID && typ.Valid() && typ.Name == decl.Name && ownerOK && owner.Module == typ.HomeModule {
			return typ.ID, true
		}
	}
	return 0, false
}

func literalStorageAllowed(argument CallArgument, storage StorageKind) bool {
	if _, ok := SelectLiteralStorage(argument.Literal, []StorageKind{storage}); !ok {
		return false
	}
	if argument.Literal == LiteralInteger && argument.LiteralNegated && storage >= StorageU8 && storage <= StorageU64 {
		return false
	}
	if argument.Literal != LiteralInteger {
		return true
	}
	return argument.LiteralApplicability.Allows(argument.LiteralNegated, storage)
}
