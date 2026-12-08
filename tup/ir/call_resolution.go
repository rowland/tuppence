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
			if !ok {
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
	if !argument.Literal.Valid() || !target.Valid() {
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
