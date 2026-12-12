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
			top, ok := parseModuleTopLevelFunction(item)
			if !ok || top.declaration == nil {
				continue
			}
			p.collectParsedOverloadBracketCallsInParsedFunction(rootScope, top.declaration)
		}
	}
}

// collectParsedOverloadBracketCallsInParsedFunction records call sites (plain and
// overload-bracket) in one installed function body and nested local declarations.
func (p *IndexedProgram) collectParsedOverloadBracketCallsInParsedFunction(declScope ScopeID, declaration *ast.FunctionDeclaration) {
	if declaration == nil || declaration.LHS == nil || declaration.Body == nil || declaration.Body.Body == nil {
		return
	}
	irFn, ok := p.functionForParsedDeclaration(declScope, declaration)
	if !ok {
		return
	}
	callScope := declScope
	if bodyScope, bodyOK := p.functionBodyScope(irFn.ID); bodyOK {
		callScope = bodyScope
	}
	ownerOrigin := parsedFunctionOriginNode(declaration, p.SourceFiles)
	if !ownerOrigin.Valid() {
		ownerOrigin = irFn.Origin
	}
	enclosing := irFn.ID
	genericBody := irFn.Generic
	walkParsedCallSites(declaration.Body, func(site parsedCallSite) {
		p.recordParsedCallSiteExpression(callScope, site, ownerOrigin, enclosing, genericBody)
	})
	for _, stmt := range declaration.Body.Body.Statements {
		local, ok := stmt.(*ast.FunctionDeclaration)
		if !ok || local == nil || local.LHS == nil {
			continue
		}
		p.collectParsedOverloadBracketCallsInParsedFunction(callScope, local)
	}
}

func (p IndexedProgram) functionForParsedDeclaration(declScope ScopeID, declaration *ast.FunctionDeclaration) (Function, bool) {
	if declaration == nil || declaration.LHS == nil || declaration.LHS.Name == nil || !declScope.Valid() {
		return Function{}, false
	}
	name := declaration.LHS.Name.Name
	wantOrigin := parsedFunctionOriginNode(declaration, p.SourceFiles)
	var matches []Function
	for _, fn := range p.Functions {
		decl, ok := p.Declarations.Find(fn.Declaration)
		if !ok || decl.Kind != DeclFunction || decl.Scope != declScope || decl.Name != name {
			continue
		}
		matches = append(matches, fn)
	}
	switch len(matches) {
	case 0:
		return Function{}, false
	case 1:
		return matches[0], true
	default:
		if !wantOrigin.Valid() {
			return Function{}, false
		}
		for _, fn := range matches {
			if fn.Origin.Valid() && fn.Origin.Primary == wantOrigin.Primary {
				return fn, true
			}
		}
		return Function{}, false
	}
}

type parsedCallSite struct {
	expr            ast.Expression
	bracketOverload bool // overload selector brackets on any callable head (fn or type-ctor)
}

func (p *IndexedProgram) recordParsedCallSiteExpression(scope ScopeID, site parsedCallSite, fallbackOrigin Origin, enclosing FunctionID, genericBody bool) {
	switch node := site.expr.(type) {
	case *ast.FunctionCall:
		qualifier, name, ok := parsedCallExpressionHead(node.Function)
		origin := parsedFunctionOriginNode(node, p.SourceFiles)
		if !origin.Valid() {
			origin = fallbackOrigin
		}
		headCode, argsCode := "PARSED_CALL_HEAD_UNSUPPORTED", "PARSED_CALL_ARGS_UNSUPPORTED"
		if site.bracketOverload {
			headCode, argsCode = "OVERLOAD_CALL_HEAD_UNSUPPORTED", "OVERLOAD_CALL_ARGS_UNSUPPORTED"
		}
		if !ok {
			if !site.bracketOverload {
				return
			}
			p.Diagnostics = append(p.Diagnostics, parsedCallDiagnostic(origin, headCode,
				"overload-bracket call has unsupported callee expression"))
			return
		}
		arguments, curry, argsOK := p.parsedCallArgumentsFromAST(scope, origin, node.Arguments, enclosing)
		if !argsOK {
			if !site.bracketOverload && (genericBody || parsedCallArgumentsContainNestedCall(node.Arguments)) {
				return
			}
			msg := fmt.Sprintf("call to %q has unsupported call arguments", parsedCallLabel(qualifier, name))
			if site.bracketOverload {
				msg = fmt.Sprintf("overload-bracket call to %q has unsupported call arguments", parsedCallLabel(qualifier, name))
			}
			p.Diagnostics = append(p.Diagnostics, parsedCallDiagnostic(origin, argsCode, msg))
			return
		}
		id := p.nextCallExprID()
		call := CallExpr{
			ID: id, Scope: scope, Qualifier: qualifier, Name: name, Origin: origin,
			Arguments: arguments, Curry: curry,
		}
		p.recordCallExpr(call, node, nil)
	case *ast.TypeConstructorCall:
		if !site.bracketOverload {
			return
		}
		qualifier, name, ok := parsedTypeConstructorHead(node.TypeReference)
		origin := parsedFunctionOriginNode(node, p.SourceFiles)
		if !origin.Valid() {
			origin = fallbackOrigin
		}
		if !ok {
			p.Diagnostics = append(p.Diagnostics, parsedCallDiagnostic(origin, "OVERLOAD_CALL_HEAD_UNSUPPORTED",
				"type constructor call has unsupported type reference"))
			return
		}
		id := p.nextCallExprID()
		call := CallExpr{ID: id, Scope: scope, Qualifier: qualifier, Name: name, Origin: origin}
		if !p.recordCallExpr(call, nil, node) {
			return
		}
	}
}

func parsedCallDiagnostic(origin Origin, code, message string) Diagnostic {
	return Diagnostic{Severity: SeverityError, Code: code, Message: message, Origin: origin}
}

func parsedCallLabel(qualifier, name string) string {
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
		memberName := parsedBareName(node.Member)
		if memberName == "" {
			return "", "", false
		}
		// Owner-scoped calls (Type.anyName, including the conventional "new") use a
		// TypeIdentifier/TypeReference receiver; value-qualified calls use a bare-name object.
		if typeOwner, ok := parsedCallTypeOwnerQualifier(node.Object); ok {
			return typeOwner, memberName, true
		}
		qualifier = parsedBareName(node.Object)
		name = memberName
		return qualifier, name, qualifier != "" && name != ""
	}
	return "", "", false
}

func parsedCallArgumentsContainNestedCall(args *ast.FunctionArguments) bool {
	if args == nil {
		return false
	}
	var scan func(ast.Expression) bool
	scan = func(expr ast.Expression) bool {
		if expr == nil {
			return false
		}
		if _, ok := expr.(*ast.FunctionCall); ok {
			return true
		}
		switch node := expr.(type) {
		case *ast.AddSubExpression:
			return scan(node.Left) || scan(node.Right)
		case *ast.MulDivExpression:
			return scan(node.Left) || scan(node.Right)
		case *ast.UnaryExpression:
			return scan(node.Expression)
		case *ast.MemberAccess:
			if object, ok := node.Object.(ast.Expression); ok {
				return scan(object)
			}
		case *ast.TupleLiteral:
			for _, member := range node.Members {
				if member != nil && scan(member.Value) {
					return true
				}
			}
		case *ast.TypeComparison:
			return scan(node.Left)
		}
		return false
	}
	if args.Args != nil {
		for _, arg := range args.Args.Args {
			if arg != nil && scan(arg.Expr) {
				return true
			}
		}
	}
	if args.LabeledArgs != nil {
		for _, arg := range args.LabeledArgs.Args {
			if arg != nil && arg.Argument != nil && scan(arg.Argument.Expr) {
				return true
			}
		}
	}
	return false
}

// parsedCallTypeOwnerQualifier is CallExpr.Qualifier for Type.member (or
// Module.Type.member). Compiler-generated default constructors are named "new";
// call-site recording does not treat that name specially.
func parsedCallTypeOwnerQualifier(obj ast.Node) (typeOwner string, ok bool) {
	switch receiver := obj.(type) {
	case *ast.TypeIdentifier:
		if receiver != nil && receiver.Name != "" {
			return receiver.Name, true
		}
	case *ast.TypeReference:
		if receiver != nil {
			_, name, headOK := parsedTypeConstructorHead(receiver)
			if headOK && name != "" {
				return name, true
			}
		}
	}
	return "", false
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

func walkParsedCallSites(node ast.Node, visit func(parsedCallSite)) {
	if node == nil {
		return
	}
	// Blocks implement Expression, but calls live in statements or the trailing
	// block expression; walk the body instead of as a leaf expr.
	if block, ok := node.(*ast.Block); ok {
		walkParsedBlockCallSites(block, visit)
		return
	}
	if expr, ok := node.(ast.Expression); ok {
		walkParsedCallExpression(expr, visit)
		return
	}
	switch node := node.(type) {
	case *ast.Assignment:
		if node.Right != nil {
			walkParsedCallExpression(node.Right, visit)
		}
	case *ast.CompoundAssignment:
		if node.Right != nil {
			walkParsedCallExpression(node.Right, visit)
		}
	case *ast.ReturnExpression:
		if node.Expression != nil {
			walkParsedCallExpression(node.Expression, visit)
		}
	}
}

func walkParsedBlockCallSites(block *ast.Block, visit func(parsedCallSite)) {
	if block == nil || block.Body == nil {
		return
	}
	for _, stmt := range block.Body.Statements {
		walkParsedCallSites(stmt, visit)
	}
	if block.Body.Expression != nil {
		walkParsedCallExpression(block.Body.Expression, visit)
	}
}

func walkParsedCallExpression(expr ast.Expression, visit func(parsedCallSite)) {
	if expr == nil {
		return
	}
	switch node := expr.(type) {
	case *ast.FunctionCall:
		bracketed := node.ParameterTypes != nil && len(node.ParameterTypes.Parameters) != 0
		visit(parsedCallSite{expr: node, bracketOverload: bracketed})
		walkParsedCallExpression(node.Function, visit)
		if node.Arguments != nil {
			if node.Arguments.Args != nil {
				for _, arg := range node.Arguments.Args.Args {
					if arg != nil {
						walkParsedCallExpression(arg.Expr, visit)
					}
				}
			}
			if node.Arguments.LabeledArgs != nil {
				for _, arg := range node.Arguments.LabeledArgs.Args {
					if arg != nil && arg.Argument != nil {
						walkParsedCallExpression(arg.Argument.Expr, visit)
					}
				}
			}
		}
	case *ast.TypeConstructorCall:
		if node.ParameterTypes != nil && len(node.ParameterTypes.Parameters) != 0 {
			visit(parsedCallSite{expr: node, bracketOverload: true})
		}
	case *ast.MemberAccess:
		if object, ok := node.Object.(ast.Expression); ok {
			walkParsedCallExpression(object, visit)
		}
	case *ast.TupleLiteral:
		for _, member := range node.Members {
			if member != nil && member.Value != nil {
				walkParsedCallExpression(member.Value, visit)
			}
		}
	case *ast.AddSubExpression:
		walkParsedCallExpression(node.Left, visit)
		walkParsedCallExpression(node.Right, visit)
	case *ast.MulDivExpression:
		walkParsedCallExpression(node.Left, visit)
		walkParsedCallExpression(node.Right, visit)
	case *ast.UnaryExpression:
		walkParsedCallExpression(node.Expression, visit)
	case *ast.ReturnExpression:
		if node.Expression != nil {
			walkParsedCallExpression(node.Expression, visit)
		}
	}
}
