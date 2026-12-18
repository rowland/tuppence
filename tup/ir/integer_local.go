package ir

import "github.com/rowland/tuppence/tup/ast"

type localTemplate struct {
	Name        *ast.Identifier
	Initializer ast.Expression
	diagnosed   bool
	breakout    bool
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

type templateEnvironment map[string]localTemplate

func templateValues(bind *ast.Assignment, lhs *ast.OrdinalAssignmentLHS) ([]ast.Expression, bool) {
	if bind.Mut || lhs.RestOperator != nil {
		return nil, false
	}
	for _, id := range lhs.Identifiers {
		if id == nil || id.Name == "" || id.Name == "_" {
			return nil, false
		}
	}
	values := []ast.Expression{bind.Right}
	if len(lhs.Identifiers) > 1 {
		tuple, _ := bind.Right.(*ast.TupleLiteral)
		if tuple == nil || tuple.Labeled {
			return nil, false
		}
		values = nil
		for _, m := range tuple.Members {
			if m == nil || m.Label != nil || m.NumericLabel != "" {
				return nil, false
			}
			values = append(values, m.Value)
		}
	}
	for _, v := range values {
		if signedInteger(v) {
			continue
		}
		if _, _, ok := fieldDefaultLiteral(v); !ok {
			return nil, false
		}
	}
	return values, true
}

// Observe the RHS before binding any names. An empty entry masks an outer
// value even when this pass cannot represent the initializer.
func (env templateEnvironment) after(p *IndexedProgram, stmt ast.Statement, owner Function) templateEnvironment {
	if env == nil {
		return nil
	}
	if _, ok := stmt.(*ast.FunctionCall); ok {
		return env
	}
	bind, ok := stmt.(*ast.Assignment)
	if !ok || bind == nil {
		return nil
	}
	lhs, _ := bind.Left.(*ast.OrdinalAssignmentLHS)
	if lhs == nil || len(lhs.Identifiers) == 0 {
		return nil
	}
	ids := lhs.Identifiers
	breakout := len(ids) > 1
	values, supported := templateValues(bind, lhs)
	var failure Diagnostic
	if supported && len(ids) != len(values) {
		failure = parsedCallDiagnostic(bindingSite(bind, p.SourceFiles), "BODY_BINDING_ARITY", "positional binding count does not match tuple length")
	}
	for j, id := range ids {
		if !supported || failure.Code != "" {
			break
		}
		old, seen := env[id.Name]
		at := parsedFunctionOriginNode(id, p.SourceFiles)
		parameter := namedParameterIndex(owner.Parameters, id.Name) >= 0
		switch {
		case !breakout && signedInteger(values[j]) && parameter:
			// Preserve the existing typed parameter path for integer assignments.
			return env
		case seen && old.Name == nil:
			// An unmodeled initializer (including mutable state) stays opaque.
			supported = false
		case parameter:
			failure = parsedCallDiagnostic(at, "BODY_BINDING_UNSUPPORTED", "local binding overlaps parameter "+id.Name)
		case seen:
			// Complete integer bodies own duplicate and independent operand diagnostics.
			if !breakout && !old.breakout && signedInteger(values[j]) && signedInteger(old.Initializer) {
				env[id.Name] = localTemplate{}
				return env
			}
			failure = parsedCallDiagnostic(at, "BODY_DUPLICATE_BINDING", "duplicate local binding "+id.Name)
		default:
			env[id.Name] = localTemplate{Name: id, Initializer: values[j], breakout: breakout}
		}
	}
	if failure.Code != "" {
		p.Diagnostics = append(p.Diagnostics, failure)
	}
	if !supported || failure.Code != "" {
		for _, id := range ids {
			if id != nil {
				env[id.Name] = localTemplate{diagnosed: failure.Code != ""}
			}
		}
	}
	return env
}
