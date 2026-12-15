package ir

import "github.com/rowland/tuppence/tup/ast"

// Capacity is evaluated once. An empty Body reserves storage without
// populating it. Otherwise evaluate Body once per ordinal, not once per
// append. Fixed arrays take the iteration count directly from their type.
type ArrayGenerator struct {
	Capacity []ArrayStep
	Binder   string
	Body     []ArrayStep
}

// Postfix code for pure scalar expressions. The source order of operands
// is evaluation order; the index never escapes the initializer.
type ArrayStep struct {
	Type      TypeID
	Parameter string
	Index     bool
	Literal   *ArrayElement
	Operator  string
	Callee    FunctionID
}

type generatorChecker struct {
	arrayBuilder
	fn      Function
	integer TypeID
	binder  string
}

func (p *IndexedProgram) checkArrayGenerator(c *pendingFunction, call *ast.ArrayFunctionCall, lit *ast.ArrayLiteral, add func(Type) TypeID) *Diagnostic {
	scope := c.declaration.Scope
	g := generatorChecker{arrayBuilder: arrayBuilder{p: p, scope: scope, cache: arrayConstructors{}, add: add}, fn: c.function}
	g.integer, _ = p.ResolveTypeName(scope, "Int")
	init := &ArrayInit{Generator: &ArrayGenerator{}}
	plan := init.Generator
	fail := func(code, msg string) *Diagnostic {
		return &Diagnostic{Severity: SeverityError, Code: code, Message: msg, Origin: init.Origin}
	}
	var block *ast.FunctionBlock
	id := c.function.Result
	if call != nil {
		init.Origin = parsedFunctionOriginNode(call, p.SourceFiles)
		block = call.Initializer
		name, ok := call.TypeArg.(*ast.TypeIdentifier)
		if !ok {
			return fail("ARRAY_TYPE_MISMATCH", "expected named element type")
		}
		elem, ok := p.ResolveTypeName(scope, name.Name)
		if !ok {
			return fail("ARRAY_TYPE_MISMATCH", "unknown array element type")
		}
		if c.function.ResultPending {
			id = add(Type{Kind: TypeArray, Element: elem, Origin: init.Origin})
		}
		target, ok := p.Types.Find(id)
		if !ok || target.Kind != TypeArray || target.FixedLength || target.Element != elem {
			return fail("ARRAY_TYPE_MISMATCH", "expected a matching dynamic array result")
		}
		if call.SizeArg != nil {
			expr, ok := call.SizeArg.(ast.Expression)
			if !ok || !g.integer.Valid() || g.compile(expr, init.Origin, &plan.Capacity) != g.integer {
				return fail("ARRAY_CAPACITY_TYPE", "expected an Int capacity")
			}
		}
	} else {
		init.Origin = parsedFunctionOriginNode(lit, p.SourceFiles)
		block = lit.Initializer
		if c.function.ResultPending {
			id = g.infer(lit, init)
		}
		target, ok := p.Types.Find(id)
		if !ok || target.Kind != TypeArray || !target.FixedLength || !p.arrayPrefixMatches(scope, lit.ArrayType, target) {
			return fail("ARRAY_TYPE_MISMATCH", "expected a matching fixed array result")
		}
		init.Length = target.Length
	}
	if block != nil {
		g.binder = "it"
		if block.Parameters != nil {
			lhs, ok := block.Parameters.Parameters.(*ast.OrdinalAssignmentLHS)
			if !ok || len(lhs.Identifiers) != 1 || lhs.RestOperator != nil {
				return fail("ARRAY_INITIALIZER_BINDER", "expected one index parameter")
			}
			g.binder = lhs.Identifiers[0].Name
		}
		plan.Binder = g.binder
		t, _ := p.Types.Find(id)
		if block.Body == nil || len(block.Body.Statements) > 0 || g.compile(block.Body.Expression, init.Origin, &plan.Body) != t.Element {
			return fail("ARRAY_INITIALIZER_TYPE", "expected a pure initializer expression of the element type")
		}
	}
	for i := range p.Functions {
		if p.Functions[i].ID == c.function.ID {
			p.Functions[i].Result = id
			p.Functions[i].ResultPending = false
			p.Functions[i].BodyArray = init
			break
		}
	}
	return nil
}

func (g generatorChecker) parameter(name string) TypeID {
	if name == "" || name == "_" || name == g.binder {
		return 0
	}
	for _, formal := range g.fn.Parameters {
		if formal.Name == name {
			return formal.Type
		}
	}
	return 0
}

func (g generatorChecker) operator(name string, left, right TypeID, at Origin) (FunctionID, TypeID) {
	if !left.Valid() || !right.Valid() || g.parameter(name).Valid() || name == g.binder {
		return 0, 0
	}
	switch name {
	case "add", "sub", "mul", "div", "mod":
	default:
		return 0, 0
	}
	ids := g.p.FindCallCandidates(CallExpr{Scope: g.scope, Origin: at, Name: name, Arguments: []CallArgument{{Type: left}, {Type: right}}})
	if len(ids) != 1 {
		return 0, 0
	}
	fn, ok := g.p.Functions.Find(ids[0])
	if !ok || fn.Generic || fn.Effect != EffectPure || fn.ResultPending {
		return 0, 0
	}
	return fn.ID, fn.Result
}

func (g generatorChecker) compile(expr ast.Expression, at Origin, out *[]ArrayStep) TypeID {
	if expr == nil {
		return 0
	}
	var step ArrayStep
	var left, right ast.Expression
	switch n := expr.(type) {
	case *ast.MulDivExpression:
		step.Operator = map[ast.MulDivOp]string{ast.OpMul: "mul", ast.OpDiv: "div", ast.OpMod: "mod"}[n.Operator]
		left, right = n.Left, n.Right
	case *ast.AddSubExpression:
		op, ok := lowerParsedAddSub(n, g.p.SourceFiles)
		if !ok {
			return 0
		}
		step.Operator = op.Name
		left, right = n.Left, n.Right
	case *ast.ItExpression:
		if g.binder != "it" {
			return 0
		}
		step.Index = true
		step.Type = g.integer
	case *ast.Identifier, *ast.FunctionIdentifier:
		name := parsedBareName(expr)
		if name == "_" || name == "" {
			return 0
		}
		if name == g.binder {
			step.Index = true
			step.Type = g.integer
		} else {
			step.Parameter = name
			step.Type = g.parameter(name)
		}
	case *ast.IntegerLiteral, *ast.FloatLiteral, *ast.StringLiteral, *ast.BooleanLiteral, *ast.UnaryExpression:
		e, ok := g.element(n, 0, at)
		if !ok {
			return 0
		}
		step.Literal = &e
		step.Type = e.Type
	default:
		return 0
	}
	if left != nil {
		a := g.compile(left, at, out)
		b := g.compile(right, at, out)
		step.Callee, step.Type = g.operator(step.Operator, a, b, at)
	}
	if !step.Type.Valid() {
		return 0
	}
	*out = append(*out, step)
	return step.Type
}

func (p IndexedProgram) validGenerator(fn Function, t Type, scope ScopeID) bool {
	a := fn.BodyArray
	plan := a.Generator
	if len(a.Elements) != 0 || a.Fill || a.Length != t.Length || t.FixedLength && (len(plan.Capacity) != 0 || len(plan.Body) == 0) {
		return false
	}
	g := generatorChecker{arrayBuilder: arrayBuilder{p: &p, scope: scope, cache: arrayConstructors{}}, fn: fn}
	g.integer, _ = p.ResolveTypeName(scope, "Int")
	if len(plan.Capacity) > 0 && (!g.integer.Valid() || g.validate(plan.Capacity) != g.integer) {
		return false
	}
	if plan.Binder == "" {
		return len(plan.Body) == 0
	}
	g.binder = plan.Binder
	return g.validate(plan.Body) == t.Element
}

func (g generatorChecker) validate(code []ArrayStep) TypeID {
	var stack []TypeID
	for _, s := range code {
		if !s.Type.Valid() {
			return 0
		}
		var expected ArrayStep
		expected.Type = s.Type
		switch {
		case s.Index:
			if g.binder == "" || g.integer != s.Type {
				return 0
			}
			expected.Index = true
		case s.Parameter != "":
			if g.parameter(s.Parameter) != s.Type {
				return 0
			}
			expected.Parameter = s.Parameter
		case s.Literal != nil:
			e := s.Literal
			if e.Label != "" || e.Literal == 0 || e.Type != s.Type || !g.fn.BodyArray.Origin.Primary.contains(e.Origin.Primary) || !g.p.validArrayElement(g.fn, *e, e.Type, g.scope, g.cache) {
				return 0
			}
			expected.Literal = e
		default:
			n := len(stack)
			if n < 2 {
				return 0
			}
			id, result := g.operator(s.Operator, stack[n-2], stack[n-1], g.fn.BodyArray.Origin)
			if result != s.Type {
				return 0
			}
			stack = stack[:n-2]
			expected.Operator = s.Operator
			expected.Callee = id
		}
		if expected != s {
			return 0
		}
		stack = append(stack, s.Type)
	}
	if len(stack) != 1 {
		return 0
	}
	return stack[0]
}
