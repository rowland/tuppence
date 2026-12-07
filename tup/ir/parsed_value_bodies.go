package ir

import (
	"github.com/rowland/tuppence/tup/ast"
	"github.com/rowland/tuppence/tup/tok"
)

type parsedValueBodyReference struct {
	function        int // Index in the installed function table.
	qualifier       string
	qualifierOrigin Origin
	name            string
	origin          Origin
}

func parsedDirectValueBodyReference(fn *ast.FunctionDeclaration, owner Origin, files SourceFileTable) (parsedValueBodyReference, bool) {
	if fn.Body == nil || fn.Body.Source != fn.Source || fn.Body.Body == nil || len(fn.Body.Body.Statements) != 0 {
		return parsedValueBodyReference{}, false
	}
	expr := fn.Body.Body.Expression
	ret, returned := expr.(*ast.ReturnExpression)
	if returned {
		expr = ret.Expression
	}
	var qualifier, name string
	memberExpr := expr
	switch expr := expr.(type) {
	case *ast.FunctionIdentifier:
		name = expr.Name
	case *ast.Identifier:
		name = expr.Name
	case *ast.MemberAccess:
		var ok bool
		qualifier, ok = directValueIdentifier(expr.Object)
		member, memberOK := expr.Member.(*ast.Identifier)
		if !ok || !memberOK {
			return parsedValueBodyReference{}, false
		}
		name = member.Name
		memberExpr = member
	default:
		return parsedValueBodyReference{}, false
	}
	origin := parsedFunctionOriginNode(memberExpr, files)
	qualifierOrigin := Origin{}
	if qualifier != "" {
		qualifierOrigin = parsedFunctionOriginNode(expr.(*ast.MemberAccess).Object, files)
	}
	span := origin.Primary
	file, indexed := files.Find(span.File)
	if name == "" || name == "_" || qualifier == "_" || !indexed || file.Path != memberExpr.Pos().Filename ||
		file.Path != fn.Pos().Filename || !owner.Primary.contains(span) || span.Start <= owner.Primary.Start || span.End >= owner.Primary.End ||
		!matchesDirectValueBodyTokens(fn.Body, span, qualifier, name, returned) {
		return parsedValueBodyReference{}, false
	}
	return parsedValueBodyReference{qualifier: qualifier, qualifierOrigin: qualifierOrigin, name: name, origin: origin}, true
}

// Check the original block tokens: a direct reference permits only balanced
// grouping around the identifier, not other parenthesized expressions.
func directValueIdentifier(node ast.Node) (string, bool) {
	switch node := node.(type) {
	case *ast.Identifier:
		return node.Name, true
	case *ast.FunctionIdentifier:
		return node.Name, true
	default:
		return "", false
	}
}

func matchesDirectValueBodyTokens(block *ast.Block, span Span, qualifier, name string, returned bool) bool {
	if block.Source == nil || block.StartOffset < 0 || block.Length <= 0 {
		return false
	}
	start := int(block.StartOffset)
	end := start + int(block.Length)
	if end > len(block.Source.Contents) || span.Start <= uint32(start) || span.End >= uint32(end) {
		return false
	}
	lexer := tok.NewTokenizer(block.Source.Contents[start:end], block.Source.Filename)
	next := func() tok.Token {
		for token := lexer.Next(); ; token = lexer.Next() {
			if token.Type != tok.TokComment && token.Type != tok.TokEOL {
				return token
			}
		}
	}
	if next().Type != tok.TokOpenBrace || (returned && next().Type != tok.TokKwReturn) {
		return false
	}
	ident := next()
	depth := 0
	for ident.Type == tok.TokOpenParen {
		depth++
		ident = next()
	}
	if ident.Invalid || (ident.Type != tok.TokID && ident.Type != tok.TokFuncID) ||
		(qualifier == "" && ident.Value() != name) {
		return false
	}
	if qualifier != "" {
		if ident.Value() != qualifier || next().Type != tok.TokDot {
			return false
		}
		ident = next()
		if ident.Invalid || (ident.Type != tok.TokID && ident.Type != tok.TokFuncID) {
			return false
		}
	}
	if uint32(start+int(ident.Offset)) != span.Start || uint32(start+int(ident.Offset+ident.Length)) != span.End || ident.Value() != name {
		return false
	}
	tail := next()
	for ; depth > 0; depth-- {
		if tail.Type != tok.TokCloseParen {
			return false
		}
		tail = next()
	}
	for tail.Type == tok.TokSemiColon {
		tail = next()
	}
	return tail.Type == tok.TokCloseBrace && next().Type == tok.TokEOF
}

// Only successful uses acquire a body scope and expression. Bodies with locals
// aren't candidates: their full value environment has not been indexed.
func (p *IndexedProgram) lowerParsedValueBodyReferences(bodies []parsedValueBodyReference) {
	var nextScope ScopeID = 1
	var nextExpr ExprID = 1
	for _, expr := range p.Expressions {
		nextExpr = max(nextExpr, expr.ID+1)
	}
	for _, body := range bodies {
		fn := &p.Functions[body.function]
		decl, _ := p.Declarations.Find(fn.Declaration)
		parent, _ := p.Scopes.Find(decl.Scope)
		for {
			if _, used := p.Scopes.Find(nextScope); !used {
				break
			}
			nextScope++
		}
		scope := Scope{ID: nextScope, Parent: parent.ID, Module: parent.Module, Kind: ScopeFunction,
			Origin: fn.Origin, Function: fn.ID}
		p.Scopes = append(p.Scopes, scope)
		target, ok := p.resolveImportedBodyValue(scope, body.qualifier, body.name)
		importModule := p.qualifiedImportTarget(scope.ID, body.qualifier)
		var importBinding BindingID
		var importOrigin Origin
		if binding, found := p.qualifiedImportBinding(scope.ID, body.qualifier); found {
			importBinding = binding.ID
			importOrigin = binding.Origin
		}
		expr := ReferenceExpr{ID: nextExpr, Scope: scope.ID, Declaration: target, Name: body.name, Qualifier: body.qualifier,
			QualifierOrigin: body.qualifierOrigin, ImportBinding: importBinding, ImportModule: importModule, ImportOrigin: importOrigin, Origin: body.origin}
		if !ok || !expr.Valid() {
			p.Scopes = p.Scopes[:len(p.Scopes)-1]
			continue
		}
		p.Expressions = append(p.Expressions, expr)
		fn.BodyReference = expr.ID
		nextScope++
		nextExpr++
	}
}

func (p IndexedProgram) resolveImportedBodyValue(scope Scope, qualifier, name string) (DeclID, bool) {
	if qualifier != "" {
		if fn, ok := p.bodyScopeFunction(scope); ok && namedParameterIndex(fn.Parameters, qualifier) >= 0 {
			return 0, false
		}
		if _, blocked := p.ResolveValueReference(scope.ID, qualifier); blocked {
			return 0, false
		}
		target := p.qualifiedImportTarget(scope.ID, qualifier)
		if !target.Valid() {
			return 0, false
		}
		decl, ok := p.findExportedModuleValue(target, name)
		if !ok || decl.IntegerLiteral == nil {
			return 0, false
		}
		return decl.ID, true
	}
	id, ok := p.ResolveValueReference(scope.ID, name)
	if !ok {
		return 0, false
	}
	decl, _ := p.Declarations.Find(id)
	owner, ok := p.Scopes.Find(decl.Scope)
	return id, ok && owner.Module != scope.Module && decl.IntegerLiteral != nil
}
