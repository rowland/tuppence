package ir

import "github.com/rowland/tuppence/tup/ast"

// LeadingIntegerLocal recognizes one immutable template followed solely by
// calls. No other assignment or inner statement can change the binding.
func LeadingIntegerLocal(body *ast.BlockBody) (*ast.Identifier, ast.Expression) {
	if body == nil || len(body.Statements) == 0 {
		return nil, nil
	}
	bind, ok := body.Statements[0].(*ast.Assignment)
	if !ok || bind == nil || bind.Mut {
		return nil, nil
	}
	lhs, ok := bind.Left.(*ast.OrdinalAssignmentLHS)
	if !ok || lhs == nil || len(lhs.Identifiers) != 1 || lhs.RestOperator != nil {
		return nil, nil
	}
	id := lhs.Identifiers[0]
	if id == nil || id.Name == "" || id.Name == "_" {
		return nil, nil
	}
	value := bind.Right
	if sign, ok := value.(*ast.UnaryExpression); ok && sign != nil && (sign.Operator == ast.OpNegSign || sign.Operator == ast.OpPosSign) {
		value = sign.Expression
	}
	if lit, ok := value.(*ast.IntegerLiteral); !ok || lit == nil {
		return nil, nil
	}
	for _, stmt := range body.Statements[1:] {
		if _, ok := stmt.(*ast.FunctionCall); !ok {
			return nil, nil
		}
	}
	if _, ok := body.Expression.(*ast.FunctionCall); !ok {
		return nil, nil
	}
	return id, bind.Right
}

// IntegerLocalUse returns the bare positional use, not its initializer.
func IntegerLocalUse(call *ast.FunctionCall, local *ast.Identifier) ast.Expression {
	if local == nil || call == nil || call.ParameterTypes != nil || call.FunctionBlock != nil {
		return nil
	}
	if _, ok := call.Function.(*ast.FunctionIdentifier); !ok {
		return nil
	}
	args := call.Arguments
	if args == nil || args.PartialApplication || args.LabeledArgs != nil || args.Args == nil || len(args.Args.Args) != 1 {
		return nil
	}
	arg := args.Args.Args[0]
	if arg == nil || arg.Spread || parsedCallArgumentValueName(arg.Expr) != local.Name {
		return nil
	}
	return arg.Expr
}
