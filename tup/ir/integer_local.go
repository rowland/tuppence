package ir

import "github.com/rowland/tuppence/tup/ast"

type integerLocal struct {
	Name        *ast.Identifier
	Initializer ast.Expression
}

func immutableBinding(stmt ast.Statement) (*ast.Identifier, ast.Expression) {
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
	return id, bind.Right
}

func signedInteger(value ast.Expression) bool {
	if sign, ok := value.(*ast.UnaryExpression); ok && sign != nil && (sign.Operator == ast.OpNegSign || sign.Operator == ast.OpPosSign) {
		value = sign.Expression
	}
	lit, ok := value.(*ast.IntegerLiteral)
	return ok && lit != nil
}

type integerEnvironment map[string]integerLocal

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
	id, init := immutableBinding(stmt)
	if _, call := init.(*ast.FunctionCall); call && id != nil {
		env[id.Name] = integerLocal{}
		return env
	}
	if id == nil || !signedInteger(init) {
		return nil
	}
	if _, seen := env[id.Name]; seen || namedParameterIndex(owner.Parameters, id.Name) >= 0 {
		// A duplicate must not reuse the old definition or introduce a new one.
		env[id.Name] = integerLocal{}
	} else {
		env[id.Name] = integerLocal{id, init}
	}
	return env
}
