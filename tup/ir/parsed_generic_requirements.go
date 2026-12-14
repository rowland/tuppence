package ir

import (
	"slices"

	"github.com/rowland/tuppence/tup/ast"
)

// Infer requirements for a directly returned projection, self-addition or self-multiplication in
// a statement-free body. Locals and general expressions need body analysis.
func inferParsedGenericRequirements(parsed *ast.FunctionDeclaration, function Function, types TypeTable, files SourceFileTable, addType func(Type) TypeID) ([]FieldProjectionRequirement, []OperationRequirement) {
	if !function.Generic || len(function.Parameters) != 1 || parsed.Type == nil || len(parsed.Type.Parameters) != 1 ||
		parsed.Body == nil || parsed.Body.Body == nil || len(parsed.Body.Body.Statements) != 0 {
		return nil, nil
	}
	parameter, ok := parsed.Type.Parameters[0].(*ast.LabeledParameter)
	if !ok || parameter.Identifier == nil || parameter.Identifier.Name == "" || parameter.Identifier.Name == "_" {
		return nil, nil
	}
	receiver := function.Parameters[0].Type
	for _, id := range []TypeID{receiver, function.Result} {
		binder, ok := types.Find(id)
		// A widened result is a return context, not the projected term.
		if !ok || binder.Kind != TypeGenericParameter || binder.Declaration != function.Declaration {
			return nil, nil
		}
	}
	expression := parsed.Body.Body.Expression
	if returned, ok := expression.(*ast.ReturnExpression); ok && returned != nil {
		expression = returned.Expression
	}
	name := parameter.Identifier.Name
	var fields []FieldProjectionRequirement
	var operations []OperationRequirement
	call, ok := LowerParsedAddition(expression, files)
	if product, isProduct := expression.(*ast.MulDivExpression); isProduct && product != nil && product.Operator == ast.OpMul && product.Source != nil && product.Length > 0 {
		origin := parsedFunctionOriginNode(product, files)
		file, found := files.Find(origin.Primary.File)
		if found && file.Path == product.Source.Filename {
			call = ParsedOperatorCall{Name: "mul", Arguments: [2]ast.Expression{product.Left, product.Right}, Origin: origin}
			ok = true
		}
	}
	if ok {
		if function.Effect != EffectPure || !function.Origin.Primary.contains(call.Origin.Primary) {
			return nil, nil
		}
		if parsedBareName(call.Arguments[0]) == name && parsedBareName(call.Arguments[1]) == name {
			if receiver != function.Result {
				return nil, nil
			}
		} else {
			fields = parsedProjectionPath(call.Arguments[0], name, function.Origin.Primary, files)
			right := parsedProjectionPath(call.Arguments[1], name, function.Origin.Primary, files)
			if len(fields) == 0 || !slices.EqualFunc(fields, right, func(a, b FieldProjectionRequirement) bool { return a.Name == b.Name }) {
				return nil, nil
			}
		}
		term := function.Result
		operations = []OperationRequirement{{Name: call.Name, Parameters: []TypeID{term, term}, Result: term, Effect: EffectPure, Origin: call.Origin}}
	} else {
		fields = parsedProjectionPath(expression, name, function.Origin.Primary, files)
	}
	// Allocate only after validating both operands. The shared path keeps
	// the first access span for each hop and the operation keeps its own span.
	for i := range fields {
		fields[i].Receiver = receiver
		if i == len(fields)-1 {
			fields[i].Result = function.Result
		} else {
			fields[i].Result = addType(Type{Kind: TypeProjectionTerm, Declaration: function.Declaration, Origin: fields[i].Origin})
		}
		receiver = fields[i].Result
	}
	return fields, operations
}

// Collect and validate the entire named path before allocating any terms.
func parsedProjectionPath(node ast.Node, parameter string, owner Span, files SourceFileTable) []FieldProjectionRequirement {
	var fields []FieldProjectionRequirement

	for {
		access, ok := node.(*ast.MemberAccess)
		if !ok || access == nil {
			break
		}
		field, ok := access.Member.(*ast.Identifier)
		if !ok || field == nil || field.Name == "" || field.Name == "_" || access.Source == nil || access.Length <= 0 {
			return nil
		}
		origin := parsedFunctionOriginNode(access, files)
		file, ok := files.Find(origin.Primary.File)
		if !ok || file.Path != access.Source.Filename || !owner.contains(origin.Primary) {
			return nil
		}
		fields = append(fields, FieldProjectionRequirement{Name: field.Name, Origin: origin})
		node = access.Object
	}
	if len(fields) == 0 || parsedBareName(node) != parameter {
		return nil
	}
	slices.Reverse(fields)
	return fields
}

func parsedBareName(node ast.Node) string {
	switch identifier := node.(type) {
	case *ast.FunctionIdentifier: // The parser tries this before a bare Identifier.
		if identifier != nil {
			return identifier.Name
		}
	case *ast.Identifier:
		if identifier != nil {
			return identifier.Name
		}
	}
	return ""
}
