package ir

import (
	"fmt"

	"github.com/rowland/tuppence/tup/ast"
)

// Locals are visible only after their initializer. These are compile-time
// type facts, not runtime slots or copies of the values they name.
type guardedBodyChecker struct {
	p                            *IndexedProgram
	fn                           Function
	scope                        ScopeID
	term, boolean, integer, text TypeID
	names                        map[string]TypeID
	calls                        []OpenCall
}

func (p *IndexedProgram) checkGuardedBody(c *pendingFunction) *Diagnostic {
	scope := c.declaration.Scope
	g := guardedBodyChecker{p: p, fn: c.function, scope: scope, term: c.guardedTerm, names: map[string]TypeID{}}
	g.boolean, _ = p.ResolveTypeName(scope, "Bool")
	g.integer, _ = p.ResolveTypeName(scope, "Int")
	g.text, _ = p.ResolveTypeName(scope, "String")
	for _, param := range g.fn.Parameters {
		if param.Name != "" {
			g.names[param.Name] = param.Type
		}
	}
	fail := func(node ast.Node, message string) *Diagnostic {
		origin := parsedFunctionOriginNode(node, p.SourceFiles)
		if !origin.Valid() || !g.fn.Origin.Primary.contains(origin.Primary) {
			origin = g.fn.Origin
		}
		return &Diagnostic{Severity: SeverityError, Code: "GENERIC_CONTRACT_BODY_UNSUPPORTED", Message: message, Origin: origin}
	}
	body := c.parsed.Body.Body
	for _, stmt := range body.Statements {
		switch n := stmt.(type) {
		case *ast.Assignment:
			lhs, ok := n.Left.(*ast.OrdinalAssignmentLHS)
			if ok && len(lhs.Identifiers) > 1 {
				return fail(lhs.Identifiers[0], "cannot yet type-check a destructuring binding")
			}
			if !ok || n.Mut || lhs.RestOperator != nil || len(lhs.Identifiers) != 1 {
				return fail(n, "expected a single immutable local binding")
			}
			id := lhs.Identifiers[0]
			if id.Name == "_" || g.names[id.Name].Valid() {
				return fail(id, "expected a fresh local name")
			}
			typ := g.expression(n.Right)
			if !typ.Valid() {
				return fail(id, fmt.Sprintf("cannot type-check initializer of %q", id.Name))
			}
			g.names[id.Name] = typ
		case *ast.IfExpression:
			if n.HasElse || len(n.Conditions) != 1 || len(n.Blocks) != 1 {
				return fail(n, "expected an early-return guard")
			}
			cond, ok := n.Conditions[0].(ast.Expression)
			if !ok || !g.boolean.Valid() || g.expression(cond) != g.boolean {
				return fail(n, "expected a checked Bool guard")
			}
			b := n.Blocks[0].Body
			if b == nil || len(b.Statements) != 0 {
				return fail(n, "expected a direct guard return")
			}
			ret, ok := b.Expression.(*ast.ReturnExpression)
			if !ok || g.expression(ret.Expression) != g.fn.Result {
				return fail(n, "guard must return the declared result type")
			}
		default:
			return fail(n, "expected a local binding or early-return guard")
		}
	}
	result := body.Expression
	if ret, ok := result.(*ast.ReturnExpression); ok {
		result = ret.Expression
	}
	if g.expression(result) != g.fn.Result {
		return fail(c.parsed, "cannot verify the final expression against the declared result")
	}
	if len(g.calls) > 0 {
		for i := range p.Functions {
			if p.Functions[i].ID == g.fn.ID {
				p.Functions[i].OpenCalls = g.calls
				break
			}
		}
	}
	return nil
}

func (g *guardedBodyChecker) expression(e ast.Expression) TypeID {
	switch n := e.(type) {
	case *ast.FunctionCall:
		return g.helperCall(n)
	case *ast.IfExpression:
		return g.conditional(n)
	case *ast.IntegerLiteral:
		arg, _, ok := fieldDefaultLiteral(n)
		if ok && g.integer.Valid() {
			g.p.ensureStorageConstructor(g.integer)
			if _, _, ok := g.p.literalConstructor(g.scope, g.integer, arg); ok {
				return g.integer
			}
		}
	case *ast.StringLiteral:
		if _, _, ok := fieldDefaultLiteral(n); ok && g.p.IntrinsicStorage(g.text) == StorageBytes {
			return g.text
		}
	case *ast.AddSubExpression:
		op, ok := lowerParsedAddSub(n, g.p.SourceFiles)
		if ok {
			return g.binary(op.Name, n.Left, n.Right)
		}
	case *ast.RelationalComparison:
		op := map[ast.RelOp]string{ast.OpEq: "eq?", ast.OpLt: "lt?", ast.OpGt: "gt?", ast.OpLte: "lte?", ast.OpGte: "gte?"}[n.Operator]
		if op != "" && g.binary(op, n.Left, n.Right) == g.boolean {
			return g.boolean
		}
	case *ast.LogicalOrExpression:
		if len(n.Operands) < 2 {
			return 0
		}
		for _, operand := range n.Operands {
			if g.expression(operand) != g.boolean {
				return 0
			}
		}
		return g.boolean
	default:
		return g.names[parsedBareName(e)]
	}
	return 0
}

func (g *guardedBodyChecker) binary(name string, left, right ast.Expression) TypeID {
	a, b := g.expression(left), g.expression(right)
	if !a.Valid() || !b.Valid() || g.names[name].Valid() {
		return 0
	}
	if a == g.term || b == g.term {
		var result TypeID
		for _, op := range g.fn.Requirements {
			if !op.Fallible && op.Name == name && op.Effect == EffectPure && len(op.Parameters) == 2 && op.Parameters[0] == a && op.Parameters[1] == b {
				if result.Valid() {
					return 0
				}
				result = op.Result
			}
		}
		return result
	}
	call := CallExpr{Scope: g.scope, Origin: g.fn.Origin, Name: name, Arguments: []CallArgument{{Type: a}, {Type: b}}}
	ids := g.p.FindCallCandidates(call)
	if len(ids) != 1 {
		return 0
	}
	fn, ok := g.p.Functions.Find(ids[0])
	if !ok || fn.Generic || fn.Effect != EffectPure {
		return 0
	}
	return fn.Result
}
