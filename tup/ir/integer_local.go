package ir

import "github.com/rowland/tuppence/tup/ast"

// IntegerLocal retains the source of one immutable integer template.
type IntegerLocal struct {
	Name        *ast.Identifier
	Initializer ast.Expression
}

// LeadingIntegerLocals accepts only a prefix of distinct immutable integer
// bindings followed by calls. Never expose a partially valid prefix.
func LeadingIntegerLocals(body *ast.BlockBody) []IntegerLocal {
	if body == nil {
		return nil
	}
	if _, ok := body.Expression.(*ast.FunctionCall); !ok {
		return nil
	}
	var bindings []IntegerLocal
	for i, stmt := range body.Statements {
		if _, ok := stmt.(*ast.FunctionCall); ok {
			continue
		}
		if i != len(bindings) {
			return nil
		}
		id, expr := integerBinding(stmt)
		if id == nil {
			return nil
		}
		for _, b := range bindings {
			if b.Name.Name == id.Name {
				return nil
			}
		}
		bindings = append(bindings, IntegerLocal{id, expr})
	}
	return bindings
}

func integerBinding(stmt ast.Statement) (*ast.Identifier, ast.Expression) {
	bind, ok := stmt.(*ast.Assignment)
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
