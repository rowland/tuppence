package ir

import "github.com/rowland/tuppence/tup/ast"

// ParsedOperatorCall is the transient shape shared by a lowered binary
// operator and a binary contract call, before typing or resolution.
type ParsedOperatorCall struct {
	Name          string
	Arguments     [2]ast.Expression
	Origin        Origin
	callArguments [2]CallArgument // Labels in source order; operators have none.
	hasLabels     bool
	ufcs          bool
}

// LowerParsedAddition rewrites binary + as add, preserving source operand
// order and the full expression span. Other operators are not handled here.
func LowerParsedAddition(expr ast.Expression, files SourceFileTable) (ParsedOperatorCall, bool) {
	call, ok := lowerParsedAddSub(expr, files)
	if !ok || call.Name != "add" {
		return ParsedOperatorCall{}, false
	}
	return call, true
}

func lowerParsedAddSub(expr ast.Expression, files SourceFileTable) (ParsedOperatorCall, bool) {
	binary, ok := expr.(*ast.AddSubExpression)
	if !ok || binary == nil || binary.Source == nil || binary.StartOffset < 0 || binary.Length <= 0 {
		return ParsedOperatorCall{}, false
	}
	var name string
	switch binary.Operator {
	case ast.OpAdd:
		name = "add"
	case ast.OpSub:
		name = "sub"
	default:
		return ParsedOperatorCall{}, false
	}
	for _, file := range files {
		if file.Path == binary.Source.Filename && file.ID.Valid() {
			start := uint32(binary.StartOffset)
			return ParsedOperatorCall{
				Name:      name,
				Arguments: [2]ast.Expression{binary.Left, binary.Right},
				Origin:    Origin{Primary: Span{File: file.ID, Start: start, End: start + uint32(binary.Length)}},
			}, true
		}
	}
	return ParsedOperatorCall{}, false
}
