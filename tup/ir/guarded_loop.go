package ir

import (
	"fmt"
	"maps"
	"slices"

	"github.com/rowland/tuppence/tup/ast"
)

func (g *guardedBodyChecker) arrayType(n *ast.ArrayFunctionCall) TypeID {
	if n.Initializer != nil {
		return 0
	} // Never treat a populated array as an empty reservation.
	name, ok := n.TypeArg.(*ast.TypeIdentifier)
	if !ok {
		return 0
	}
	elem, ok := g.p.ResolveTypeName(g.scope, name.Name)
	if !ok {
		return 0
	}
	if n.SizeArg != nil {
		size, ok := n.SizeArg.(ast.Expression)
		if !ok || !g.integer.Valid() || g.expression(size) != g.integer {
			return 0
		}
	}
	for _, t := range g.p.Types {
		if t.Kind == TypeArray && !t.FixedLength && t.Element == elem {
			return t.ID
		}
	}
	return g.newArray(Type{Kind: TypeArray, Element: elem, Origin: g.fn.Origin})
}

// An ordinal pattern consumes every position, including discarded ones.
// Install names only after the entire right-hand side has been checked.
func (g *guardedBodyChecker) bind(lhs *ast.OrdinalAssignmentLHS, values []CallArgument) *Diagnostic {
	if len(lhs.Identifiers) != len(values) {
		return g.fail(lhs.Identifiers[0], "binding arity does not match the value")
	}
	for i, id := range lhs.Identifiers {
		if id.Name == "_" {
			continue
		}
		if _, exists := g.names[id.Name]; exists {
			return g.fail(id, "expected a fresh local name")
		}
		g.names[id.Name] = values[i]
	}
	return nil
}

func (g *guardedBodyChecker) assignment(n *ast.Assignment) *Diagnostic {
	lhs, ok := n.Left.(*ast.OrdinalAssignmentLHS)
	if !ok || n.Mut || lhs.RestOperator != nil || len(lhs.Identifiers) == 0 {
		return g.fail(n, "expected an immutable ordinal binding")
	}
	if loop, ok := n.Right.(*ast.ForExpression); ok {
		types, d := g.carriedLoop(loop, lhs.Identifiers[0])
		if d != nil {
			return d
		}
		return g.bind(lhs, types)
	}
	values := g.values(n.Right, true)
	if values == nil {
		return g.fail(lhs.Identifiers[0], fmt.Sprintf("cannot type-check initializer of %q", lhs.Identifiers[0].Name))
	}
	return g.bind(lhs, values)
}

// Immutable bindings preserve templates per slot. Loop-carried values
// instead require a concrete type shared by the initial and next values.
func (g *guardedBodyChecker) values(expr ast.Expression, preserveTemplates bool) []CallArgument {
	value := func(e ast.Expression) CallArgument {
		if preserveTemplates {
			if a := g.operand(e); a.Valid() {
				return a
			}
		}
		return CallArgument{Type: g.expression(e)}
	}
	tuple, ok := expr.(*ast.TupleLiteral)
	if !ok {
		if a := value(expr); a.Valid() {
			return []CallArgument{a}
		}
		return nil
	}
	if tuple.Labeled || len(tuple.Members) < 2 {
		return nil
	}
	var values []CallArgument
	for _, member := range tuple.Members {
		if member == nil || member.Label != nil || member.NumericLabel != "" {
			return nil
		}
		a := value(member.Value)
		if !a.Valid() {
			return nil
		}
		values = append(values, a)
	}
	return values
}

// On the zero-iteration path the initializer is also the result. This slice
// excludes break/continue, so every normal step must reproduce that shape.
func (g *guardedBodyChecker) carriedLoop(loop *ast.ForExpression, at ast.Node) ([]CallArgument, *Diagnostic) {
	header, ok := loop.Header.(*ast.ForHeader)
	if !ok || header.Initializer == nil || header.Initializer.Assignment == nil || loop.Block == nil {
		return nil, g.fail(at, "expected a traditional loop with initializer")
	}
	init := header.Initializer.Assignment
	lhs, ok := init.Left.(*ast.OrdinalAssignmentLHS)
	if !ok || init.Mut || lhs.RestOperator != nil || len(lhs.Identifiers) == 0 {
		return nil, g.fail(at, "expected immutable loop bindings")
	}
	types := g.values(init.Right, false)
	if types == nil {
		return nil, g.fail(at, "cannot type-check loop initializer")
	}
	outer := g.names
	g.names = maps.Clone(outer)
	defer func() { g.names = outer }()
	if d := g.bind(lhs, types); d != nil {
		return nil, d
	}
	if !g.boolean.Valid() || g.expression(header.Condition) != g.boolean {
		return nil, g.fail(at, "expected a checked Bool loop condition")
	}
	var next []CallArgument
	if header.StepExpr != nil {
		if loop.Block.Expression != nil {
			return nil, g.fail(at, "loop has both header and body steps")
		}
		// The header step is outside the body-local scope.
		next = g.values(header.StepExpr.Expression, false)
	}
	if d := g.statements(loop.Block.Statements); d != nil {
		return nil, d
	}
	if header.StepExpr == nil {
		next = g.values(loop.Block.Expression, false)
	}
	// As in loopShift, a provider may return a separate array type ID.
	// Keep its exact result on the call and the initializer ID on the slot.
	if !slices.EqualFunc(types, next, func(initial, step CallArgument) bool {
		return initial.Type == step.Type || g.p.sameArrayShape(initial.Type, step.Type)
	}) {
		return nil, g.fail(at, "loop step must match initializer arity and types")
	}
	return types, nil
}
