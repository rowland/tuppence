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
		if root := checker.expression(c.integerSwitch); root != nil {
			checker.publish(root)
			return nil
		}
	}
	return &Diagnostic{Severity: SeverityError, Code: "GENERIC_CONTRACT_BODY_UNSUPPORTED", Message: "expected an exhaustive Int switch with checked integer operands and results", Origin: c.function.Origin}
}

// Checking also accepts calls to shadowing functions and operations requiring
// adaptations. Never lower those as builtins or exact calls. Publish on the
// installed signature, not the pending copy, only after validating the tree.
func (c integerSwitchChecker) publish(root *switchOperand) {
	truth, ok := c.p.PlanTruthTest(c.boolean)
	if !ok {
		return
	}
	f := c.f
	f.integerSwitch = &checkedIntegerSwitch{f.ID, c.scope, c.integer, c.boolean, truth, root}
	if c.p.integerSwitchBody(f) == nil {
		return
	}
	for i := range c.p.Functions {
		if c.p.Functions[i].ID == f.ID {
			c.p.Functions[i].integerSwitch = f.integerSwitch
			return
		}
	}
}

func (c integerSwitchChecker) operation(name string, result TypeID) FunctionID {
	if !result.Valid() || namedParameterIndex(c.f.Parameters, name) >= 0 {
		return 0
	}
	arg := CallArgument{Type: c.integer}
	return c.pureCall(name, result, arg, arg)
}

func (c integerSwitchChecker) pureCall(name string, result TypeID, args ...CallArgument) FunctionID {
	call := CallExpr{Scope: c.scope, Name: name, Origin: c.f.Origin, Arguments: args}
	ids := c.p.FindCallCandidates(call)
	if len(ids) != 1 {
		return 0
	}
	f, ok := c.p.Functions.Find(ids[0])
	if ok && !f.Generic && f.Effect == EffectPure && f.Result == result {
		return f.ID
	}
	return 0
}

func (c integerSwitchChecker) block(b *ast.FunctionBlock) *switchOperand {
	if b == nil || b.Parameters != nil || b.Body == nil || len(b.Body.Statements) != 0 {
		return nil
	}
	return c.expression(b.Body.Expression)
}

func (c integerSwitchChecker) expression(expr ast.Expression) *switchOperand {
	e := &switchOperand{at: parsedFunctionOriginNode(expr, c.p.SourceFiles).Primary}
	switch n := expr.(type) {
	case *ast.SwitchExpression:
		if n == nil || n.ElseBlock == nil || len(n.Cases) == 0 {
			return nil
		}

		e.op = "eq?"
		e.target = c.operation(e.op, c.boolean)
		subject := c.expression(n.Expression)
		if subject == nil || !e.target.Valid() {
			return nil
		}
		e.inputs = append(e.inputs, subject)
		for _, item := range n.Cases {
			if item == nil {
				return nil
			}
			constant, ok := item.Condition.(*ast.Constant)
			if !ok || constant == nil {
				return nil
			}
			key, ok := constant.Value.(*ast.IntegerLiteral)
			if !ok || key == nil {
				return nil
			}
			k, v := c.expression(key), c.block(item.Body)
			if k == nil || v == nil {
				return nil
			}
			e.inputs = append(e.inputs, k, v)
		}
		fallback := c.block(n.ElseBlock)
		if fallback == nil {
			return nil
		}
		e.inputs = append(e.inputs, fallback)
	case *ast.IntegerLiteral:
		arg, _, ok := fieldDefaultLiteral(n)
		if !ok {
			return nil
		}
		e.target, _, ok = c.p.literalConstructor(c.scope, c.integer, arg)
		if !ok {
			return nil
		}
		// Preserve the checked spelling, radix, magnitude and literal span.
		exact, _ := c.p.parsedCallArgumentFromExpression(c.scope, c.f.Origin, n, c.f.ID)
		e.literal = &exact
	case *ast.MulDivExpression:
		if n.Operator != ast.OpMul {
			return nil
		}
		return c.binary(e, "mul", n.Left, n.Right)
	case *ast.AddSubExpression:
		op := map[ast.AddSubOp]string{ast.OpAdd: "add", ast.OpSub: "sub"}[n.Operator]
		return c.binary(e, op, n.Left, n.Right)
	case *ast.FunctionCall:
		if !c.sizeof(n, e) {
			return nil
		}
	default:
		e.name = parsedBareName(expr)
		e.slot = namedParameterIndex(c.f.Parameters, e.name) + 1
		if e.slot == 0 || c.f.Parameters[e.slot-1].Type != c.integer {
			return nil
		}
	}
	return e
}

func (c integerSwitchChecker) binary(e *switchOperand, op string, left, right ast.Expression) *switchOperand {
	if op == "" {
		return nil
	}
	e.op = op
	e.target = c.operation(op, c.integer)
	e.inputs = []*switchOperand{c.expression(left), c.expression(right)}
	if !e.target.Valid() || e.inputs[0] == nil || e.inputs[1] == nil {
		return nil
	}
	return e
}

func (c integerSwitchChecker) sizeof(call *ast.FunctionCall, e *switchOperand) bool {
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
	e.op, e.name, e.slot = "sizeof", name, index+1
	if c.sizeofShadowed() {
		e.target = c.pureCall("sizeof", c.integer, CallArgument{Type: c.f.Parameters[index].Type})
		return e.target.Valid()
	}
	return true
}

func (c integerSwitchChecker) sizeofShadowed() bool {
	// A lexical binding takes precedence even if its signature is incompatible.
	id := c.scope
	for range c.p.Scopes {
		scope, ok := c.p.Scopes.Find(id)
		if !ok {
			return true
		}
		if count, _, _ := c.p.lexicalNameBindings(scope, "sizeof"); count != 0 {
			return true
		}
		id = scope.Parent
		if !id.Valid() {
			return false
		}
	}
	return true
}
