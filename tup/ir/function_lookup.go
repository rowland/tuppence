package ir

import (
	"fmt"
	"iter"
	"slices"
	"strings"
)

// FunctionKey identifies an overload by lexical scope, base name, and ordered parameter types.
type FunctionKey struct {
	Scope      ScopeID
	Name       string
	Parameters []FunctionParameter
}

// FunctionKey returns the overload key for a function declaration.
func (p IndexedProgram) FunctionKey(id FunctionID) (FunctionKey, bool) {
	function, ok := p.findFunction(id)
	if !ok {
		return FunctionKey{}, false
	}
	declaration, ok := p.findDeclaration(function.Declaration)
	if !ok {
		return FunctionKey{}, false
	}
	return FunctionKey{Scope: declaration.Scope, Name: declaration.Name, Parameters: function.Parameters}, true
}

// FindFunctions returns matching overloads in stored order.
func (p IndexedProgram) FindFunctions(key FunctionKey) []FunctionID {
	var matches []FunctionID
	for _, function := range p.Functions {
		candidate, ok := p.FunctionKey(function.ID)
		if ok && candidate.Scope == key.Scope && candidate.Name == key.Name && sameParameterTypes(candidate.Parameters, key.Parameters) {
			matches = append(matches, function.ID)
		}
	}
	return matches
}

// FindCastFunctions returns visible marked casts in function table order
// for an exact source and target type pair.
func (p IndexedProgram) FindCastFunctions(scope ScopeID, source TypeID, target TypeID) []FunctionID {
	if !scope.Valid() || !source.Valid() || !target.Valid() {
		return nil
	}
	var matches []FunctionID
	var bucket []int
	if p.index != nil {
		bucket = p.index.casts[castPair{source, target}]
	}
	for i := range p.functionPositions(bucket) {
		function := p.Functions[i]
		if !function.Cast || function.Effect != EffectPure || len(function.Parameters) != 1 || function.Parameters[0].Type != source || function.Result != target {
			continue
		}
		declaration, ok := p.findDeclaration(function.Declaration)
		if ok && (declaration.Scope == scope || p.importAliasVisible(scope, declaration.ID)) {
			matches = append(matches, function.ID)
		}
	}
	return matches
}

// CallCandidateResult preserves the call with literal-resolution metadata and
// the viable functions discovered for it.
type CallCandidateResult struct {
	Call                CallExpr
	Functions           []FunctionID
	OperationEvidence   []GenericOperationEvidence
	FieldEvidence       []FieldProjectionEvidence
	GenericBindings     []GenericCandidateBindings
	RequirementFailures []GenericRequirementFailure
	OverloadAmbiguity   *Diagnostic
}

// GenericCandidateBindings is the provisional substitution after argument and
// supported requirement matching for a surviving candidate.
type GenericCandidateBindings struct {
	Candidate FunctionID
	GenericCallBindings
	ProjectedResult TypeID // Concrete result of an anonymous field projection, when resolved.
}

// GenericOperationEvidence identifies the operation selected for a candidate.
type GenericOperationEvidence struct {
	Candidate FunctionID
	Operation FunctionID
}

// FieldProjectionEvidence records the selected field's logical slot and type.
type FieldProjectionEvidence struct {
	Candidate FunctionID
	Receiver  TypeID
	Slot      uint32
	Type      TypeID
	// ResultBinder, when nonzero, is the declaration-local parameter newly
	// bound to Type by this projection, not a binding supplied by arguments.
	ResultBinder TypeID
}

// GenericRequirementFailure pairs a call-site error with its definition origin.
type GenericRequirementFailure struct {
	Candidate  FunctionID
	Diagnostic Diagnostic
	RequiredAt Origin
}

// All integer literals in one call share the lexical Int binding. Typed
// arguments do not need defaulting. Leave mixed literal categories alone.
func (call CallExpr) integerDefaultArgument() (CallArgument, bool) {
	var first CallArgument
	if call.Curry {
		return first, false
	}
	for _, arg := range call.Arguments {
		if !arg.Literal.Valid() {
			continue
		}
		if arg.Literal != LiteralInteger || arg.LiteralOutOfIntegerRange {
			return CallArgument{}, false
		}
		if !first.Literal.Valid() {
			first = arg
		}
	}
	return first, first.Literal.Valid()
}

// Compare whole plans: an exact match beats a plan requiring casts, but
// neither the number nor the position of casts breaks a tie.
func (p IndexedProgram) defaultIntegerOverloads(call CallExpr, matches []FunctionID) []FunctionID {
	if _, ok := call.integerDefaultArgument(); !ok {
		return matches
	}
	var exact, casts []FunctionID
	for _, id := range matches {
		fn, ok := p.findFunction(id)
		if !ok || fn.Generic || fn.Any || fn.Storage.Valid() {
			return matches
		}
		plan, ok := p.ResolveCallPlan(call, id)
		if !ok {
			continue
		}
		if slices.ContainsFunc(plan.Arguments, func(a ResolvedCallArgument) bool { return a.Adaptation == AdaptCast }) {
			casts = append(casts, id)
		} else {
			exact = append(exact, id)
		}
	}
	if len(exact) != 0 {
		return exact
	}
	if len(casts) != 0 {
		return casts
	}
	return matches
}

// FindCallCandidatesWithResolution ranks candidates without mutating the source call.
func (p IndexedProgram) FindCallCandidatesWithResolution(call CallExpr) CallCandidateResult {
	result, _ := p.findCallCandidates(call)
	matches := p.selectCandidateTier(result.Functions)
	if len(matches) > 1 {
		call.Arguments = append([]CallArgument(nil), call.Arguments...)
		for i := range call.Arguments {
			if call.Arguments[i].Literal.Valid() {
				call.Arguments[i].LiteralAmbiguous = true
			}
		}
		matches = p.defaultIntegerOverloads(call, matches)
	}
	if len(matches) > 1 {
		amb := Diagnostic{
			Severity: SeverityError,
			Code:     "OVERLOAD_CALL_AMBIGUOUS",
			Message:  fmt.Sprintf("call to %q is ambiguous between %d overloads", callLabel(call), len(matches)),
			Origin:   call.Origin,
		}
		result.OverloadAmbiguity = &amb
	}
	result.Call, result.Functions = call, matches
	result.OperationEvidence = slices.DeleteFunc(result.OperationEvidence, func(e GenericOperationEvidence) bool {
		return !slices.Contains(matches, e.Candidate)
	})
	result.FieldEvidence = slices.DeleteFunc(result.FieldEvidence, func(e FieldProjectionEvidence) bool {
		return !slices.Contains(matches, e.Candidate)
	})
	result.GenericBindings = slices.DeleteFunc(result.GenericBindings, func(b GenericCandidateBindings) bool {
		return !slices.Contains(matches, b.Candidate)
	})
	return result
}

// FindCallCandidates returns exact-type overload candidates for a direct call.
// It preserves table order among survivors, preferring exact array shapes to slice views.
func (p IndexedProgram) FindCallCandidates(call CallExpr) []FunctionID {
	result, _ := p.findCallCandidates(call)
	return result.Functions
}

// Also report whether the best applicable route precedes lexical lookup.
func (p IndexedProgram) findCallCandidates(call CallExpr) (CallCandidateResult, bool) {
	result := CallCandidateResult{Call: call}
	if call.Indirect != nil || call.Indexed != nil || call.DeferredOwner.Valid() || call.Name == "" || !p.callArgumentsHaveNoGenericTypes(call.Arguments) {
		return result, false
	}
	bestDistance := int(^uint(0) >> 1)
candidates:
	for position, distance := range p.visibleFunctions(call) {
		if distance > bestDistance {
			continue
		}
		function := p.functionAt(position)
		var bindings genericArgumentMatch
		var matched bool
		if function.Generic && len(function.GenericParameters) != 0 {
			bindings, matched = p.matchGenericCallArguments(call, function)
			if !matched {
				continue
			}
		} else if !callMatchesOverloadSelectorPrefix(call, function) {
			continue
		} else if !callMatchesFunction(p, call, function) {
			continue
		} else if len(function.Requirements) != 0 || len(function.FieldRequirements) != 0 {
			bindings, matched = p.matchGenericCallArguments(call, function)
		}
		var operations []GenericOperationEvidence
		var projections []FieldProjectionEvidence
		var projectedResult TypeID
		if matched {
			declaration, _ := p.findDeclaration(function.Declaration)
			var failure *GenericRequirementFailure
			projections, projectedResult, failure = p.checkFieldRequirements(function, bindings, call.Origin)
			if failure != nil {
				result.RequirementFailures = append(result.RequirementFailures, *failure)
				continue
			}
			for _, requirement := range function.Requirements {
				operation, code, message := p.checkDirectOperation(function, requirement, declaration.Scope, bindings, projectedResult)
				if code != "" {
					result.RequirementFailures = append(result.RequirementFailures, GenericRequirementFailure{
						Candidate: function.ID, RequiredAt: requirement.Origin,
						Diagnostic: Diagnostic{Severity: SeverityError, Code: code, Message: message, Origin: call.Origin},
					})
					continue candidates
				}
				if operation.Valid() {
					operations = append(operations, GenericOperationEvidence{Candidate: function.ID, Operation: operation})
				}
			}
		}
		if distance < bestDistance {
			result.Functions = result.Functions[:0]
			result.OperationEvidence = result.OperationEvidence[:0]
			result.FieldEvidence = result.FieldEvidence[:0]
			result.GenericBindings = result.GenericBindings[:0]
			bestDistance = distance
		}
		result.Functions = append(result.Functions, function.ID)
		result.OperationEvidence = append(result.OperationEvidence, operations...)
		result.FieldEvidence = append(result.FieldEvidence, projections...)
		if len(bindings.TypeArguments) != 0 {
			candidate := GenericCandidateBindings{Candidate: function.ID, GenericCallBindings: bindings.bindings(), ProjectedResult: projectedResult}
			// A surviving operation without evidence is still unresolved, even
			// when signature binding and the projected result are concrete.
			candidate.Deferred = candidate.Deferred || len(operations) != len(function.Requirements)
			if typ, ok := p.findType(function.Result); ok && typ.Kind == TypeProjectionTerm && !projectedResult.Valid() {
				candidate.Deferred = true
			}
			result.GenericBindings = append(result.GenericBindings, candidate)
		}
	}
	result.Functions = p.preferFixed(call, result.Functions)
	if !call.Curry {
		hasExactArity := false
		for _, id := range result.Functions {
			function, _ := p.findFunction(id)
			if !function.hasRest() && len(function.Parameters) == len(call.Arguments) {
				hasExactArity = true
				break
			}
		}
		if hasExactArity {
			result.Functions = slices.DeleteFunc(result.Functions, func(id FunctionID) bool {
				function, _ := p.findFunction(id)
				return !function.hasRest() && len(function.Parameters) != len(call.Arguments)
			})
		}
	}
	result.Functions = p.preferExactArrays(call, result.Functions)
	if len(result.Functions) > 1 && len(call.Arguments) == 1 && call.Arguments[0].Literal.Valid() {
		owner := p.callConstructorType(call)
		// Prefer direct storage to constructing a wrapper for another new.
		// Rank only survivors: a selector or label can exclude a storage overload.
		if owner.Valid() && (call.Qualifier == "" || call.Name == "new") {
			byStorage := make(map[StorageKind][]FunctionID)
			for _, id := range result.Functions {
				fn, ok := p.ordinaryLiteralConstructor(id, owner)
				if ok && fn.Storage.Valid() && fn.Parameters[0].Storage == fn.Storage {
					byStorage[fn.Storage] = append(byStorage[fn.Storage], id)
				}
			}
			for _, storage := range LiteralStoragePriority(call.Arguments[0].Literal) {
				if matches := byStorage[storage]; len(matches) != 0 {
					result.Functions = matches
					break
				}
			}
		}
	}

	if len(result.Functions) != 0 {
		result.RequirementFailures = nil
	}
	return result, bestDistance < 0 && len(result.Functions) != 0
}

// Call queries allow opaque type IDs in partial snapshots but have no caller
// function owner with which to interpret known generic terms.
func (p IndexedProgram) callArgumentsHaveNoGenericTypes(arguments []CallArgument) bool {
	seen := make(map[TypeID]bool)
	for _, argument := range arguments {
		if argument.Type.Valid() && !p.validTypeForGenericOwner(argument.Type, 0, seen, true) {
			return false
		}
	}
	return true
}

// Partial snapshots can contain cycles. Visit each reachable scope at most once.
func (p IndexedProgram) lexicalScopes(scope ScopeID) iter.Seq[Scope] {
	return func(yield func(Scope) bool) {
		seen := make(map[ScopeID]bool)
		for current, ok := p.findScope(scope); ok && !seen[current.ID]; current, ok = p.findScope(current.Parent) {
			seen[current.ID] = true
			if !yield(current) {
				return
			}
		}
	}
}

func (p IndexedProgram) importAliasVisible(scope ScopeID, declaration DeclID) bool {
	if len(p.ImportAliases) == 0 {
		return false
	}
	for current := range p.lexicalScopes(scope) {
		for alias := range p.declarationAliases(declaration) {
			if alias.Scope != current.ID {
				continue
			}
			if (alias.Source != ImportAliasSourceSelective && alias.Declaration == declaration && p.validImportAliasBinding(alias)) ||
				(slices.Contains(alias.Overloads, declaration) && p.validImportAliasBinding(alias)) {
				return true
			}
		}
		if !current.Parent.Valid() {
			break
		}
	}
	return false
}

// Screen unrelated spellings before walking scopes for every function.
// An empty name disables screening: leave owned calls and multiple aliases
// to the full visibility check, which handles provenance and shadowing.
type callScan struct {
	owner TypeID
	name  string
	alias *ImportAlias
}

func (p IndexedProgram) callScan(call CallExpr) callScan {
	s := callScan{owner: p.callConstructorType(call)}
	if s.owner.Valid() || call.Constructed.Valid() {
		return s
	}
	if call.Qualifier == "" {
		for i := range p.ImportAliases {
			a := &p.ImportAliases[i]
			if a.LocalName == call.Name {
				if s.alias != nil {
					return s
				}
				s.alias = a
			}
		}
	}
	s.name = call.Name
	return s
}

func (s callScan) possible(d Declaration) bool {
	return s.name == "" || d.Name == s.name ||
		s.alias != nil && (s.alias.Declaration == d.ID || slices.Contains(s.alias.Overloads, d.ID))
}

// callConstructorType resolves both T(...) and T.new(...) through the visible type binding.
func (p IndexedProgram) callConstructorType(call CallExpr) TypeID {
	if call.hasReceiver() {
		return 0
	}
	name := call.Name
	if call.Qualifier != "" {
		name = call.Qualifier
	}
	types := p.FindTypeCandidates(call.Scope, name)
	if len(types) != 1 {
		return 0
	}
	return types[0]
}

// Array formals supply argument zero directly. This does not establish
// receiver support for computed locals, nested calls or loop slots.
func (p IndexedProgram) namedReceiverType(scope ScopeID, id TypeID, formal bool) bool {
	if formal {
		if typ, ok := p.findType(id); ok && typ.Kind == TypeArray {
			return true
		}
	}
	return p.typedReceiver(scope, id)
}

// Named and nested scalar receivers require the same lexical type identity.
func (p IndexedProgram) typedReceiver(scope ScopeID, id TypeID) bool {
	if !p.checkedScalar(id) {
		return p.checkedString(scope, id)
	}
	if integer, ok := p.ResolveTypeName(scope, "Int"); ok && id == integer {
		return true
	}
	// A selective rename changes the local spelling, not the receiver type.
	typ, _ := p.findType(id)
	return p.selectiveReceiverVisible(scope, typ, "Int")
}

// Leaf bodies can share a module scope, so parameter and local blockers
// are not necessarily present in the scope graph. Only a winning home
// route can ignore such a blocker.
func (p IndexedProgram) hasHomeCandidate(call CallExpr) bool {
	if !call.hasReceiver() {
		return false
	}
	_, home := p.findCallCandidates(call)
	return home
}

func (p IndexedProgram) callVisibilityDistance(call CallExpr, declaration Declaration) (int, bool) {
	return p.callVisibilityForOwner(call, declaration, p.callConstructorType(call))
}

// Constructor lookup depends on the call, not the candidate. Resolve it
// once when scanning all functions in a full-core snapshot.
func (p IndexedProgram) callVisibilityForOwner(call CallExpr, declaration Declaration, owner TypeID) (int, bool) {
	if call.hasReceiver() {
		if declaration.OwnerType.Valid() || len(call.Arguments) == 0 {
			return 0, false
		}
		typ, ok := p.findType(p.receiverTypeID(call))
		if !ok {
			return 0, false
		}
		return p.operationProviderDistance(call, p.receiverHome(typ), declaration)
	}
	if call.Constructed.Valid() {
		v, ok := p.findType(call.Constructed)
		return 0, ok && v.Application != nil && v.Application.Base == owner && v.DefaultConstructor == declaration.ID
	}
	if owner.Valid() {
		name := call.Name
		if call.Qualifier == "" {
			name = "new"
		}
		ownerDeclaration := p.memberOwner(owner)
		return 0, ownerDeclaration.Valid() && declaration.Name == name && declaration.OwnerType == ownerDeclaration
	}
	if call.Qualifier != "" {
		return 0, declaration.Name == call.Name && p.qualifiedFunctionVisible(call.Scope, call.Qualifier, declaration)
	}
	return p.functionVisibilityDistance(call.Scope, call.Name, declaration)
}

// Declared tuples (including byte-backed String) carry their owner through
// the generated constructor, not through a nominal HomeModule field.
func (p IndexedProgram) receiverHome(typ Type) ModuleID {
	if typ.HomeModule.Valid() || !typ.DefaultConstructor.Valid() {
		return typ.HomeModule
	}
	owner, ok := p.findDeclaration(p.memberOwner(typ.ID))
	if !ok {
		return 0
	}
	scope, _ := p.findScope(owner.Scope)
	return scope.Module
}

func (p IndexedProgram) memberOwner(id TypeID) DeclID {
	typ, ok := p.findType(id)
	if !ok {
		return 0
	}
	if !typ.Declaration.Valid() && typ.DefaultConstructor.Valid() {
		if generated, found := p.findDeclaration(typ.DefaultConstructor); found {
			if owner, exists := p.findDeclaration(generated.OwnerType); exists && owner.Kind == DeclType {
				return owner.ID
			}
		}
	}
	return typ.Declaration
}

func (p IndexedProgram) functionVisibilityDistance(callScope ScopeID, name string, declaration Declaration) (int, bool) {
	if declaration.OwnerType.Valid() {
		return 0, false
	}
	caller, callerOK := p.findScope(callScope)
	declScope, declOK := p.findScope(declaration.Scope)
	canonical := name == declaration.Name
	if !callerOK || !declOK {
		return 0, canonical && declaration.Scope == callScope
	}
	sameModule := caller.Module == declScope.Module
	for distance := 0; ; distance++ {
		if distance >= len(p.Scopes) {
			return 0, false
		}
		if sameModule && canonical && caller.ID == declScope.ID {
			return distance, true
		}
		for alias := range p.declarationAliases(declaration.ID) {
			if alias.Scope != caller.ID {
				continue
			}
			if declaration.Kind == DeclFunction && alias.Source == ImportAliasSourceProlog && (alias.Declaration == declaration.ID || slices.Contains(alias.Overloads, declaration.ID)) &&
				(alias.LocalName != name || p.shadowsProlog(callScope, caller.ID, name)) {
				continue
			}
			if (alias.Source != ImportAliasSourceSelective && alias.Declaration == declaration.ID &&
				(canonical || declaration.Kind == DeclFunction && alias.LocalName == name) &&
				(declaration.Kind != DeclFunction || p.validImportAliasBinding(alias))) ||
				(alias.LocalName == name && slices.Contains(alias.Overloads, declaration.ID) && p.validImportAliasBinding(alias)) {
				return distance, true
			}
		}
		if !caller.Parent.Valid() {
			return 0, false
		}
		// An inapplicable inner overload can fall back to outer peers,
		// but not through an intervening parameter of the same name.
		if sameModule && canonical && caller.Function.Valid() {
			if fn, found := p.bodyScopeFunction(caller); found && namedParameterIndex(fn.Parameters, name) >= 0 {
				return 0, false
			}
		}
		next, ok := p.findScope(caller.Parent)
		if !ok {
			return 0, false
		}
		caller = next
	}
}

// Non-callable bindings hide a prolog function. Nearer overload sets
// participate in normal applicability and distance ranking.
func (p IndexedProgram) shadowsProlog(scope, prolog ScopeID, name string) bool {
	for current := range p.lexicalScopes(scope) {
		if current.ID == prolog {
			break
		}
		count, _, alias := p.lexicalNameBindings(current, name)
		for _, entry := range p.namedEntries(current, name) {
			if entry.Name == name {
				if decl, ok := p.findDeclaration(entry.Declaration); ok && decl.Kind == DeclFunction {
					count--
				}
			}
		}
		if len(alias.Overloads) > 0 && p.validImportAliasBinding(alias) {
			count--
		}
		if count != 0 {
			return true
		}
		if fn, found := p.bodyScopeFunction(current); found && namedParameterIndex(fn.Parameters, name) >= 0 {
			return true
		}
	}
	return false
}

func (p IndexedProgram) functionCandidateVisibilityDistance(scope ScopeID, declaration Declaration) (int, bool) {
	if distance, ok := p.functionVisibilityDistance(scope, declaration.Name, declaration); ok {
		return distance, true
	}
	for alias := range p.declarationAliases(declaration.ID) {
		if alias.Declaration == declaration.ID || slices.Contains(alias.Overloads, declaration.ID) {
			if distance, ok := p.functionVisibilityDistance(scope, alias.LocalName, declaration); ok {
				return distance, true
			}
		}
	}
	return 0, false
}

func (p IndexedProgram) functionVisible(scope ScopeID, declaration Declaration) bool {
	_, ok := p.functionVisibilityDistance(scope, declaration.Name, declaration)
	return ok
}

func (p IndexedProgram) qualifiedFunctionVisible(callScope ScopeID, qualifier string, declaration Declaration) bool {
	return !declaration.OwnerType.Valid() && p.qualifiedDeclarationVisible(callScope, qualifier, declaration)
}

func (p IndexedProgram) qualifiedDeclarationVisible(callScope ScopeID, qualifier string, declaration Declaration) bool {
	declScope, ok := p.findScope(declaration.Scope)
	if !ok || !declaration.Exported {
		return false
	}
	module := p.qualifiedImportTarget(callScope, qualifier)
	return module.Valid() && module == declScope.Module
}

func (p IndexedProgram) qualifiedImportTarget(callScope ScopeID, qualifier string) ModuleID {
	binding, ok := p.qualifiedImportBinding(callScope, qualifier)
	if !ok || binding.Target == p.scopeModule(callScope) {
		return 0
	}
	return binding.Target
}

func (p IndexedProgram) qualifiedImportBinding(callScope ScopeID, qualifier string) (ImportBinding, bool) {
	caller, ok := p.findScope(callScope)
	if !ok {
		return ImportBinding{}, false
	}
	module, ok := p.findModule(caller.Module)
	if !ok {
		return ImportBinding{}, false
	}
	var imported *ImportBinding
	imports := p.namedImports(module, qualifier)
	for i := range imports {
		binding := &imports[i]
		if binding.LocalName != qualifier {
			continue
		}
		if imported != nil {
			return ImportBinding{}, false
		}
		imported = binding
	}
	if imported == nil {
		return ImportBinding{}, false
	}
	return *imported, true
}

func (p IndexedProgram) qualifiedImportBindingByID(callScope ScopeID, id BindingID) (ImportBinding, bool) {
	caller, ok := p.findScope(callScope)
	if !ok {
		return ImportBinding{}, false
	}
	module, ok := p.findModule(caller.Module)
	if !ok {
		return ImportBinding{}, false
	}
	for _, binding := range module.Imports {
		if binding.ID == id {
			return binding, true
		}
	}
	return ImportBinding{}, false
}

func (p IndexedProgram) scopeModule(scopeID ScopeID) ModuleID {
	scope, ok := p.findScope(scopeID)
	if !ok {
		return 0
	}
	return scope.Module
}

func (p IndexedProgram) selectCandidateTier(candidates []FunctionID) []FunctionID {
	for _, tier := range []func(Function) bool{
		func(function Function) bool { return !function.Generic && !function.Any },
		func(function Function) bool { return function.Generic },
		func(function Function) bool { return function.Any },
	} {
		var selected []FunctionID
		for _, id := range candidates {
			function, ok := p.findFunction(id)
			if ok && tier(function) {
				selected = append(selected, id)
			}
		}
		if len(selected) > 0 {
			return selected
		}
	}
	return nil
}

func callMatchesFunction(program IndexedProgram, call CallExpr, function Function) bool {
	if function.Generic && len(function.GenericParameters) != 0 {
		_, ok := program.matchGenericCallArguments(call, function)
		return ok
	}
	return matchCallArguments(call, function.Parameters, func(argument CallArgument, parameter FunctionParameter) bool {
		return program.argumentMatchesParameter(argument, parameter, function, call.Scope)
	})
}

func matchCallArguments(call CallExpr, parameters []FunctionParameter, match func(CallArgument, FunctionParameter) bool) bool {
	return mapCallArgumentSlots(call, parameters, func(argument CallArgument, index int) bool {
		return match(argument, parameters[index])
	})
}

// mapCallArgumentSlots visits each actual argument in source order, with its formal slot.
func mapCallArgumentSlots(call CallExpr, parameters []FunctionParameter, visit func(CallArgument, int) bool) bool {
	rest := restSlot(parameters)
	if rest < 0 && len(call.Arguments) > len(parameters) {
		return false
	}
	matched := make([]bool, len(parameters))
	positional := 0
	labeled := false
	for actual, argument := range call.Arguments {
		if argument.Ordinal != nil && argument.Name != "" {
			return false
		}
		if argument.Ordinal != nil || argument.Name != "" {
			labeled = true
		} else if labeled {
			return false
		}
		index := positional
		if argument.Ordinal != nil {
			index = *argument.Ordinal
		} else if argument.Name != "" {
			index = namedParameterIndex(parameters, argument.Name)
		} else if rest >= 0 && positional == rest && rest+1 < len(parameters) && actual == len(call.Arguments)-1 && !call.Curry {
			// The required callable is outside the pack. A labeled tail instead
			// goes through normal slot lookup, leaving every positional item in xs.
			index = rest + 1
		} else if rest >= 0 && positional == rest {
			if !visit(argument, positional) {
				return false
			}
			matched[positional] = true
			continue
		} else {
			positional++
		}
		if index < 0 || index >= len(parameters) || matched[index] || !visit(argument, index) {
			return false
		}
		matched[index] = true
	}
	if !call.Curry {
		for index, parameter := range parameters {
			if !matched[index] && !parameter.Rest && !parameter.Default.Valid() {
				return false
			}
		}
	}
	return true
}

// FindTypeCandidates returns visible types, including through modeled
// aliases, with the nearest lexical scope taking precedence.
func (p IndexedProgram) FindTypeCandidates(scope ScopeID, name string) []TypeID {
	if name == "" {
		return nil
	}
	// Validate the entire ancestry before resolving any binding.
	seen := make(map[ScopeID]bool)
	for current, ok := p.findScope(scope); ok; current, ok = p.findScope(current.Parent) {
		if seen[current.ID] {
			return nil
		}
		seen[current.ID] = true
	}
	// A nearer binding shadows outer types even when it has the wrong kind.
	seen = make(map[ScopeID]bool)
	for current, ok := p.findScope(scope); ok; current, ok = p.findScope(current.Parent) {
		if seen[current.ID] {
			return nil
		}
		seen[current.ID] = true
		count, _, selectedImport := p.lexicalNameBindings(current, name)
		if count == 0 {
			continue
		}
		// A type cannot share a lexical name with another binding in a valid
		// snapshot; do not pick one from an invalid mixed binding either.
		if count > 1 {
			return nil
		}
		_, exportedAlias := p.findTypeAlias(selectedImport.Declaration)
		if selectedImport.Source == ImportAliasSourceSelective || selectedImport.Source == ImportAliasSourceProlog && exportedAlias {
			if id, ok := p.resolveImportedType(current, selectedImport); ok {
				return []TypeID{id}
			}
			return nil
		}
		hasType := false
		for _, entry := range p.namedEntries(current, name) {
			if entry.Name == name {
				decl, found := p.findDeclaration(entry.Declaration)
				hasType = hasType || found && decl.Kind == DeclType
			}
		}
		for _, alias := range p.namedAliases(current.ID, name) {
			if alias.Scope == current.ID && alias.LocalName == name {
				decl, found := p.findDeclaration(alias.Declaration)
				hasType = hasType || found && decl.Kind == DeclType
			}
		}
		if !hasType {
			return nil
		}
		break
	}
	if local := p.findFunctionScopedTypeDeclaration(scope, name); local.Valid() {
		if alias, ok := p.findTypeAlias(local); ok {
			decl, declOK := p.findDeclaration(local)
			owner, scopeOK := p.findScope(decl.Scope)
			target, typeOK := p.findType(alias.Target)
			if declOK && scopeOK && typeOK && target.Valid() && p.validLocalLiteralAlias(alias, decl, owner, target) {
				return []TypeID{alias.Target}
			}
		}
		return nil
	}
	bestDistance := int(^uint(0) >> 1)
	var matches []TypeID
	distance := 0
	seen = make(map[ScopeID]bool)
	for current, ok := p.findScope(scope); ok; current, ok = p.findScope(current.Parent) {
		if seen[current.ID] {
			return nil
		}
		seen[current.ID] = true
		if current.Kind != ScopeModule || !current.Initial {
			distance++
			continue
		}
		for _, entry := range p.namedEntries(current, name) {
			if entry.Name != name {
				continue
			}
			alias, ok := p.findTypeAlias(entry.Declaration)
			if !ok {
				continue
			}
			decl, _ := p.findDeclaration(entry.Declaration)
			_, imported := p.moduleImportAliasRHS(alias, decl)
			target, targetOK := p.findType(alias.Target)
			if !targetOK || !target.Valid() || !p.validModuleLiteralAlias(alias, decl, current, target) {
				return nil
			}
			if imported || !alias.importRHS().Valid() && target.Declaration != decl.ID {
				matches = append(matches, alias.Target)
				bestDistance = distance
			}
		}
		for _, alias := range p.namedAliases(current.ID, name) {
			if alias.Scope == current.ID && alias.LocalName == name {
				if typ, ok := p.selectiveTypeAliasTarget(current, alias); ok {
					matches = append(matches, typ)
					bestDistance = distance
				}
			}
		}
		break
	}
	if p.index != nil {
		matches = p.indexedNominals(scope, name, bestDistance, matches)
	} else {
		for _, typ := range p.Types {
			if typ.Kind != TypeNominal || typ.Name != name || !typ.Declaration.Valid() {
				continue
			}
			declaration, ok := p.findDeclaration(typ.Declaration)
			if !ok {
				continue
			}
			distance, visible := p.functionVisibilityDistance(scope, name, declaration)
			if !visible {
				continue
			}
			if distance < bestDistance {
				bestDistance = distance
				matches = matches[:0]
			}
			if distance == bestDistance {
				matches = append(matches, typ.ID)
			}
		}
	}
	if len(matches) == 0 {
		if id, ok := p.syntheticTupleTypeFromScopeName(scope, name); ok {
			return []TypeID{id}
		}
	}
	return matches
}

// syntheticTupleTypeFromScopeName resolves compiler-internal tuple owner bindings.
func (p IndexedProgram) syntheticTupleTypeFromScopeName(scope ScopeID, name string) (TypeID, bool) {
	if name == "" || name[0] != '$' {
		return 0, false
	}
	module := p.scopeModule(scope)
	if !module.Valid() {
		return 0, false
	}
	if p.index != nil {
		decl, ok := row(p.Declarations, p.index.synthetic, moduleSpelling{module, name})
		if !ok {
			return 0, false
		}
		typ, ok := p.findType(TypeID(decl.ID))
		return typ.ID, ok && typ.Kind == TypeTuple
	}
	for _, decl := range p.Declarations {
		if decl.Kind != DeclType || decl.Name != name {
			continue
		}
		declScope, ok := p.findScope(decl.Scope)
		if !ok || declScope.Module != module || !declScope.Initial {
			continue
		}
		typ, ok := p.findType(TypeID(decl.ID))
		return typ.ID, ok && typ.Kind == TypeTuple
	}
	return 0, false
}

func (p IndexedProgram) typeVisible(scope ScopeID, typeID TypeID) bool {
	typ, ok := p.findType(typeID)
	if !ok {
		return true
	}
	if _, ok := p.findDeclaration(typ.Declaration); !ok {
		return false
	}
	if typ.Kind == TypeNominal && typ.Name != "" {
		resolved, resolvedOK := p.ResolveTypeName(scope, typ.Name)
		if resolvedOK && resolved == typeID {
			return true
		}
		for current := range p.lexicalScopes(scope) {
			moduleScope := current.Kind == ScopeModule && current.Initial
			if !moduleScope && current.Kind != ScopeFunction {
				continue
			}
			entries := current.Entries
			if p.index != nil {
				entries = p.index.aliasEntries[scopedAliasTarget{current.ID, typeID}]
			}
			for _, entry := range entries {
				alias, ok := p.findTypeAlias(entry.Declaration)
				if !ok || alias.Target != typeID {
					continue
				}
				// Check the binding, not just its TypeID: a nearer alias may
				// shadow the spelling even if it names the same type.
				local := p.findFunctionScopedTypeDeclaration(scope, entry.Name)
				if moduleScope {
					if local.Valid() || !alias.importRHS().Valid() {
						continue
					}
					if resolved, ok := p.ResolveTypeName(scope, entry.Name); !ok || resolved != typeID {
						continue
					}
					declaration, ok := p.findDeclaration(entry.Declaration)
					if !ok || !p.validModuleLiteralAlias(alias, declaration, current, typ) {
						continue
					}
					return true
				} else if local != entry.Declaration {
					continue
				}
				if p.aliasReachesModuleInlineImport(alias, typ) {
					return true
				}
			}
			if !moduleScope {
				continue
			}
			aliases := p.ImportAliases
			if p.index != nil {
				aliases = p.index.selectiveTypes[current.ID]
			}
			for _, alias := range aliases {
				if target, ok := p.selectiveTypeAliasTarget(current, alias); !ok || target != typeID {
					continue
				}
				// Resolve the local spelling at the call site, not at the import
				// site: a nearer type can shadow the selected binding.
				if resolved, ok := p.ResolveTypeName(scope, alias.LocalName); ok && resolved == typeID {
					return true
				}
			}
			break
		}
		return false
	}
	return true
}

func (p IndexedProgram) argumentMatchesParameter(argument CallArgument, parameter FunctionParameter, function Function, scope ScopeID) bool {
	if parameter.Storage.Valid() {
		return argument.Literal.Valid() && literalStorageAllowed(argument, parameter.Storage)
	}
	if function.Generic || function.Any {
		return argument.Type.Valid() || argument.Literal.Valid()
	}
	if argument.Type.Valid() {
		return p.exactArgumentType(argument.Type, parameter.Type) || p.fitsUnion(argument.Type, parameter.Type) || p.fixedToSlice(argument.Type, parameter.Type)
	}
	if !argument.Literal.Valid() {
		return false
	}
	if _, _, ok := p.literalConstructor(scope, parameter.Type, argument); ok {
		return true
	}
	_, _, ok := p.literalNominalConstructorForParameter(scope, parameter.Type, argument)
	return ok
}

func callLabel(call CallExpr) string {
	if call.Shorthand {
		return call.Qualifier
	}
	if call.Qualifier != "" {
		return strings.TrimSpace(call.Qualifier) + "." + strings.TrimSpace(call.Name)
	}
	return strings.TrimSpace(call.Name)
}
