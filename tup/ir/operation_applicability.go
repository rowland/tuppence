package ir

import (
	"fmt"
	"slices"
	"strings"
)

// checkDirectOperation handles one exact operation over known concrete types.
// Zero evidence and an empty code mean checking is deferred.
func (p IndexedProgram) checkDirectOperation(function Function, requirement OperationRequirement, scope ScopeID, bindings genericArgumentMatch, projectedResult TypeID) (FunctionID, string, string) {
	concrete := func(id TypeID) (Type, bool) {
		term, ok := p.Types.Find(id)
		if ok && term.Kind == TypeGenericParameter && term.Declaration == function.Declaration {
			slot := slices.Index(function.GenericParameters, term.Name)
			if slot < 0 {
				return Type{}, false
			}
			term, ok = p.Types.Find(bindings.TypeArguments[slot])
		} else if ok && term.Kind == TypeProjectionTerm && term.ID == function.Result && term.Declaration == function.Declaration {
			term, ok = p.Types.Find(projectedResult)
		}
		return term, ok && p.concreteProjectionType(term.ID, make(map[TypeID]bool))
	}
	display := func(typ Type) string {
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
	operation := CallExpr{Scope: scope, Name: requirement.Name}
	var receiverModule ModuleID
	names := make([]string, 0, len(requirement.Parameters))
	for i, term := range requirement.Parameters {
		typ, ok := concrete(term)
		if !ok {
			return 0, "", ""
		}
		if requirement.UFCS && i == 0 {
			receiverModule = typ.HomeModule
		}
		operation.Arguments = append(operation.Arguments, CallArgument{Type: typ.ID})
		names = append(names, display(typ))
	}
	best := int(^uint(0) >> 1)
	var selected FunctionID
	var ambiguous, deferred bool
	for _, candidate := range p.Functions {
		decl, ok := p.Declarations.Find(candidate.Declaration)
		if !ok || candidate.Effect != requirement.Effect {
			continue
		}
		distance, visible := p.functionVisibilityDistance(scope, operation.Name, decl)
		if decl.Name == operation.Name && receiverModule.Valid() && p.receiverModuleProviderVisible(scope, receiverModule, decl) {
			// Receiver-module candidates are tried before any lexical distance.
			distance, visible = -1, true
		}
		if !visible || distance > best {
			continue
		}
		providerResult := candidate.Result
		if !candidate.ResultPending {
			if !candidate.Result.Valid() {
				continue
			}
			// A projection term is a symbolic result, not a concrete return type.
			// The generic-provider path below defers its resolution.
			if requirement.Fallible {
				union, known := p.Types.Find(candidate.Result)
				if !known || union.Kind != TypeUnion || !union.ErrorPlaceholder || len(union.Elements) != 1 {
					continue
				}
				providerResult = union.Elements[0]
			}
			if typ, known := p.Types.Find(providerResult); known && typ.Kind != TypeGenericParameter && typ.Kind != TypeProjectionTerm && typ.ID != result.ID {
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
		if providerResult != result.ID {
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
	resultName := display(result)
	if requirement.Fallible {
		resultName = "!" + resultName
	}
	signature := fmt.Sprintf("%s(%s) -> %s", requirement.Name, strings.Join(names, ", "), resultName)
	if ambiguous {
		return 0, "GENERIC_OPERATION_AMBIGUOUS", "ambiguous required operation " + signature
	}
	return 0, "GENERIC_OPERATION_MISSING", "missing required operation " + signature
}

func (p IndexedProgram) receiverModuleProviderVisible(scope ScopeID, receiverModule ModuleID, decl Declaration) bool {
	provider, ok := p.Scopes.Find(decl.Scope)
	if !ok || provider.Module != receiverModule || provider.Kind != ScopeModule {
		return false
	}
	definition, ok := p.Scopes.Find(scope)
	return ok && (definition.Module == receiverModule ||
		(decl.Exported && moduleImports(p.Modules, definition.Module, receiverModule)))
}
