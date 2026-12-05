package ir

import (
	"fmt"
	"slices"

	"github.com/rowland/tuppence/tup/ast"
)

// This slice resolves a single unqualified contract selector declared in the
// same module. Contracts are not ordinary value types.
func localExplicitBound(lhs *ast.FunctionDeclarationLHS, contracts map[string][]*ast.TypeDeclaration) (*ast.TypeDeclaration, *ast.TypeIdentifier, bool) {
	if lhs.ParameterTypes == nil {
		return nil, nil, false
	}
	for _, selector := range lhs.ParameterTypes.Parameters {
		name := explicitSelectorName(selector)
		if name == nil {
			continue
		}
		matches := contracts[name.Name]
		if len(matches) == 0 {
			continue
		}
		if _, direct := selector.(*ast.TypeReference); !direct || len(matches) != 1 || len(lhs.ParameterTypes.Parameters) != 1 {
			return nil, name, true
		}
		return matches[0], name, true
	}
	return nil, nil, false
}

// Recognize the base name even in unsupported constructor forms so the bound
// cannot disappear when the rest of the selector list contains a valid binder.
func explicitSelectorName(node ast.Node) *ast.TypeIdentifier {
	switch selector := node.(type) {
	case *ast.TypeReference:
		if selector != nil && len(selector.Identifiers) == 0 {
			return selector.TypeIdentifier
		}
	case *ast.GenericType:
		return explicitSelectorName(selector.BaseType)
	case *ast.NamedTuple:
		return selector.TypeIdentifier
	case *ast.DynamicArrayType:
		return explicitSelectorName(selector.ElementType)
	case *ast.FixedSizeArrayType:
		return explicitSelectorName(selector.ElementType)
	case *ast.NilableType:
		return explicitSelectorName(selector.InnerType)
	case *ast.FallibleType:
		return explicitSelectorName(selector.InnerType)
	}
	return nil
}

// Lower a one-binder contract of pure binary self-type operations. Unsupported
// members or body shapes must not silently weaken the bound.
func applyExplicitOperationBound(candidate *pendingFunction, files SourceFileTable) *Diagnostic {
	f := &candidate.function
	diagnose := func(code, message string, origin Origin) *Diagnostic {
		return &Diagnostic{Severity: SeverityError, Code: code, Message: message, Origin: origin}
	}
	contract := candidate.bound.RHS.(*ast.ContractDeclaration)
	parameters := candidate.bound.LHS.TypeParameters
	if parameters == nil || len(parameters.Parameters) != 1 || parameters.Parameters[0].Identifier == nil || contract.Members == nil || len(contract.Members.Members) == 0 || len(f.Parameters) != 1 || !f.Result.Valid() || f.Parameters[0].Type != f.Result {
		return diagnose("GENERIC_CONTRACT_BOUND_UNSUPPORTED", "expected one contract binder and a matching function input and result", f.Origin)
	}
	name := parameters.Parameters[0].Identifier.Name
	var declared []OperationRequirement
	for _, entry := range contract.Members.Members {
		member, ok := entry.(*ast.ContractFunction)
		if !ok || member.LHS == nil || member.LHS.Name == nil || member.Type == nil || member.Type.HasSideEffects || member.Type.ReturnType == nil || len(member.Type.Parameters) != 2 || parsedBareName(member.Type.ReturnType.Type) != name {
			return diagnose("GENERIC_CONTRACT_MEMBER_UNSUPPORTED", "expected a pure binary operation returning the contract binder", parsedFunctionOriginNode(candidate.bound.LHS.Name, files))
		}
		origin := parsedFunctionOriginNode(member.LHS.Name, files)
		selector := parsedFunctionGenericParameters(member.LHS)
		if len(selector) != 1 || selector[0].Name != name || len(member.LHS.ParameterTypes.Parameters) != 1 {
			return diagnose("GENERIC_CONTRACT_MEMBER_UNSUPPORTED", "expected the contract binder as operation selector", origin)
		}
		for i, arg := range member.Type.Parameters {
			_, node := parsedFunctionParameter(arg, i)
			if parsedBareName(node) != name {
				return diagnose("GENERIC_CONTRACT_MEMBER_UNSUPPORTED", "expected the contract binder as operation input", origin)
			}
		}
		declared = append(declared, OperationRequirement{Name: member.LHS.Name.Name, Parameters: []TypeID{f.Result, f.Result}, Result: f.Result, Effect: EffectPure, Origin: origin})
	}
	for _, field := range f.FieldRequirements {
		return diagnose("GENERIC_CONTRACT_UNCOVERED", fmt.Sprintf("explicit contract does not cover field %q", field.Name), field.Origin)
	}
	if len(f.Requirements) == 0 {
		return diagnose("GENERIC_CONTRACT_BODY_UNSUPPORTED", "cannot check this body against the explicit contract yet", f.Origin)
	}
	for _, needed := range f.Requirements {
		if !slices.ContainsFunc(declared, func(member OperationRequirement) bool {
			return member.Name == needed.Name && member.Effect == needed.Effect && member.Result == needed.Result && slices.Equal(member.Parameters, needed.Parameters)
		}) {
			return diagnose("GENERIC_CONTRACT_UNCOVERED", fmt.Sprintf("explicit contract does not cover operation %q", needed.Name), needed.Origin)
		}
	}
	f.Requirements = declared
	return nil
}
