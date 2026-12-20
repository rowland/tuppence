package ir

import (
	"fmt"

	"github.com/rowland/tuppence/tup/ast"
)

// A tuple bound may have rejected an operation while the module types were
// still staged. Don't check its selectors a second time against the rolled-back
// type table: an otherwise valid name would now appear to be missing.
func contractMemberAlreadyRejected(contracts []*localContract, diagnostics []Diagnostic, files SourceFileTable) bool {
	if len(diagnostics) == 0 || len(contracts) == 0 {
		return false
	}
	failed := make(map[Span]bool)
	for _, d := range diagnostics {
		if d.Severity == SeverityError {
			failed[d.Origin.Primary] = true
		}
	}
	for _, c := range contracts {
		for _, entry := range c.members {
			m, ok := entry.node.(*ast.ContractFunction)
			if !ok || m == nil || m.LHS == nil {
				continue
			}
			if failed[parsedFunctionOriginNode(m.LHS.Name, files).Primary] {
				return true
			}
			if bound := m.LHS.BoundedTypeParameter; bound != nil && failed[parsedFunctionOriginNode(bound.Name, files).Primary] {
				return true
			}
			if m.LHS.ParameterTypes != nil {
				for _, selector := range m.LHS.ParameterTypes.Parameters {
					_, _, origin := overloadSelectorElement(selector, files)
					if failed[origin.Primary] {
						return true
					}
				}
			}
		}
	}
	return false
}

// A contract binder has no concrete TypeID at declaration time. Keep it
// distinct from every named type, including aliases that share a TypeID.
type contractSelectorSlot struct {
	integer                integerRequirementKey
	typ                    TypeID
	binder, fallible, rest bool
}

// Both written selectors and signature slots use this canonical key.
func (p IndexedProgram) contractSelectorSlot(scope ScopeID, binder string, node ast.Node, origin Origin) (contractSelectorSlot, *Diagnostic) {
	var slot contractSelectorSlot
	if arg, ok := p.operationInteger(scope, origin, node); ok {
		slot.integer = operationIntegerKey(arg)
		return slot, nil
	}
	switch t := node.(type) {
	case *ast.FallibleType:
		slot.fallible, node = true, t.InnerType
	case *ast.UnionWithError:
		if len(t.Members) == 1 {
			slot.fallible, node = true, t.Members[0]
		}
	}
	if name := parsedBareName(node); name != "" {
		if name == binder && name != "_" {
			slot.binder = true
			return slot, nil
		}
		d := parsedCallDiagnostic(origin, "CONTRACT_SELECTOR_MISMATCH", fmt.Sprintf("%q is not the enclosing contract binder", name))
		return slot, &d
	}
	if ref, ok := node.(*ast.TypeReference); ok {
		id, d := p.resolveOverloadSelectorTypeReference(scope, ref, origin)
		slot.typ = id
		return slot, d
	}
	d := parsedCallDiagnostic(origin, "GENERIC_CONTRACT_MEMBER_UNSUPPORTED", "expected the contract binder or a named type")
	return slot, &d
}

type contractSignature struct {
	name    string
	origin  Origin
	slots   []contractSelectorSlot
	written int
	invalid *Diagnostic
}

func (p IndexedProgram) contractSignature(scope ScopeID, m *ast.ContractFunction, binder string, files SourceFileTable) (contractSignature, *Diagnostic) {
	sig := contractSignature{name: m.LHS.Name.Name, origin: parsedFunctionOriginNode(m.LHS.Name, files)}
	if bound := m.LHS.BoundedTypeParameter; bound != nil {
		code := "CONTRACT_SELECTOR_BINDER"
		if len(mixedBoundedSelectors(m.LHS)) != 0 {
			code = "BOUNDED_SELECTOR_UNSUPPORTED"
		}
		d := parsedCallDiagnostic(parsedFunctionOriginNode(bound.Name, files), code, "contract operations cannot introduce a type parameter")
		return sig, &d
	}
	result, d := p.contractSelectorSlot(scope, binder, m.Type.ReturnType.Type, sig.origin)
	if d != nil {
		diagnostic := parsedCallDiagnostic(sig.origin, "GENERIC_CONTRACT_MEMBER_UNSUPPORTED", "expected the binder or a known result type")
		return sig, &diagnostic
	}
	sig.slots = append(sig.slots, result)
	for _, arg := range m.Type.Parameters {
		_, node := parsedFunctionParameter(arg)
		slot, d := p.contractSelectorSlot(scope, binder, node, sig.origin)
		if d != nil {
			diagnostic := parsedCallDiagnostic(sig.origin, "GENERIC_CONTRACT_MEMBER_UNSUPPORTED", "expected the binder or a known parameter type")
			return sig, &diagnostic
		}
		switch arg.(type) {
		case *ast.RestParameter, *ast.LabeledRestParameter:
			slot.rest = true
		}
		sig.slots = append(sig.slots, slot)
	}
	if m.LHS.ParameterTypes == nil {
		return sig, nil
	}
	sig.written = len(m.LHS.ParameterTypes.Parameters)
	for j, sel := range m.LHS.ParameterTypes.Parameters {
		elem, rest, origin := overloadSelectorElement(sel, files)
		if j >= len(sig.slots) {
			d := parsedCallDiagnostic(origin, "CONTRACT_SELECTOR_EXCESS", "contract selector has no corresponding parameter")
			return sig, &d
		}
		got, d := p.contractSelectorSlot(scope, binder, elem, origin)
		if d != nil {
			return sig, d
		}
		got.rest = rest
		if got != sig.slots[j] {
			label := "result"
			if j > 0 {
				label = fmt.Sprintf("parameter %d", j)
			}
			d := parsedCallDiagnostic(origin, "CONTRACT_SELECTOR_MISMATCH", fmt.Sprintf("contract selector does not match the %s of %q", label, sig.name))
			return sig, &d
		}
	}
	return sig, nil
}

// Check each declaration once. Inherited operations retain their original
// overload family and binder, including through a renamed diamond.
func (p IndexedProgram) checkContractBodies(scope ScopeID, contracts []*localContract, files SourceFileTable) []Diagnostic {
	seen := make(map[*ast.ContractDeclaration]bool)
	var diagnostics []Diagnostic
	for _, c := range contracts {
		for _, entry := range c.members {
			if !seen[entry.body] {
				seen[entry.body] = true
				diagnostics = append(diagnostics, p.checkContractSelectors(scope, entry.body, entry.binder, files)...)
			}
		}
	}
	return diagnostics
}

func (p IndexedProgram) checkContractSelectors(scope ScopeID, body *ast.ContractDeclaration, binder string, files SourceFileTable) []Diagnostic {
	var diagnostics []Diagnostic
	var signatures []contractSignature
	families := make(map[string][]int)
	for _, node := range body.Members.Members {
		m, ok := node.(*ast.ContractFunction)
		if !ok || m == nil || m.LHS == nil || m.LHS.Name == nil || m.Type == nil || m.Type.ReturnType == nil {
			continue
		}
		sig, d := p.contractSignature(scope, m, binder, files)
		if d != nil {
			signatures = append(signatures, contractSignature{invalid: d})
			continue
		}
		families[sig.name] = append(families[sig.name], len(signatures))
		signatures = append(signatures, sig)
	}
	for i, sig := range signatures {
		if sig.invalid != nil {
			diagnostics = append(diagnostics, *sig.invalid)
			continue
		}
		need := 0
		duplicate := false
		for _, j := range families[sig.name] {
			if i == j {
				continue
			}
			other := signatures[j].slots
			common := 0
			for common < min(len(sig.slots), len(other)) && sig.slots[common] == other[common] {
				common++
			}
			if common == len(sig.slots) && common == len(other) {
				if i > j {
					diagnostics = append(diagnostics, parsedCallDiagnostic(sig.origin, "CONTRACT_MEMBER_DUPLICATE", fmt.Sprintf("duplicate signature for contract operation %q", sig.name)))
				}
				duplicate = true
				break
			}
			// As for ordinary overloads, a shorter signature can end at the first difference.
			need = max(need, min(common+1, len(sig.slots)))
		}
		if !duplicate && sig.written < need {
			code := "CONTRACT_SELECTORS_INSUFFICIENT"
			if sig.written == 0 {
				code = "CONTRACT_SELECTORS_REQUIRED"
			}
			diagnostics = append(diagnostics, parsedCallDiagnostic(sig.origin, code, fmt.Sprintf("contract operation %q requires at least %d leading selector(s)", sig.name, need)))
		}
	}
	return diagnostics
}
