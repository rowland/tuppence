package ir

// ArgumentAdaptation identifies how a source argument reaches a formal parameter.
type ArgumentAdaptation uint8

const (
	AdaptExact ArgumentAdaptation = iota + 1
	AdaptCast
	AdaptLiteral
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

type ResolvedCallPlan struct {
	Function  FunctionID
	Arguments []ResolvedCallArgument
}

// ResolveCallPlan resolves argument mappings for one already-selected function.
// It inserts only a unique suitable existing cast function; it does not rank
// overloads or synthesize cast functions.
func (p IndexedProgram) ResolveCallPlan(call CallExpr, functionID FunctionID) (ResolvedCallPlan, bool) {
	function, ok := p.Functions.Find(functionID)
	if !ok || call.Name == "" || !p.callArgumentsHaveNoGenericTypes(call.Arguments) {
		return ResolvedCallPlan{}, false
	}
	declaration, ok := p.Declarations.Find(function.Declaration)
	if !ok {
		return ResolvedCallPlan{}, false
	}
	if _, visible := p.callVisibilityDistance(call, declaration); !visible {
		return ResolvedCallPlan{}, false
	}
	plan := ResolvedCallPlan{Function: functionID, Arguments: make([]ResolvedCallArgument, 0, len(call.Arguments))}
	if !mapCallArgumentSlots(call, function.Parameters, func(argument CallArgument, index int) bool {
		parameter := function.Parameters[index]
		resolved := ResolvedCallArgument{Parameter: index, Source: argument}
		if argument.Type.Valid() && argument.Type == parameter.Type {
			resolved.Adaptation = AdaptExact
		} else if argument.Type.Valid() {
			casts := p.FindCastFunctions(call.Scope, argument.Type, parameter.Type)
			if len(casts) != 1 {
				return false
			}
			resolved.Adaptation = AdaptCast
			resolved.Cast = casts[0]
		} else if argument.Literal.Valid() && p.literalTargetsGenericParameter(parameter.Type) {
			defaultType, ok := p.defaultLiteralType(argument)
			if !ok {
				return false
			}
			constructor, ok := p.defaultLiteralConstructor(call, argument, defaultType)
			if !ok {
				return false
			}
			resolved.Adaptation = AdaptLiteral
			resolved.Constructor = constructor
			resolved.ResolvedType = defaultType
		} else if argument.Literal.Valid() && argument.LiteralAmbiguous {
			defaultType, ok := p.defaultLiteralType(argument)
			if !ok || !p.literalTypeVisible(call.Scope, defaultType) {
				return false
			}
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
			if !p.literalTypeVisible(call.Scope, parameter.Type) {
				return false
			}
			if constructor, storage, ok := p.literalConstructor(call.Scope, parameter.Type, argument); ok {
				resolved.Adaptation = AdaptLiteral
				resolved.Constructor = constructor
				resolved.Storage = storage
			} else {
				var admissible []StorageKind
				for _, constructor := range p.Constructors {
					if constructor.Type == parameter.Type && literalStorageAllowed(argument, constructor.Storage) {
						admissible = append(admissible, constructor.Storage)
					}
				}
				storage, ok := SelectLiteralStorage(argument.Literal, admissible)
				if !ok {
					return false
				}
				resolved.Adaptation = AdaptLiteral
				resolved.Storage = storage
			}
		} else {
			return false
		}
		plan.Arguments = append(plan.Arguments, resolved)
		return true
	}) {
		return ResolvedCallPlan{}, false
	}
	return plan, true
}

func (p IndexedProgram) literalTypeVisible(scope ScopeID, typeID TypeID) bool {
	if !typeID.Valid() {
		return false
	}
	typ, ok := p.Types.Find(typeID)
	if !ok || !typ.Valid() {
		return false
	}
	targetDeclaration, ok := p.Declarations.Find(typ.Declaration)
	if !ok || !targetDeclaration.Valid() || targetDeclaration.Kind != DeclType || targetDeclaration.Name != typ.Name {
		return false
	}
	if len(p.Scopes) == 0 {
		return false
	}
	targetScope, ok := p.Scopes.Find(targetDeclaration.Scope)
	if !ok || targetScope.Module != typ.HomeModule {
		return false
	}
	if !p.typeVisible(scope, typeID) {
		return false
	}
	for current, ok := p.Scopes.Find(scope); ok; current, ok = p.Scopes.Find(current.Parent) {
		var entries []ScopeEntry
		for _, entry := range current.Entries {
			if entry.Name == typ.Name {
				entries = append(entries, entry)
			}
		}
		var aliases []ImportAlias
		for _, alias := range p.ImportAliases {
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
				if alias, ok := p.Aliases.Find(entry.Declaration); ok {
					declaration, declarationOK := p.Declarations.Find(entry.Declaration)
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
	_, ok := p.localAliasDependency(alias, declaration, scope, target)
	return ok
}

func (p IndexedProgram) validModuleLiteralAlias(alias TypeAlias, declaration Declaration, scope Scope, target Type) bool {
	if !alias.Valid() || alias.Target != target.ID || declaration.Kind != DeclType || declaration.Scope != scope.ID ||
		scope.Kind != ScopeModule || !scope.Initial {
		return false
	}
	targetDeclaration, ok := p.Declarations.Find(target.Declaration)
	targetScope, scopeOK := p.Scopes.Find(targetDeclaration.Scope)
	if !ok || targetDeclaration.Kind != DeclType || !scopeOK || targetScope.Kind != ScopeModule {
		return false
	}
	if declaration.ID == target.Declaration {
		return alias.Valid()
	}
	if alias.importRHS().Valid() {
		rhs, ok := p.moduleImportAliasRHS(alias, declaration)
		if !ok {
			return false
		}
		if alias.NamedImportRHS.Valid() {
			if target.HomeModule != scope.Module && (!targetDeclaration.Exported || !moduleImports(p.Modules, scope.Module, target.HomeModule)) {
				return false
			}
			return p.validModuleAliasTarget(rhs, target)
		}
		return true
	}
	if target.HomeModule != scope.Module && (!targetDeclaration.Exported || !moduleImports(p.Modules, scope.Module, target.HomeModule)) {
		return false
	}
	span := alias.Origin.Primary
	if span.Start <= declaration.Origin.Primary.Start || span.Start >= span.End ||
		span.End >= declaration.Origin.Primary.End || !declaration.Origin.Primary.contains(span) {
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
	return rhs.Reference.ID.Valid() && p.validReferencedTypeName(scope, rhs.Reference.Name, target)
}

func (p IndexedProgram) literalConstructor(scope ScopeID, target TypeID, argument CallArgument) (FunctionID, StorageKind, bool) {
	byStorage := make(map[StorageKind]FunctionID)
	var admissible []StorageKind
	for _, function := range p.Functions {
		if function.Storage == 0 || !function.Storage.Valid() || !literalStorageAllowed(argument, function.Storage) {
			continue
		}
		if _, ok := p.ordinaryLiteralConstructor(function.ID, target); !ok {
			continue
		}
		declaration, ok := p.Declarations.Find(function.Declaration)
		if !ok {
			continue
		}
		if _, visible := p.functionCandidateVisibilityDistance(scope, declaration); !visible {
			continue
		}
		if _, exists := byStorage[function.Storage]; !exists {
			admissible = append(admissible, function.Storage)
			byStorage[function.Storage] = function.ID
		}
	}
	storage, ok := SelectLiteralStorage(argument.Literal, admissible)
	if !ok {
		return 0, 0, false
	}
	return byStorage[storage], storage, true
}

func (p IndexedProgram) defaultLiteralConstructor(call CallExpr, argument CallArgument, target TypeID) (FunctionID, bool) {
	if !argument.Literal.Valid() || !target.Valid() || !p.literalTypeVisible(call.Scope, target) {
		return 0, false
	}
	defaultKind, ok := DefaultLiteralKind(argument.Literal, argument.LiteralOutOfIntegerRange)
	if !ok {
		return 0, false
	}
	constructor := p.LiteralDefaults.IntConstructor
	if defaultKind == LiteralDefaultFloat {
		constructor = p.LiteralDefaults.FloatConstructor
	}
	function, ok := p.ordinaryLiteralConstructor(constructor, target)
	if !ok {
		return 0, false
	}
	declaration, ok := p.Declarations.Find(function.Declaration)
	if !ok {
		return 0, false
	}
	if _, visible := p.functionCandidateVisibilityDistance(call.Scope, declaration); !visible {
		return 0, false
	}
	return constructor, true
}

func (p IndexedProgram) ordinaryLiteralConstructor(id FunctionID, target TypeID) (Function, bool) {
	function, ok := p.Functions.Find(id)
	if !ok || function.ResultPending || function.Generic || function.Cast || function.Effect != EffectPure || len(function.Parameters) != 1 || function.Parameters[0].Type != target || function.Result != target {
		return Function{}, false
	}
	declaration, ok := p.Declarations.Find(function.Declaration)
	if !ok || declaration.Kind != DeclFunction {
		return Function{}, false
	}
	return function, true
}

func (p IndexedProgram) literalTargetsGenericParameter(typeID TypeID) bool {
	typ, ok := p.Types.Find(typeID)
	return ok && typ.Kind == TypeGenericParameter
}

func (p IndexedProgram) defaultLiteralType(argument CallArgument) (TypeID, bool) {
	defaultKind, ok := DefaultLiteralKind(argument.Literal, argument.LiteralOutOfIntegerRange)
	if !ok {
		return 0, false
	}
	defaultType := p.LiteralDefaults.Int
	if defaultKind == LiteralDefaultFloat {
		defaultType = p.LiteralDefaults.Float
	}
	return defaultType, defaultType.Valid()
}

func literalStorageAllowed(argument CallArgument, storage StorageKind) bool {
	if argument.Literal != LiteralInteger || (argument.LiteralApplicability.Positive == 0 && argument.LiteralApplicability.Negated == 0) {
		return true
	}
	return argument.LiteralApplicability.Allows(argument.LiteralNegated, storage)
}
