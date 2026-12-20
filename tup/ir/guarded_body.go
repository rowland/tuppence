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
	names                        map[string]CallArgument
	binder                       string
	infer                        bool
	uncovered                    *Diagnostic
	calls                        []OpenCall
	newArray                     func(Type) TypeID
}

func (p *IndexedProgram) checkGuardedBody(c *pendingFunction, newArray func(Type) TypeID) *Diagnostic {
	scope := c.declaration.Scope
	g := guardedBodyChecker{newArray: newArray, p: p, fn: c.function, scope: scope, term: c.guardedTerm}
	g.boolean, _ = p.ResolveTypeName(scope, "Bool")
	g.integer, _ = p.ResolveTypeName(scope, "Int")
	g.text, _ = p.ResolveTypeName(scope, "String")
	if d := g.check(c.parsed); d != nil {
		return d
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
				for _, edge := range g.calls {
					p.Functions[i].openSyntax = append(p.Functions[i].openSyntax, edge.syntax())
				}
				break
			}
		}
	}
	return nil
}

func (g *guardedBodyChecker) check(parsed *ast.FunctionDeclaration) *Diagnostic {
	g.names = map[string]CallArgument{}
	binder, _ := g.p.Types.Find(g.term)
	if binder.Kind == TypeGenericParameter && binder.Declaration == g.fn.Declaration {
		g.binder = binder.Name
	}
	for _, param := range g.fn.Parameters {
		if param.Name != "" {
			g.names[param.Name] = CallArgument{Type: param.Type}
		}
	}
	body := parsed.Body.Body
	if d := g.statements(body.Statements); d != nil {
		return d
	}
	result := body.Expression
	if ret, ok := result.(*ast.ReturnExpression); ok {
		result = ret.Expression
	}
	if g.expression(result) != g.fn.Result {
		return g.fail(parsed, "cannot verify the final expression against the declared result")
	}
	return nil
}

func (g *guardedBodyChecker) fail(node ast.Node, message string) *Diagnostic {
	if g.uncovered != nil {
		return g.uncovered
	}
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

// An immutable name retains the original operand until a use needs a type.
// Never fall through to module lookup for a shadowing parameter or local.
func (g *guardedBodyChecker) operand(e ast.Expression) CallArgument {
	if signedInteger(e) {
		arg, ok := g.p.operationInteger(g.scope, g.fn.Origin, e)
		if ok && g.fn.Origin.Primary.contains(arg.IntegerLiteral.Origin.Primary) {
			return arg
		}
		return CallArgument{}
	}
	return g.names[parsedBareName(e)]
}

func (g *guardedBodyChecker) expression(e ast.Expression) TypeID {
	if arg := g.operand(e); arg.IntegerLiteral != nil {
		if g.integer.Valid() {
			g.p.ensureStorageConstructor(g.integer)
			if _, _, ok := g.p.literalConstructor(g.scope, g.integer, arg); ok {
				return g.integer
			}
		}
		return 0
	} else if arg.Type.Valid() {
		return arg.Type
	}
	if g.infer {
		switch e.(type) {
		case *ast.FunctionCall, *ast.AddSubExpression, *ast.MulDivExpression:
		default:
			return 0
		}
	}
	switch n := e.(type) {
	case *ast.TypeConstructorCall:
		return g.construct(n)
	case *ast.FunctionCall:
		if g.binder != "" && parsedConstructorBinder(n.Function) == g.binder {
			return g.binderConstructor(n)
		}
		if g.infer {
			return 0
		}
		if q, name, ok := parsedCallExpressionHead(n.Function); ok && q != "" && name == "new" {
			return g.construct(n)
		}
		return g.helperCall(n)
	case *ast.IfExpression:
		return g.conditional(n)

	case *ast.StringLiteral:
		if _, _, ok := fieldDefaultLiteral(n); ok && g.p.IntrinsicStorage(g.text) == StorageBytes {
			return g.text
		}
	case *ast.ArrayFunctionCall:
		return g.arrayType(n)
	case *ast.MulDivExpression:
		if name := shiftName(n.Operator); name != "" {
			if g.infer || g.names[name].Valid() {
				return 0
			}
			edge := OpenCall{Name: name, shiftOperator: true, TypeArgument: g.term, Origin: parsedFunctionOriginNode(n, g.p.SourceFiles), Arguments: []TypeID{g.expression(n.Left), g.expression(n.Right)}}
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
			return g.binary(n, op, n.Left, n.Right)
		}
	case *ast.AddSubExpression:
		op, ok := lowerParsedAddSub(n, g.p.SourceFiles)
		if ok {
			return g.binary(n, op.Name, n.Left, n.Right)
		}
	case *ast.RelationalComparison:
		op := map[ast.RelOp]string{ast.OpEq: "eq?", ast.OpNeq: "eq?", ast.OpLt: "lt?", ast.OpGt: "gt?", ast.OpLte: "lte?", ast.OpGte: "gte?"}[n.Operator]
		if op != "" && g.binary(n, op, n.Left, n.Right) == g.boolean {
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
		return 0
	}
	return 0
}

func (g *guardedBodyChecker) binary(node ast.Node, name string, left, right ast.Expression) TypeID {
	a, b := g.expression(left), g.expression(right)
	if !a.Valid() || !b.Valid() || g.names[name].Valid() {
		return 0
	}
	if g.infer {
		origin := parsedFunctionOriginNode(node, g.p.SourceFiles)
		if a != g.term || b != g.term || !origin.Valid() || !g.fn.Origin.Primary.contains(origin.Primary) {
			return 0
		}
		return g.require(OperationRequirement{Name: name, Parameters: []TypeID{a, b}, Result: g.term, Effect: EffectPure, Origin: origin})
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
