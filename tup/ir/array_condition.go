package ir

import (
	"strings"

	"github.com/rowland/tuppence/tup/ast"
)

// ArrayCondition is an ordered truth-test tree, not a list of eager
// computations. Leaves are formal names or boolean constants. For && and
// || evaluate operands left to right only until the outcome is known.
type ArrayCondition struct {
	Op       string
	Operands []ArrayCondition
}

func arrayCondition(node ast.Node, fn Function, locals localBindings) (ArrayCondition, ast.Node) {
	var test ArrayCondition
	var args []ast.Expression
	switch v := node.(type) {
	case *ast.BooleanLiteral:
		test.Op = v.Value
	case *ast.UnaryExpression:
		if v.Operator != ast.OpLogicalNot {
			return test, node
		}
		test.Op = "!"
		args = []ast.Expression{v.Expression}
	case *ast.LogicalAndExpression:
		test.Op = "&&"
		args = v.Operands
	case *ast.LogicalOrExpression:
		test.Op = "||"
		args = v.Operands
	default:
		test.Op = parsedBareName(node)
		if test.Op == "" || locals[test.Op].source != nil || namedParameterIndex(fn.Parameters, test.Op) < 0 {
			return test, node
		}
	}
	for _, arg := range args {
		child, bad := arrayCondition(arg, fn, locals)
		if bad != nil {
			return test, bad
		}
		test.Operands = append(test.Operands, child)
	}
	return test, nil
}

func (c ArrayCondition) valid(fn Function, depth uint32) bool {
	if depth == 0 {
		return false
	}
	switch c.Op {
	case "&&", "||":
		if len(c.Operands) < 2 {
			return false
		}
	case "!":
		if len(c.Operands) != 1 {
			return false
		}
	case "true", "false":
		return len(c.Operands) == 0
	default:
		return c.Op != "" && len(c.Operands) == 0 && namedParameterIndex(fn.Parameters, c.Op) >= 0
	}
	for _, child := range c.Operands {
		if !child.valid(fn, depth-1) {
			return false
		}
	}
	return true
}

func (c ArrayCondition) String() string {
	if len(c.Operands) == 0 {
		return c.Op
	}
	if c.Op == "!" {
		return "!" + c.Operands[0].String()
	}
	var parts []string
	for _, child := range c.Operands {
		parts = append(parts, child.String())
	}
	return "(" + strings.Join(parts, " "+c.Op+" ") + ")"
}
