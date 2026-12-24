package ir

import (
	"fmt"
	"iter"
	"slices"
	"strings"
)

// Substitute only terms owned by this declaration. Operation requirements
// and the selected result use the same declaration-order arguments.
func (p IndexedProgram) concreteSignatureTerm(function Function, arguments []TypeID, projectedResult, id TypeID) (Type, bool) {
	term, ok := p.findType(id)
	if ok && term.Kind == TypeGenericParameter && term.Declaration == function.Declaration {
		slot := slices.Index(function.GenericParameters, term.Name)
		if slot < 0 || slot >= len(arguments) {
			return Type{}, false
		}
		term, ok = p.findType(arguments[slot])
	} else if ok && term.Kind == TypeProjectionTerm && term.ID == function.Result && term.Declaration == function.Declaration {
		term, ok = p.findType(projectedResult)
	}
	return term, ok && p.concreteProjectionType(term.ID, make(map[TypeID]bool))
}

// checkDirectOperation substitutes known types without defaulting literals.
// Zero evidence and an empty code mean checking is deferred.
func (p IndexedProgram) checkDirectOperation(function Function, requirement OperationRequirement, scope ScopeID, bindings genericArgumentMatch, projectedResult TypeID) (FunctionID, string, string) {
	concrete := func(id TypeID) (Type, bool) {
		return p.concreteSignatureTerm(function, bindings.TypeArguments, projectedResult, id)
	}
	display := func(typ Type) string {
		if typ.Kind == TypeAny {
			return "any"
		}
		if typ.Name != "" {
			return typ.Name
		}
		if decl, ok := p.typeDeclaration(typ); ok {
			return decl.Name
		}
		return fmt.Sprintf("type #%d", typ.ID)
	}
	result, ok := concrete(requirement.Result)
	if !ok {
		return 0, "", ""
	}
	operation := CallExpr{Scope: scope, Name: requirement.Name, Origin: requirement.Origin}
	var receiverModule ModuleID
	names := make([]string, 0, len(requirement.Parameters))
	for i := range requirement.Parameters {
		a := requirement.argument(i)
		if a.IntegerLiteral != nil {
			operation.Arguments = append(operation.Arguments, a)
			names = append(names, operationIntegerText(a))
			continue
		}
		typ, ok := concrete(a.Type)
		if !ok {
			return 0, "", ""
		}
		if requirement.UFCS && i == 0 {
			receiverModule = typ.HomeModule
		}
		operation.Arguments = append(operation.Arguments, CallArgument{Type: typ.ID})
		names = append(names, display(typ))
	}
	if operation.Name == "new" || len(requirement.Literals) > 0 {
		id, ambiguous, deferred := p.resolveRequiredCall(function.ID, requirement, operation, result)
		if id.Valid() || deferred {
			return id, "", ""
		}
		return missingOperation(requirement, names, display(result), ambiguous)
	}
	best := int(^uint(0) >> 1)
	var selected FunctionID
	var ambiguous, deferred bool
	for position, distance := range p.operationProviders(operation, receiverModule) {
		candidate := p.Functions[position]
		if candidate.Effect != requirement.Effect || distance > best {
			continue
		}
		exactResult, ok := p.operationResult(candidate, requirement, result.ID)
		if !ok {
			continue
		}
		if candidate.Generic {
			if !callMatchesFunction(p, operation, candidate) {
				continue
			}
		} else if !matchCallArguments(operation, candidate.Parameters, func(argument CallArgument, parameter FunctionParameter) bool {
			if p.exactValueType(parameter.Type, argument.Type) {
				return true
			}
			formal, ok := p.findType(parameter.Type)
			return ok && formal.Kind == TypeAny
		}) {
			continue
		}
		if candidate.Generic || candidate.Any || candidate.ResultPending {
			// General operation resolution is not part of this exact-match slice.
			// An applicable non-exact candidate might satisfy the requirement.
			if distance < best {
				best, selected, ambiguous = distance, 0, false
				deferred = true
			} else if !selected.Valid() {
				deferred = true
			}
			continue
		}
		if !exactResult {
			continue
		}
		if distance < best || !selected.Valid() {
			best, selected, ambiguous, deferred = distance, candidate.ID, false, false
		} else {
			ambiguous = true
		}
	}
	if deferred {
		return 0, "", ""
	}
	if selected.Valid() && !ambiguous {
		return selected, "", ""
	}
	return missingOperation(requirement, names, display(result), ambiguous)
}

// Pending results and generic terms can still match after specialization;
// reject known mismatches before deferring any such provider.
func (p IndexedProgram) operationResult(fn Function, req OperationRequirement, want TypeID) (exact, possible bool) {
	if fn.ResultPending {
		return false, true
	}
	id := fn.Result
	if req.Fallible {
		union, ok := p.findType(id)
		payloadID := p.FalliblePayload(union)
		if !ok || !payloadID.Valid() {
			return false, false
		}
		id = payloadID
	}
	if p.exactValueType(id, want) {
		return true, true
	}
	term, ok := p.findType(id)
	return false, id.Valid() && (!ok || term.Kind == TypeGenericParameter || term.Kind == TypeProjectionTerm)
}

func missingOperation(requirement OperationRequirement, names []string, resultName string, ambiguous bool) (FunctionID, string, string) {
	if requirement.Fallible {
		resultName = "!" + resultName
	}
	signature := fmt.Sprintf("%s(%s) -> %s", requirement.Name, strings.Join(names, ", "), resultName)
	if ambiguous {
		return 0, "GENERIC_OPERATION_AMBIGUOUS", "ambiguous required operation " + signature
	}
	return 0, "GENERIC_OPERATION_MISSING", "missing required operation " + signature
}

// Literal requirements and constructors are calls, not formal signatures.
// Resolve first (including storage priority and integer defaulting), then
// check the selected provider's effect and result, never a losing overload.
func (p IndexedProgram) resolveRequiredCall(owner FunctionID, req OperationRequirement, call CallExpr, result Type) (id FunctionID, ambiguous, deferred bool) {
	if call.Name == "new" {
		call.Qualifier = p.operationOwnerName(call.Scope, result)
		if call.Qualifier == "" {
			return 0, false, false
		}
	}
	// A generic provider cannot use its own requirement as evidence.
	if slices.Contains(p.operationStack, owner) {
		return 0, false, false
	}
	p.operationStack = append(p.operationStack, owner)
	candidates := p.FindCallCandidatesWithResolution(call)
	if len(candidates.Functions) != 1 {
		return 0, candidates.OverloadAmbiguity != nil, false
	}
	fn, ok := p.findFunction(candidates.Functions[0])
	if !ok || fn.Effect != req.Effect {
		return 0, false, false
	}
	exactResult, ok := p.operationResult(fn, req, result.ID)
	if !ok {
		return 0, false, false
	}
	if fn.Generic || fn.Any || fn.ResultPending {
		return 0, false, true
	}
	if !exactResult {
		return 0, false, false
	}
	plan, ok := p.ResolveCallPlan(candidates.Call, fn.ID)
	if !ok {
		return 0, false, false
	}
	for _, arg := range plan.Arguments {
		if arg.Source.Type.Valid() && !p.exactValueType(fn.Parameters[arg.Parameter].Type, arg.Source.Type) {
			return 0, false, false
		}
	}
	return fn.ID, false, false
}

// Recover a visible spelling of the substituted owner for ordinary T.new
// lookup. A shadowed canonical name must never redirect the requirement.
func (p IndexedProgram) operationOwnerName(scope ScopeID, result Type) string {
	matches := func(name string) bool {
		id, ok := p.ResolveTypeName(scope, name)
		return ok && id == result.ID
	}
	if d, ok := p.typeDeclaration(result); ok && matches(d.Name) {
		return d.Name
	}
	for _, alias := range p.ImportAliases {
		if alias.LocalName != "" && matches(alias.LocalName) {
			return alias.LocalName
		}
	}
	for _, alias := range p.Aliases {
		if alias.Target == result.ID {
			if d, ok := p.findDeclaration(alias.Declaration); ok && matches(d.Name) {
				return d.Name
			}
		}
	}
	return ""
}

// Exact typed operations use lexical names. UFCS
// additionally admits receiver-module providers (including private local and
// owned declarations), so neither direct nor export buckets alone suffice.
func (p IndexedProgram) operationProviders(operation CallExpr, receiver ModuleID) iter.Seq2[int, int] {
	return func(yield func(int, int) bool) {
		if p.index != nil && !receiver.Valid() {
			for _, route := range p.lexicalRoutes(operation) {
				if !yield(route.position, route.distance) {
					return
				}
			}
			return
		}
		// Both home and lexical providers must match the spelling or
		// a local alias. Leave visibility and ranking to the usual checks.
		scan := p.callScan(operation)
		for i := range p.Functions {
			decl, ok := p.findDeclaration(p.Functions[i].Declaration)
			if !ok || !scan.possible(decl) {
				continue
			}
			distance, visible := p.operationProviderDistance(operation, receiver, decl)
			if visible && !yield(i, distance) {
				return
			}
		}
	}
}

// Home is closer than every lexical scope. Candidate matching, not the
// presence of a spelling, decides whether that distance wins.
func (p IndexedProgram) operationProviderDistance(call CallExpr, receiver ModuleID, decl Declaration) (int, bool) {
	if receiver.Valid() && decl.Name == call.Name && p.receiverModuleProviderVisible(call, receiver, decl) {
		return -1, true
	}
	return p.functionVisibilityDistance(call.Scope, call.Name, decl)
}

// A selective type import has no module qualifier. A prolog alias of the
// same type does not grant access to the module's other exports.
func (p IndexedProgram) selectiveReceiverVisible(scope ScopeID, typ Type, export string) bool {
	home := p.receiverHome(typ)
	for parent := range p.lexicalScopes(scope) {
		if parent.Kind != ScopeModule || !parent.Initial {
			continue
		}
		aliases := p.ImportAliases
		if p.index != nil {
			aliases = p.index.selectiveByScope[parent.ID]
		}
		for _, alias := range aliases {
			if alias.Scope != parent.ID || alias.Source != ImportAliasSourceSelective || alias.Module != home || export != "" && alias.ExportName != export {
				continue
			}
			// The selected declaration can itself be an alias. Compare its
			// resolved identity, not its declaration or storage layout.
			count, _, _ := p.lexicalNameBindings(parent, alias.LocalName)
			if id, ok := p.selectiveTypeAliasTarget(parent, alias); ok && id == typ.ID && count == 1 {
				return true
			}
		}
	}
	return false
}

func (p IndexedProgram) receiverModuleProviderVisible(call CallExpr, receiverModule ModuleID, decl Declaration) bool {
	scope := call.Scope
	provider, ok := p.findScope(decl.Scope)
	if !ok || provider.Module != receiverModule || provider.Kind != ScopeModule {
		return false
	}
	definition, ok := p.findScope(scope)
	if !ok || definition.Module == receiverModule {
		return ok
	}
	if !decl.Exported {
		return false
	}
	if p.moduleImports(definition.Module, receiverModule) {
		return true
	}
	if len(call.Arguments) > 0 {
		typ, _ := p.findType(p.receiverTypeID(call))
		if p.selectiveReceiverVisible(scope, typ, "") {
			return true
		}
	}
	// The prolog is selective. A lexical competitor does not hide a
	// home provider, but an excluded export is not a prolog binding.
	for alias := range p.declarationAliases(decl.ID) {
		if alias.Source != ImportAliasSourceProlog || alias.LocalName != decl.Name ||
			(alias.Declaration != decl.ID && !slices.Contains(alias.Overloads, decl.ID)) {
			continue
		}
		for parent := range p.lexicalScopes(scope) {
			if parent.ID == alias.Scope && p.validImportAliasBinding(alias) {
				return true
			}
		}
	}
	return false
}
