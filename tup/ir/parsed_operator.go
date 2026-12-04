package ir

import "github.com/rowland/tuppence/tup/ast"

// ParsedOperatorCall is a call before its operands are typed or its callee
// is resolved. It is transient and retains the original AST operands.
type ParsedOperatorCall struct {
	Name      string
	Arguments [2]ast.Expression
	Origin    Origin
}

// LowerParsedAddition rewrites binary + as add, preserving source operand
// order and the full expression span. Other operators are not handled here.
func LowerParsedAddition(expr ast.Expression, files SourceFileTable) (ParsedOperatorCall, bool) {
	addition, ok := expr.(*ast.AddSubExpression)
	if !ok || addition == nil || addition.Operator != ast.OpAdd || addition.Source == nil || addition.StartOffset < 0 || addition.Length <= 0 {
		return ParsedOperatorCall{}, false
	}
	for _, file := range files {
		if file.Path == addition.Source.Filename && file.ID.Valid() {
			start := uint32(addition.StartOffset)
			return ParsedOperatorCall{
				Name:      "add",
				Arguments: [2]ast.Expression{addition.Left, addition.Right},
				Origin:    Origin{Primary: Span{File: file.ID, Start: start, End: start + uint32(addition.Length)}},
			}, true
		}
	}
	return ParsedOperatorCall{}, false
}
