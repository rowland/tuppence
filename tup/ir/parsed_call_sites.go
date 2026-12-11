package ir

import (
	"fmt"

	"github.com/rowland/tuppence/tup/ast"
)

func (p *IndexedProgram) collectParsedOverloadBracketCallSites(parsed map[ModuleID]*ast.Module) {
	for _, module := range p.Modules {
		syntax := parsed[module.ID]
		if syntax == nil {
			continue
		}
		rootScope := ScopeID(module.ID)
		for _, item := range syntax.TopLevelItems {
			declaration, _ := parsedModuleFunction(item)
			if declaration == nil || declaration.LHS == nil || declaration.LHS.Name == nil || declaration.Body == nil || declaration.Body.Body == nil {
				continue
			}
			irFn, ok := p.functionInModuleScope(rootScope, declaration.LHS.Name.Name)
			if !ok {
				continue
			}
			callScope := rootScope
			if bodyScope, bodyOK := p.functionBodyScope(irFn.ID); bodyOK {
				callScope = bodyScope
			}
			ownerOrigin := parsedFunctionOriginNode(declaration, p.SourceFiles)
			if !ownerOrigin.Valid() {
				ownerOrigin = irFn.Origin
			}
			enclosing := irFn.ID
			walkParsedOverloadBracketSites(declaration.Body, func(expr ast.Expression) {
				p.recordParsedOverloadBracketExpression(callScope, expr, ownerOrigin, enclosing)
			})
		}
	}
}

func (p *IndexedProgram) recordParsedOverloadBracketExpression(scope ScopeID, expr ast.Expression, fallbackOrigin Origin, enclosing FunctionID) {
	switch node := expr.(type) {
	case *ast.FunctionCall:
		if node.ParameterTypes == nil || len(node.ParameterTypes.Parameters) == 0 {
			return
		}
		qualifier, name, ok := parsedCallExpressionHead(node.Function)
		origin := parsedFunctionOriginNode(node, p.SourceFiles)
		if !origin.Valid() {
			origin = fallbackOrigin
		}
		if !ok {
			p.Diagnostics = append(p.Diagnostics, overloadBracketCallDiagnostic(origin, "OVERLOAD_CALL_HEAD_UNSUPPORTED",
				fmt.Sprintf("overload-bracket call has unsupported callee expression")))
			return
		}
		arguments, curry, argsOK := p.parsedCallArgumentsFromAST(scope, origin, node.Arguments, enclosing)
		if !argsOK {
			p.Diagnostics = append(p.Diagnostics, overloadBracketCallDiagnostic(origin, "OVERLOAD_CALL_ARGS_UNSUPPORTED",
				fmt.Sprintf("overload-bracket call to %q has unsupported call arguments", overloadBracketCallLabel(qualifier, name))))
			return
		}
		id := p.nextCallExprID()
		call := CallExpr{
			ID: id, Scope: scope, Qualifier: qualifier, Name: name, Origin: origin,
			Arguments: arguments, Curry: curry,
		}
		p.recordCallExpr(call, node, nil)
	case *ast.TypeConstructorCall:
		if node.ParameterTypes == nil || len(node.ParameterTypes.Parameters) == 0 {
			return
		}
		qualifier, name, ok := parsedTypeConstructorHead(node.TypeReference)
		origin := parsedFunctionOriginNode(node, p.SourceFiles)
		if !origin.Valid() {
			origin = fallbackOrigin
		}
		if !ok {
			p.Diagnostics = append(p.Diagnostics, overloadBracketCallDiagnostic(origin, "OVERLOAD_CALL_HEAD_UNSUPPORTED",
				fmt.Sprintf("type constructor call has unsupported type reference")))
			return
		}
		id := p.nextCallExprID()
		call := CallExpr{ID: id, Scope: scope, Qualifier: qualifier, Name: name, Origin: origin}
		if !p.recordCallExpr(call, nil, node) {
			return
		}
	}
}

func overloadBracketCallLabel(qualifier, name string) string {
	if qualifier != "" {
		return qualifier + "." + name
	}
	return name
}

func parsedCallExpressionHead(expr ast.Expression) (qualifier, name string, ok bool) {
	switch node := expr.(type) {
	case *ast.Identifier:
		if node == nil || node.Name == "" {
			return "", "", false
		}
		return "", node.Name, true
	case *ast.FunctionIdentifier:
		if node == nil || node.Name == "" {
			return "", "", false
		}
		return "", node.Name, true
	case *ast.MemberAccess:
		if node == nil || node.Member == nil {
			return "", "", false
		}
		qualifier = parsedBareName(node.Object)
		name = parsedBareName(node.Member)
		return qualifier, name, qualifier != "" && name != ""
	}
	return "", "", false
}

func parsedTypeConstructorHead(ref *ast.TypeReference) (qualifier, name string, ok bool) {
	if ref == nil || ref.TypeIdentifier == nil || ref.TypeIdentifier.Name == "" {
		return "", "", false
	}
	if len(ref.Identifiers) == 0 {
		return "", ref.TypeIdentifier.Name, true
	}
	if len(ref.Identifiers) != 1 || ref.Identifiers[0] == nil {
		return "", "", false
	}
	return ref.Identifiers[0].Name, ref.TypeIdentifier.Name, true
}

func walkParsedOverloadBracketSites(node ast.Node, visit func(ast.Expression)) {
	if node == nil {
		return
	}
	// Blocks implement Expression, but overload-bracket calls live in statements
	// or the trailing block expression; walk the body instead of as a leaf expr.
	if block, ok := node.(*ast.Block); ok {
		walkParsedBlockOverloadBracketSites(block, visit)
		return
	}
	if expr, ok := node.(ast.Expression); ok {
		walkParsedExpression(expr, visit)
		return
	}
	switch node := node.(type) {
	case *ast.Assignment:
		if node.Right != nil {
			walkParsedExpression(node.Right, visit)
		}
	case *ast.CompoundAssignment:
		if node.Right != nil {
			walkParsedExpression(node.Right, visit)
		}
	case *ast.ReturnExpression:
		if node.Expression != nil {
			walkParsedExpression(node.Expression, visit)
		}
	}
}

func walkParsedBlockOverloadBracketSites(block *ast.Block, visit func(ast.Expression)) {
	if block == nil || block.Body == nil {
		return
	}
	for _, stmt := range block.Body.Statements {
		walkParsedOverloadBracketSites(stmt, visit)
	}
	if block.Body.Expression != nil {
		walkParsedExpression(block.Body.Expression, visit)
	}
}

func walkParsedExpression(expr ast.Expression, visit func(ast.Expression)) {
	if expr == nil {
		return
	}
	switch node := expr.(type) {
	case *ast.FunctionCall:
		if node.ParameterTypes != nil && len(node.ParameterTypes.Parameters) != 0 {
			visit(node)
		}
		walkParsedExpression(node.Function, visit)
		if node.Arguments != nil {
			if node.Arguments.Args != nil {
				for _, arg := range node.Arguments.Args.Args {
					if arg != nil {
						walkParsedExpression(arg.Expr, visit)
					}
				}
			}
			if node.Arguments.LabeledArgs != nil {
				for _, arg := range node.Arguments.LabeledArgs.Args {
					if arg != nil && arg.Argument != nil {
						walkParsedExpression(arg.Argument.Expr, visit)
					}
				}
			}
		}
	case *ast.TypeConstructorCall:
		if node.ParameterTypes != nil && len(node.ParameterTypes.Parameters) != 0 {
			visit(node)
		}
	case *ast.MemberAccess:
		if object, ok := node.Object.(ast.Expression); ok {
			walkParsedExpression(object, visit)
		}
	case *ast.TupleLiteral:
		for _, member := range node.Members {
			if member != nil && member.Value != nil {
				walkParsedExpression(member.Value, visit)
			}
		}
	case *ast.AddSubExpression:
		walkParsedExpression(node.Left, visit)
		walkParsedExpression(node.Right, visit)
	case *ast.MulDivExpression:
		walkParsedExpression(node.Left, visit)
		walkParsedExpression(node.Right, visit)
	case *ast.UnaryExpression:
		walkParsedExpression(node.Expression, visit)
	case *ast.ReturnExpression:
		if node.Expression != nil {
			walkParsedExpression(node.Expression, visit)
		}
	}
}
