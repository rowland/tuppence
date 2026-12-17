package ir

import (
	"github.com/rowland/tuppence/tup/ast"
	"slices"
)

// The signature determines arity. Destructuring a sole tuple argument
// does not change that arity or hide ignored members from it.
func (p IndexedProgram) inputMembers(sig *CallableSignature) []FunctionParameter {
	if len(sig.Parameters) != 1 {
		return sig.Parameters
	}
	t, ok := p.Types.Find(sig.Parameters[0].Type)
	if !ok || t.Kind != TypeTuple {
		return nil
	}
	fields := make([]FunctionParameter, len(t.Elements))
	for i, id := range t.Elements {
		fields[i].Type = id
		if i < len(t.ElementNames) {
			fields[i].Name = t.ElementNames[i]
		}
	}
	return fields
}

func (p IndexedProgram) bindInputs(e *ScalarSpecialization, sig *CallableSignature, block *ast.FunctionBlock) bool {
	e.Parameters = make([]string, len(sig.Parameters))
	if block.Parameters == nil {
		return true
	}
	fields := p.inputMembers(sig)
	switch lhs := block.Parameters.Parameters.(type) {
	case *ast.OrdinalAssignmentLHS:
		if lhs.RestOperator != nil {
			return false
		}
		slots := e.Parameters
		if len(lhs.Identifiers) != len(slots) {
			if len(slots) != 1 || len(lhs.Identifiers) != len(fields) {
				return false
			}
			e.Fields = make([]string, len(fields))
			slots = e.Fields
		}
		for i, id := range lhs.Identifiers {
			if id == nil || id.Name == "" || id.Name != "_" && slices.Contains(slots, id.Name) {
				return false
			}
			slots[i] = id.Name
		}
	case *ast.LabeledAssignmentLHS:
		slots := e.Parameters
		if len(slots) == 1 {
			e.Fields = make([]string, len(fields))
			slots = e.Fields
		}
		for _, rename := range lhs.Renames {
			r, ok := rename.(*ast.RenameIdentifier)
			if !ok || r.Identifier == nil {
				return false
			}
			name := r.Identifier.Name
			source := name
			if r.Original != nil {
				source = r.Original.Name
			}
			i := namedParameterIndex(fields, source)
			if i < 0 || slots[i] != "" || slices.Contains(slots, name) {
				return false
			}
			slots[i] = name
		}
	default:
		return false
	}
	return true
}

func (g scalarChecker) inputAlias(name string) bool {
	if name == "" || name == "_" || len(g.inputs) != 1 {
		return false
	}
	if slot, ok := g.locals[name]; ok {
		return slot.input
	}
	return name == g.inputs[0].Name
}

func (g scalarChecker) inputMember(n *ast.MemberAccess) (int, bool) {
	if _, it := n.Object.(*ast.ItExpression); it {
		if g.branch.Valid() {
			return 0, false
		}
	} else if !g.inputAlias(parsedBareName(n.Object)) {
		return 0, false
	}
	i := namedParameterIndex(g.members, parsedBareName(n.Member))
	if ordinal, ok := n.Member.(*ast.IntegerLiteral); ok {
		var valid bool
		i, valid = ordinalFromIntegerLiteral(ordinal)
		if !valid {
			return 0, false
		}
	}
	return i, i >= 0 && i < len(g.members)
}
