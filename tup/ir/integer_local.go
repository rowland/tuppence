package ir

import "github.com/rowland/tuppence/tup/ast"

// IntegerLocal retains the source of one immutable integer template.
type IntegerLocal struct {
	Name        *ast.Identifier
	Initializer ast.Expression
}

// LeadingIntegerLocals accepts only a prefix of distinct immutable integer
// bindings followed by calls. Only entry lowering needs this legacy shape.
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

// integerLocalRef keeps the operand's source separate from its definition.
type integerLocalRef struct {
	use        ast.Expression
	definition IntegerLocal
}

type integerEnvironment map[string]IntegerLocal

// Observe only after walking the RHS. Outside the straight-line subset we
// cannot prove which names remain visible; leave subsequent sites to the
// ordinary call and array walkers. Never undo an already recorded call.
func (env integerEnvironment) after(stmt ast.Statement, owner Function) integerEnvironment {
	if env == nil {
		return nil
	}
	if _, ok := stmt.(*ast.FunctionCall); ok {
		return env
	}
	id, init := integerBinding(stmt)
	if id == nil {
		return nil
	}
	if _, seen := env[id.Name]; seen || namedParameterIndex(owner.Parameters, id.Name) >= 0 {
		// A duplicate must not reuse the old definition or introduce a new one.
		env[id.Name] = IntegerLocal{}
	} else {
		env[id.Name] = IntegerLocal{id, init}
	}
	return env
}

func (env integerEnvironment) lookup(call *ast.FunctionCall) integerLocalRef {
	use := bareIntegerOperand(call)
	if def := env[parsedCallArgumentValueName(use)]; def.Name != nil {
		return integerLocalRef{use, def}
	}
	return integerLocalRef{}
}

// IntegerLocalUse returns the bare positional use, not its initializer.
func IntegerLocalUse(call *ast.FunctionCall, local *ast.Identifier) ast.Expression {
	use := bareIntegerOperand(call)
	if local == nil || parsedCallArgumentValueName(use) != local.Name {
		return nil
	}
	return use
}

func bareIntegerOperand(call *ast.FunctionCall) ast.Expression {
	if call == nil || call.ParameterTypes != nil || call.FunctionBlock != nil {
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
	if arg == nil || arg.Spread {
		return nil
	}
	return arg.Expr
}
