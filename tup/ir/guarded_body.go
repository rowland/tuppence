package ir

import (
	"slices"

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
	newArray                     func(Type) TypeID
}

func (p *IndexedProgram) checkGuardedBody(c *pendingFunction, newArray func(Type) TypeID) *Diagnostic {
	scope := c.declaration.Scope
	g := guardedBodyChecker{newArray: newArray, p: p, fn: c.function, scope: scope, term: c.guardedTerm, names: map[string]TypeID{}}
	g.boolean, _ = p.ResolveTypeName(scope, "Bool")
	g.integer, _ = p.ResolveTypeName(scope, "Int")
	g.text, _ = p.ResolveTypeName(scope, "String")
	for _, param := range g.fn.Parameters {
		if param.Name != "" {
			g.names[param.Name] = param.Type
		}
	}
	body := c.parsed.Body.Body
	if d := g.statements(body.Statements); d != nil {
		return d
	}
	result := body.Expression
	if ret, ok := result.(*ast.ReturnExpression); ok {
		result = ret.Expression
	}
	if g.expression(result) != g.fn.Result {
		return g.fail(c.parsed, "cannot verify the final expression against the declared result")
	}
	if len(g.calls) > 0 {
		for i := range p.Functions {
			if p.Functions[i].ID == g.fn.ID {
				// Keep receiver lookup local to this function, not its shared contract.
				reqs := slices.Clone(g.fn.Requirements)
				for _, edge := range g.calls {
					if !edge.UFCS || edge.Callee.Valid() {
						continue
					}
					for j, op := range reqs {
						if edge.matchesOperation(op) {
							reqs[j].UFCS = true
						}
					}
				}
				p.Functions[i].Requirements = reqs
				p.Functions[i].OpenCalls = g.calls
				break
			}
		}
	}
	return nil
}

func (g *guardedBodyChecker) fail(node ast.Node, message string) *Diagnostic {
	origin := parsedFunctionOriginNode(node, g.p.SourceFiles)
	if !origin.Valid() || !g.fn.Origin.Primary.contains(origin.Primary) {
		origin = g.fn.Origin
	}
	return &Diagnostic{Severity: SeverityError, Code: "GENERIC_CONTRACT_BODY_UNSUPPORTED", Message: message, Origin: origin}
}

func (g *guardedBodyChecker) statements(statements []ast.Statement) *Diagnostic {
	for _, stmt := range statements {
		switch n := stmt.(type) {
		case *ast.Assignment:
			if d := g.assignment(n); d != nil {
				return d
			}
		case *ast.IfExpression:
			if n.HasElse || len(n.Conditions) != 1 || len(n.Blocks) != 1 {
				return g.fail(n, "expected an early-return guard")
			}
			cond, ok := n.Conditions[0].(ast.Expression)
			if !ok || !g.boolean.Valid() || g.expression(cond) != g.boolean {
				return g.fail(n, "expected a checked Bool guard")
			}
			b := n.Blocks[0].Body
			if b == nil || len(b.Statements) != 0 {
				return g.fail(n, "expected a direct guard return")
			}
			ret, ok := b.Expression.(*ast.ReturnExpression)
			if !ok || g.expression(ret.Expression) != g.fn.Result {
				return g.fail(n, "guard must return the declared result type")
			}
		default:
			return g.fail(n, "expected a local binding or early-return guard")
		}
	}
	return nil
}

func (g *guardedBodyChecker) expression(e ast.Expression) TypeID {
	switch n := e.(type) {
	case *ast.TypeConstructorCall:
		return g.construct(n)
	case *ast.FunctionCall:
		if q, name, ok := parsedCallExpressionHead(n.Function); ok && q != "" && name == "new" {
			return g.construct(n)
		}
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
	case *ast.ArrayFunctionCall:
		return g.arrayType(n)
	case *ast.MulDivExpression:
		if n.Operator == ast.OpShiftLeft || n.Operator == ast.OpShiftRight {
			name := "shl"
			if n.Operator == ast.OpShiftRight {
				name = "shr"
			}
			if g.names[name].Valid() {
				return 0
			}
			edge := OpenCall{Name: name, TypeArgument: g.term, Origin: parsedFunctionOriginNode(n, g.p.SourceFiles), Arguments: []TypeID{g.expression(n.Left), g.expression(n.Right)}}
			if !edge.Origin.Valid() {
				return 0
			}
			edge.Callee, edge.Result = g.resolveOpenCall(edge)
			if edge.Result.Valid() {
				g.calls = append(g.calls, edge)
			}
			return edge.Result
		}
		op := map[ast.MulDivOp]string{ast.OpMul: "mul", ast.OpDiv: "div", ast.OpMod: "mod"}[n.Operator]
		if op != "" {
			return g.binary(op, n.Left, n.Right)
		}
	case *ast.AddSubExpression:
		op, ok := lowerParsedAddSub(n, g.p.SourceFiles)
		if ok {
			return g.binary(op.Name, n.Left, n.Right)
		}
	case *ast.RelationalComparison:
		op := map[ast.RelOp]string{ast.OpEq: "eq?", ast.OpNeq: "eq?", ast.OpLt: "lt?", ast.OpGt: "gt?", ast.OpLte: "lte?", ast.OpGte: "gte?"}[n.Operator]
		if op != "" && g.binary(op, n.Left, n.Right) == g.boolean {
			return g.boolean
		}
	case *ast.LogicalOrExpression:
		if len(n.Operands) == 2 {
			if index, ok := n.Operands[0].(*ast.IndexedAccess); ok {
				return g.indexFallback(index, n.Operands[1])
			}
		}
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
