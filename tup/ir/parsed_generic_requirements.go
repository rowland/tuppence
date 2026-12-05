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
		var name string
		switch identifier := operand.(type) {
		case *ast.FunctionIdentifier: // The parser tries this before a bare Identifier.
			name = identifier.Name
		case *ast.Identifier:
			name = identifier.Name
		}
		if name != parameter.Identifier.Name {
			return OperationRequirement{}, false
		}
	}
	return OperationRequirement{Name: call.Name, Parameters: []TypeID{term, term}, Result: term, Effect: EffectPure, Origin: call.Origin}, true
}
