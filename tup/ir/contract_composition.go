package ir

import (
	"fmt"

	"github.com/rowland/tuppence/tup/ast"
)

// Contracts live only in the source namespace. Keep the declaring binder and
// original member together: a renamed alias must not capture the outer name.
type contractMember struct {
	node   ast.ContractMemberNode
	binder string
	body   *ast.ContractDeclaration
}
type localContract struct {
	*ast.TypeDeclaration
	members []contractMember
}
type contractIndex map[string][]*localContract

func contractParts(rhs ast.TypeDeclarationRHS) []ast.Node {
	if union, ok := rhs.(*ast.UnionType); ok {
		var parts []ast.Node
		for _, m := range union.Members {
			parts = append(parts, m)
		}
		return parts
	}
	return []ast.Node{rhs}
}

// Classify from explicit contract roots, following reverse edges. In particular
// an ordinary union or application of a parameterized value type is not a bound.
func contractNames(decls []*ast.TypeDeclaration) map[string]bool {
	reverse := map[string][]string{}
	names := map[string]bool{}
	var queue []string
	for _, d := range decls {
		if d == nil || d.LHS == nil || d.LHS.Name == nil {
			continue
		}
		name := d.LHS.Name.Name
		for _, part := range contractParts(d.RHS) {
			switch v := part.(type) {
			case *ast.ContractDeclaration:
				queue = append(queue, name)
			case *ast.GenericType:
				if v.BaseType != nil && v.BaseType.TypeIdentifier != nil && len(v.BaseType.Identifiers) == 0 {
					target := v.BaseType.TypeIdentifier.Name
					reverse[target] = append(reverse[target], name)
				}
			case *ast.TypeReference:
				if v.TypeIdentifier != nil && len(v.Identifiers) == 0 {
					target := v.TypeIdentifier.Name
					reverse[target] = append(reverse[target], name)
				}
			}
		}
	}
	for len(queue) > 0 {
		name := queue[0]
		queue = queue[1:]
		if names[name] {
			continue
		}
		names[name] = true
		queue = append(queue, reverse[name]...)
	}
	return names
}

// ModuleContractNames identifies compile-time declarations, including aliases
// and composed contracts, in a checked module. They need no runtime initializer.
func ModuleContractNames(module *ast.Module) map[string]bool {
	decls, _ := moduleTypeDeclarations(module)
	return contractNames(decls)
}

func contractBinder(d *ast.TypeDeclaration) string {
	params := d.LHS.TypeParameters
	if params != nil && len(params.Parameters) == 1 && params.Parameters[0] != nil && params.Parameters[0].Identifier != nil {
		return params.Parameters[0].Identifier.Name
	}
	return ""
}

func resolveModuleContracts(module *ast.Module, files SourceFileTable) (contractIndex, []*localContract, []Diagnostic) {
	decls, _ := moduleTypeDeclarations(module)
	names := contractNames(decls)
	index := contractIndex{}
	var ordered []*localContract
	for _, d := range decls {
		if d == nil || d.LHS == nil || d.LHS.Name == nil || !names[d.LHS.Name.Name] {
			continue
		}
		c := &localContract{TypeDeclaration: d}
		name := d.LHS.Name.Name
		index[name] = append(index[name], c)
		ordered = append(ordered, c)
	}
	var diagnostics []Diagnostic
	report := func(node ast.Node, code, msg string) {
		diagnostics = append(diagnostics, parsedCallDiagnostic(parsedFunctionOriginNode(node, files), code, msg))
	}
	for _, c := range ordered {
		name := c.LHS.Name.Name
		if index[name][0] != c {
			report(c.LHS.Name, "CONTRACT_DUPLICATE", fmt.Sprintf("multiple declarations for contract %s", name))
		}
	}
	if len(diagnostics) > 0 {
		return index, nil, diagnostics
	}
	// Each node is expanded once. Preserve first appearance across a diamond;
	// structural duplicates are coalesced after binding concrete type identities.
	active, done := map[*localContract]bool{}, map[*localContract]bool{}
	var visit func(*localContract) bool
	visit = func(c *localContract) bool {
		if done[c] {
			return c.members != nil
		}
		active[c] = true
		defer func() { delete(active, c); done[c] = true }()
		binder := contractBinder(c.TypeDeclaration)
		var members []contractMember
		seen := map[ast.ContractMemberNode]bool{}
		add := func(member contractMember) {
			if !seen[member.node] {
				members = append(members, member)
				seen[member.node] = true
			}
		}
		for _, part := range contractParts(c.RHS) {
			var ref *ast.TypeReference
			var args *ast.TypeArgumentList
			switch v := part.(type) {
			case *ast.ContractDeclaration:
				if v.Members != nil {
					for _, member := range v.Members.Members {
						add(contractMember{member, binder, v})
					}
				}
				continue
			case *ast.GenericType:
				ref, args = v.BaseType, v.TypeArgs
			case *ast.TypeReference:
				ref = v
			}
			if ref == nil || ref.TypeIdentifier == nil || len(ref.Identifiers) != 0 || len(index[ref.TypeIdentifier.Name]) != 1 {
				report(part, "CONTRACT_TARGET", fmt.Sprintf("expected one local contract in %s", c.LHS.Name.Name))
				return false
			}
			target := index[ref.TypeIdentifier.Name][0]
			if target.LHS.TypeParameters != nil || args != nil || c.LHS.TypeParameters != nil {
				if binder == "" || contractBinder(target.TypeDeclaration) == "" || args == nil || len(args.Arguments) != 1 || args.Arguments[0] == nil || parsedBareName(args.Arguments[0].Type) != binder {
					report(ref, "CONTRACT_ARGUMENT", fmt.Sprintf("expected %s applied to the enclosing contract binder", ref.TypeIdentifier.Name))
					return false
				}
			}
			if active[target] {
				report(ref, "CONTRACT_CYCLE", fmt.Sprintf("cyclic contract reference to %s", ref.TypeIdentifier.Name))
				return false
			}
			if !visit(target) {
				return false
			}
			for _, member := range target.members {
				add(member)
			}
		}
		c.members = members
		return true
	}
	for _, c := range ordered {
		visit(c)
	}
	return index, ordered, diagnostics
}
