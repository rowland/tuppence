package ir

import (
	"slices"

	"github.com/rowland/tuppence/tup/ast"
)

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

// Infer a named projection path returned directly from a statement-free body.
func inferParsedGenericFields(parsed *ast.FunctionDeclaration, function Function, types TypeTable, files SourceFileTable, addType func(Type) TypeID) []FieldProjectionRequirement {
	if !function.Generic || !function.Result.Valid() || len(function.Parameters) != 1 ||
		parsed.Type == nil || len(parsed.Type.Parameters) != 1 || parsed.Body == nil || parsed.Body.Body == nil || len(parsed.Body.Body.Statements) != 0 {
		return nil
	}
	parameter, ok := parsed.Type.Parameters[0].(*ast.LabeledParameter)
	if !ok || parameter.Identifier == nil || parameter.Identifier.Name == "" || parameter.Identifier.Name == "_" {
		return nil
	}
	// Only equate the projected type to a direct result binder. A fallible
	// or otherwise widened result is a return context, not the field's type.
	result, ok := types.Find(function.Result)
	if !ok || result.Kind != TypeGenericParameter || result.Declaration != function.Declaration {
		return nil
	}
	expression := parsed.Body.Body.Expression
	if returned, ok := expression.(*ast.ReturnExpression); ok && returned != nil {
		expression = returned.Expression
	}
	receiver := function.Parameters[0].Type
	binder, ok := types.Find(receiver)
	if !ok || binder.Kind != TypeGenericParameter || binder.Declaration != function.Declaration {
		return nil
	}
	var fields []FieldProjectionRequirement
	var node ast.Node = expression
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
		if !ok || file.Path != access.Source.Filename || !function.Origin.Primary.contains(origin.Primary) {
			return nil
		}
		fields = append(fields, FieldProjectionRequirement{Name: field.Name, Origin: origin})
		node = access.Object
	}
	if len(fields) == 0 || parsedBareName(node) != parameter.Identifier.Name {
		return nil
	}
	// We walked from the outer access back to the parameter. Allocate terms
	// only after validating the whole path, in dependency order.
	slices.Reverse(fields)
	for i := range fields {
		fields[i].Receiver = receiver
		if i == len(fields)-1 {
			fields[i].Result = function.Result
		} else {
			fields[i].Result = addType(Type{Kind: TypeProjectionTerm, Declaration: function.Declaration, Origin: fields[i].Origin})
		}
		receiver = fields[i].Result
	}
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
