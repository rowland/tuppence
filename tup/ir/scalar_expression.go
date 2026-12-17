package ir

import "github.com/rowland/tuppence/tup/ast"

// Postfix code for pure scalar expressions. The source order of operands
// is evaluation order; the index never escapes the initializer.
type ArrayStep struct {
	Type        TypeID
	InputMember int // One-based logical member of the complete function input.
	Parameter   string
	Index       bool
	Literal     *ArrayElement
	Operator    string
	Callee      FunctionID
}

type scalarChecker struct {
	members []FunctionParameter
	inputs  []FunctionParameter // Non-nil for a specialized function, not an array index.
	arrayBuilder
	fn      Function
	integer TypeID
	binder  string
}

func (g scalarChecker) parameter(name string) TypeID {
	if name == "it" && len(g.inputs) == 1 {
		return g.inputs[0].Type
	}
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

func (g scalarChecker) operator(name string, left, right TypeID, at Origin) (FunctionID, TypeID) {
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
	if g.inputs != nil {
		req := OperationRequirement{Name: name, Parameters: []TypeID{left, right}, Result: fn.Result, Effect: EffectPure, Origin: at}
		provider, _, _ := g.p.checkDirectOperation(g.fn, req, g.scope, genericArgumentMatch{}, 0)
		if provider != fn.ID {
			return 0, 0
		}
	}
	return fn.ID, fn.Result
}

func (g scalarChecker) compile(expr ast.Expression, at Origin, out *[]ArrayStep) TypeID {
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
	case *ast.MemberAccess:
		i, ok := g.inputMember(n)
		if !ok {
			return 0
		}
		step.InputMember = i + 1
		step.Type = g.members[i].Type
	case *ast.ItExpression:
		if g.inputs != nil {
			if len(g.inputs) != 1 {
				return 0
			}
			step.Parameter = "it"
			step.Type = g.inputs[0].Type
			break
		}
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

func (g scalarChecker) validate(code []ArrayStep, at Origin) TypeID {
	var stack []TypeID
	for _, s := range code {
		if !s.Type.Valid() {
			return 0
		}
		var expected ArrayStep
		expected.Type = s.Type
		switch {
		case s.InputMember != 0:
			if s.InputMember < 1 || s.InputMember > len(g.members) || g.members[s.InputMember-1].Type != s.Type {
				return 0
			}
			expected.InputMember = s.InputMember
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
			if e.Label != "" || e.Literal == 0 || e.Type != s.Type || !at.Primary.contains(e.Origin.Primary) || !g.p.validArrayElement(g.fn, *e, e.Type, g.scope, g.cache) {
				return 0
			}
			expected.Literal = e
		default:
			n := len(stack)
			if n < 2 {
				return 0
			}
			id, result := g.operator(s.Operator, stack[n-2], stack[n-1], at)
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
