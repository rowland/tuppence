package ir

import "github.com/rowland/tuppence/tup/ast"

// Check a pure, expression-only switch with integer subjects, constant cases
// and an explicit fallback. No layout is computed until specialization.
type integerSwitchChecker struct {
	p                *IndexedProgram
	f                Function
	scope            ScopeID
	integer, boolean TypeID
}

func (p *IndexedProgram) checkIntegerSwitch(c *pendingFunction) *Diagnostic {
	scope := c.declaration.Scope
	integer, _ := p.ResolveTypeName(scope, "Int")
	boolean, _ := p.ResolveTypeName(scope, "Bool")
	checker := integerSwitchChecker{p, c.function, scope, integer, boolean}
	if integer.Valid() && c.function.Result == integer {
		p.ensureStorageConstructor(integer)
		if checker.expression(c.integerSwitch) {
			return nil
		}
	}
	return &Diagnostic{Severity: SeverityError, Code: "GENERIC_CONTRACT_BODY_UNSUPPORTED", Message: "expected an exhaustive Int switch with checked integer operands and results", Origin: c.function.Origin}
}

func (c integerSwitchChecker) operation(name string, result TypeID) bool {
	if !result.Valid() || namedParameterIndex(c.f.Parameters, name) >= 0 {
		return false
	}
	arg := CallArgument{Type: c.integer}
	return c.pureCall(name, result, arg, arg)
}

func (c integerSwitchChecker) pureCall(name string, result TypeID, args ...CallArgument) bool {
	call := CallExpr{Scope: c.scope, Name: name, Origin: c.f.Origin, Arguments: args}
	ids := c.p.FindCallCandidates(call)
	if len(ids) != 1 {
		return false
	}
	f, ok := c.p.Functions.Find(ids[0])
	return ok && !f.Generic && f.Effect == EffectPure && f.Result == result
}

func (c integerSwitchChecker) block(b *ast.BlockBody) bool {
	return b != nil && len(b.Statements) == 0 && c.expression(b.Expression)
}

func (c integerSwitchChecker) expression(expr ast.Expression) bool {
	switch n := expr.(type) {
	case *ast.SwitchExpression:
		if n.ElseBlock == nil || n.ElseBlock.Parameters != nil || len(n.Cases) == 0 || !c.expression(n.Expression) || !c.operation("eq?", c.boolean) {
			return false
		}
		for _, item := range n.Cases {
			if item == nil || item.Body == nil || item.Body.Parameters != nil {
				return false
			}
			constant, ok := item.Condition.(*ast.Constant)
			if !ok {
				return false
			}
			key, ok := constant.Value.(*ast.IntegerLiteral)
			if !ok || !c.expression(key) || !c.block(item.Body.Body) {
				return false
			}
		}
		return c.block(n.ElseBlock.Body)
	case *ast.IntegerLiteral:
		arg, _, ok := fieldDefaultLiteral(n)
		if !ok {
			return false
		}
		_, _, ok = c.p.literalConstructor(c.scope, c.integer, arg)
		return ok
	case *ast.MulDivExpression:
		return n.Operator == ast.OpMul && c.expression(n.Left) && c.expression(n.Right) && c.operation("mul", c.integer)
	case *ast.AddSubExpression:
		op := map[ast.AddSubOp]string{ast.OpAdd: "add", ast.OpSub: "sub"}[n.Operator]
		return op != "" && c.expression(n.Left) && c.expression(n.Right) && c.operation(op, c.integer)
	case *ast.FunctionCall:
		return c.sizeof(n)
	}
	name := parsedBareName(expr)
	i := namedParameterIndex(c.f.Parameters, name)
	return name != "" && i >= 0 && c.f.Parameters[i].Type == c.integer
}

func (c integerSwitchChecker) sizeof(call *ast.FunctionCall) bool {
	args := call.Arguments
	if parsedBareName(call.Function) != "sizeof" || call.ParameterTypes != nil || call.FunctionBlock != nil || args == nil || args.PartialApplication || args.LabeledArgs != nil || args.Args == nil || len(args.Args.Args) != 1 {
		return false
	}
	arg := args.Args.Args[0]
	if arg == nil || arg.Spread {
		return false
	}
	name := parsedBareName(arg.Expr)
	index := namedParameterIndex(c.f.Parameters, name)
	if name == "" || index < 0 || namedParameterIndex(c.f.Parameters, "sizeof") >= 0 {
		return false
	}
	// A lexical binding takes precedence even if its signature is incompatible.
	for scope, ok := c.p.Scopes.Find(c.scope); ok; scope, ok = c.p.Scopes.Find(scope.Parent) {
		if count, _, _ := c.p.lexicalNameBindings(scope, "sizeof"); count != 0 {
			return c.pureCall("sizeof", c.integer, CallArgument{Type: c.f.Parameters[index].Type})
		}
	}
	return true
}
