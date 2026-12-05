package ir

import "github.com/rowland/tuppence/tup/ast"

// This first body slice handles a pure function returning a direct addition
// of its single generic parameter to itself. Statement-containing bodies need
// lexical binding analysis before identifier spelling is sufficient evidence.
func inferParsedGenericAddition(parsed *ast.FunctionDeclaration, function Function, types TypeTable, files SourceFileTable) (OperationRequirement, bool) {
	if !function.Generic || function.Effect != EffectPure || len(function.Parameters) != 1 ||
		parsed.Type == nil || len(parsed.Type.Parameters) != 1 || parsed.Body == nil || parsed.Body.Body == nil || len(parsed.Body.Body.Statements) != 0 {
		return OperationRequirement{}, false
	}
	parameter, ok := parsed.Type.Parameters[0].(*ast.LabeledParameter)
	if !ok || parameter.Identifier == nil || parameter.Identifier.Name == "" || parameter.Identifier.Name == "_" {
		return OperationRequirement{}, false
	}
	term := function.Parameters[0].Type
	binder, ok := types.Find(term)
	if !ok || binder.Kind != TypeGenericParameter || binder.Declaration != function.Declaration || function.Result != term {
		return OperationRequirement{}, false
	}
	call, ok := LowerParsedAddition(parsed.Body.Body.Expression, files)
	if !ok || !function.Origin.Primary.contains(call.Origin.Primary) {
		return OperationRequirement{}, false
	}
	for _, operand := range call.Arguments {
		if parsedBareName(operand) != parameter.Identifier.Name {
			return OperationRequirement{}, false
		}
	}
	return OperationRequirement{Name: call.Name, Parameters: []TypeID{term, term}, Result: term, Effect: EffectPure, Origin: call.Origin}, true
}

// Infer one named projection returned directly from a statement-free body.
func inferParsedGenericField(parsed *ast.FunctionDeclaration, function Function, types TypeTable, files SourceFileTable) (FieldProjectionRequirement, bool) {
	if !function.Generic || !function.Result.Valid() || len(function.Parameters) != 1 ||
		parsed.Type == nil || len(parsed.Type.Parameters) != 1 || parsed.Body == nil || parsed.Body.Body == nil || len(parsed.Body.Body.Statements) != 0 {
		return FieldProjectionRequirement{}, false
	}
	parameter, ok := parsed.Type.Parameters[0].(*ast.LabeledParameter)
	if !ok || parameter.Identifier == nil || parameter.Identifier.Name == "" || parameter.Identifier.Name == "_" {
		return FieldProjectionRequirement{}, false
	}
	// Only equate the projected type to a direct result binder. A fallible
	// or otherwise widened result is a return context, not the field's type.
	result, ok := types.Find(function.Result)
	if !ok || result.Kind != TypeGenericParameter || result.Declaration != function.Declaration {
		return FieldProjectionRequirement{}, false
	}
	expression := parsed.Body.Body.Expression
	if returned, ok := expression.(*ast.ReturnExpression); ok && returned != nil {
		expression = returned.Expression
	}
	access, ok := expression.(*ast.MemberAccess)
	if !ok || access == nil || parsedBareName(access.Object) != parameter.Identifier.Name || access.Source == nil || access.Length <= 0 {
		return FieldProjectionRequirement{}, false
	}
	field, ok := access.Member.(*ast.Identifier)
	if !ok || field == nil || field.Name == "_" {
		return FieldProjectionRequirement{}, false
	}
	receiver := function.Parameters[0].Type
	binder, ok := types.Find(receiver)
	if !ok || binder.Kind != TypeGenericParameter || binder.Declaration != function.Declaration {
		return FieldProjectionRequirement{}, false
	}
	for _, file := range files {
		if file.Path != access.Source.Filename {
			continue
		}
		span := Span{File: file.ID, Start: uint32(access.Pos().Offset), End: uint32(access.End().Offset)}
		requirement := FieldProjectionRequirement{Receiver: receiver, Name: field.Name, Result: function.Result, Origin: Origin{Primary: span}}
		if requirement.Valid() && function.Origin.Primary.contains(span) {
			return requirement, true
		}
		break
	}
	return FieldProjectionRequirement{}, false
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
