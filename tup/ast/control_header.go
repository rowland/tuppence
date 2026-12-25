package ast

// At header depth a brace starts the control body, not a call's block.
// Group the whole expression so even pipeline stages stay valid calls.
func controlHeaderString(n Node) string {
	s := n.String()
	if hasHeaderBlock(n) {
		return "(" + s + ")"
	}
	return s
}

func hasHeaderBlock(n Node) bool {
	var operands []Expression
	switch e := n.(type) {
	case *TypeConstructorCall:
		return e.FunctionBlock != nil
	case *ArrayFunctionCall:
		return e.Initializer != nil
	case *TryExpression:
		return hasHeaderBlock(e.Expression)
	case *ReturnExpression:
		return hasHeaderBlock(e.Expression)
	case *BreakExpression:
		return hasHeaderBlock(e.Expression)
	case *ContinueExpression:
		return hasHeaderBlock(e.Expression)
	case *ChainedExpression:
		for _, call := range e.FunctionCalls {
			if hasOperandBlock(call) {
				return true
			}
		}
		return hasOperandBlock(e.Initial)
	case *Range:
		return hasOperandBlock(e.StartBound.Value) || hasOperandBlock(e.EndBound.Value)
	case *UnaryExpression:
		return hasOperandBlock(e.Expression)
	case *TypeComparison:
		return hasOperandBlock(e.Left)
	case *RelationalComparison:
		return hasOperandBlock(e.Left) || hasOperandBlock(e.Right)
	case *AddSubExpression:
		return hasOperandBlock(e.Left) || hasOperandBlock(e.Right)
	case *MulDivExpression:
		return hasOperandBlock(e.Left) || hasOperandBlock(e.Right)
	case *LogicalOrExpression:
		operands = e.Operands
	case *LogicalAndExpression:
		operands = e.Operands
	case *PowExpression:
		operands = e.Operands
	default:
		return hasOperandBlock(n)
	}
	for _, operand := range operands {
		if hasOperandBlock(operand) {
			return true
		}
	}
	return false
}

// operatorOperandString already groups compound operands, constructors and
// array calls. Only follow ungrouped receivers, not arguments or indices.
func hasOperandBlock(n Node) bool {
	switch e := n.(type) {
	case *FunctionCall:
		return e.FunctionBlock != nil || hasOperandBlock(e.Function)
	case *MemberAccess:
		return hasOperandBlock(e.Object)
	case *IndexedAccess:
		return hasOperandBlock(e.Object)
	case *SafeIndexedAccess:
		return hasOperandBlock(e.Object)
	case *TupleUpdateExpression:
		return hasOperandBlock(e.Object)
	}
	return false
}
