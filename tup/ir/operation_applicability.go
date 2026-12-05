package ir

import (
	"fmt"
	"slices"
	"strings"
)

// checkDirectOperation handles one operation over known nominal types.
// Zero evidence and an empty code mean checking is deferred.
func (p IndexedProgram) checkDirectOperation(call CallExpr, function Function, scope ScopeID) (FunctionID, string, string) {
	if len(function.Requirements) != 1 {
		return 0, "", ""
	}
	bindings, ok := p.bindGenericCallArguments(call, function)
	if !ok {
		return 0, "", ""
	}
	concrete := func(id TypeID) (Type, bool) {
		term, ok := p.Types.Find(id)
		if ok && term.Kind == TypeGenericParameter && term.Declaration == function.Declaration {
			slot := slices.Index(function.GenericParameters, term.Name)
			if slot < 0 {
				return Type{}, false
			}
			term, ok = p.Types.Find(bindings.TypeArguments[slot])
		}
		return term, ok && term.Kind == TypeNominal
	}
	requirement := function.Requirements[0]
	result, ok := concrete(requirement.Result)
	if !ok {
		return 0, "", ""
	}
	operation := CallExpr{Scope: scope, Name: requirement.Name}
	names := make([]string, 0, len(requirement.Parameters))
	for _, term := range requirement.Parameters {
		typ, ok := concrete(term)
		if !ok {
			return 0, "", ""
		}
		operation.Arguments = append(operation.Arguments, CallArgument{Type: typ.ID})
		names = append(names, typ.Name)
	}
	best := int(^uint(0) >> 1)
	var selected FunctionID
	var ambiguous, deferred bool
	for _, candidate := range p.Functions {
		decl, ok := p.Declarations.Find(candidate.Declaration)
		if !ok || decl.Name != operation.Name || candidate.Effect != requirement.Effect {
			continue
		}
		distance, visible := p.functionVisibilityDistance(scope, decl)
		if !visible || distance > best {
			continue
		}
		if !candidate.ResultPending {
			if !candidate.Result.Valid() {
				continue
			}
			if typ, known := p.Types.Find(candidate.Result); known && typ.Kind != TypeGenericParameter && typ.ID != result.ID {
				continue
			}
		}
		if candidate.Generic {
			if !callMatchesFunction(p, operation, candidate) {
				continue
			}
		} else if !matchCallArguments(operation, candidate.Parameters, func(argument CallArgument, parameter FunctionParameter) bool {
			if parameter.Type == argument.Type {
				return true
			}
			formal, ok := p.Types.Find(parameter.Type)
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
		if candidate.Result != result.ID {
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
	signature := fmt.Sprintf("%s(%s) -> %s", requirement.Name, strings.Join(names, ", "), result.Name)
	if ambiguous {
		return 0, "GENERIC_OPERATION_AMBIGUOUS", "ambiguous required operation " + signature
	}
	return 0, "GENERIC_OPERATION_MISSING", "missing required operation " + signature
}
