package ir

import (
	"fmt"
	"slices"

	"github.com/rowland/tuppence/tup/ast"
	"github.com/rowland/tuppence/tup/tok"
)

type parsedValueBodyReference struct {
	function          int // Index in the installed function table.
	qualifier         string
	qualifierOrigin   Origin
	importPath        string
	importPathLiteral string
	importOrigin      Origin
	name              string
	origin            Origin
}

type parsedPositionalTupleBody struct {
	function     int
	members      []parsedValueBodyReference
	logicalSlots []uint32
	unsupported  Diagnostic
}

func parsedDirectValueBodyReference(fn *ast.FunctionDeclaration, owner Origin, files SourceFileTable) (parsedValueBodyReference, bool) {
	expr, returned, ok := statementFreeBodyExpression(fn)
	if !ok {
		return parsedValueBodyReference{}, false
	}
	ref, ok := directValueReference(expr, fn, owner, files)
	if !ok || !matchesDirectValueBodyTokens(fn.Body, ref.origin.Primary, ref.qualifier, ref.importPath, ref.name, returned) {
		return parsedValueBodyReference{}, false
	}
	return ref, true
}

func parsedPositionalTupleBodyReference(fn *ast.FunctionDeclaration, owner Origin, files SourceFileTable) (parsedPositionalTupleBody, bool) {
	body, ok := parsedTupleBodyReference(fn, owner, files, false)
	return body, ok
}

func parsedNumericTupleBodyReference(fn *ast.FunctionDeclaration, owner Origin, files SourceFileTable) (parsedPositionalTupleBody, bool) {
	return parsedTupleBodyReference(fn, owner, files, true)
}

func parsedTupleBodyReference(fn *ast.FunctionDeclaration, owner Origin, files SourceFileTable, numeric bool) (parsedPositionalTupleBody, bool) {
	expr, returned, ok := statementFreeBodyExpression(fn)
	if !ok {
		return parsedPositionalTupleBody{}, false
	}
	tuple, ok := expr.(*ast.TupleLiteral)
	if !ok || tuple == nil {
		return parsedPositionalTupleBody{}, false
	}
	members := make([]parsedValueBodyReference, 0, len(tuple.Members))
	labels := make([]string, 0, len(tuple.Members))
	seen := make([]bool, len(tuple.Members))
	logical := make([]uint32, len(tuple.Members))
	numericSeen := false
	positional := 0
	var labeledMember *ast.TupleMember
	for i, member := range tuple.Members {
		if member == nil || member.Label != nil {
			return parsedPositionalTupleBody{}, false
		}
		slot, slotOK := parsedIntegerTupleSlot(member.NumericLabel, positional, len(tuple.Members))
		if !slotOK || seen[slot] {
			return parsedPositionalTupleBody{}, false
		}
		if member.NumericLabel == "" {
			if numericSeen {
				return parsedPositionalTupleBody{}, false
			}
			positional++
		} else {
			numericSeen = true
			if labeledMember == nil {
				labeledMember = member
			}
		}
		ref, ok := directValueReference(member.Value, fn, owner, files)
		if !ok {
			return parsedPositionalTupleBody{}, false
		}
		seen[slot] = true
		logical[slot] = uint32(i)
		members = append(members, ref)
		labels = append(labels, member.NumericLabel)
	}
	if numericSeen != numeric || !matchesTupleBodyTokens(fn.Body, members, labels, returned) {
		return parsedPositionalTupleBody{}, false
	}
	body := parsedPositionalTupleBody{members: members}
	if numeric {
		body.logicalSlots = logical
		body.unsupported = Diagnostic{Severity: SeverityError, Code: "NUMERIC_TUPLE_UNSUPPORTED", Message: "numeric tuple literal lowering is not supported", Origin: numericTupleMemberOrigin(tuple, labeledMember, fn, files)}
	}
	return body, true
}

func statementFreeBodyExpression(fn *ast.FunctionDeclaration) (ast.Node, bool, bool) {
	if fn == nil || fn.Body == nil || fn.Body.Source != fn.Source || fn.Body.Body == nil || len(fn.Body.Body.Statements) != 0 {
		return nil, false, false
	}
	expr := fn.Body.Body.Expression
	ret, returned := expr.(*ast.ReturnExpression)
	if returned {
		expr = ret.Expression
	}
	return expr, returned, true
}

func directValueReference(expr ast.Node, fn *ast.FunctionDeclaration, owner Origin, files SourceFileTable) (parsedValueBodyReference, bool) {
	var qualifier, importPath, importPathLiteral, name string
	importOrigin := Origin{}
	memberExpr := expr
	switch expr := expr.(type) {
	case *ast.FunctionIdentifier:
		name = expr.Name
	case *ast.Identifier:
		name = expr.Name
	case *ast.MemberAccess:
		var ok bool
		qualifier, ok = directValueIdentifier(expr.Object)
		if !ok {
			if imported, importedOK := expr.Object.(*ast.ImportExpression); importedOK && imported.Path != nil {
				importPath = imported.Path.StringValue
				importPathLiteral = imported.Path.StringValue
				importOrigin = parsedFunctionOriginNode(imported.Path, files)
				ok = importPath != ""
			}
		}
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
		file.Path != fn.Pos().Filename || !owner.Primary.contains(span) || span.Start <= owner.Primary.Start || span.End >= owner.Primary.End {
		return parsedValueBodyReference{}, false
	}
	return parsedValueBodyReference{qualifier: qualifier, qualifierOrigin: qualifierOrigin, importPath: importPath, importPathLiteral: importPathLiteral, importOrigin: importOrigin, name: name, origin: origin}, true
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

func matchesTupleBodyTokens(block *ast.Block, members []parsedValueBodyReference, labels []string, returned bool) bool {
	if block == nil || block.Source == nil || block.StartOffset < 0 || block.Length <= 0 {
		return false
	}
	start := int(block.StartOffset)
	end := start + int(block.Length)
	if end > len(block.Source.Contents) {
		return false
	}
	next := blockTokens(block.Source.Contents[start:end], block.Source.Filename)
	if next().Type != tok.TokOpenBrace || (returned && next().Type != tok.TokKwReturn) || next().Type != tok.TokOpenParen {
		return false
	}
	for i, member := range members {
		if i > 0 && next().Type != tok.TokComma {
			return false
		}
		label := ""
		if i < len(labels) {
			label = labels[i]
		}
		if label != "" {
			token := next()
			if token.Type != tok.TokDecLit || token.Invalid || token.Value() != label || next().Type != tok.TokColon {
				return false
			}
		}
		if !consumeDirectValueTokens(next, member, start) {
			return false
		}
	}
	tail := next()
	if len(members) > 0 && tail.Type == tok.TokComma {
		tail = next()
	}
	if tail.Type != tok.TokCloseParen {
		return false
	}
	tail = next()
	for tail.Type == tok.TokSemiColon {
		tail = next()
	}
	return tail.Type == tok.TokCloseBrace && next().Type == tok.TokEOF
}

func consumeDirectValueTokens(next func() tok.Token, member parsedValueBodyReference, blockStart int) bool {
	ident := next()
	depth := 0
	for ident.Type == tok.TokOpenParen {
		depth++
		ident = next()
	}
	if member.importPath != "" {
		if ident.Type != tok.TokKwImport || next().Type != tok.TokOpenParen || next().Type != tok.TokStrLit || next().Type != tok.TokCloseParen || next().Type != tok.TokDot {
			return false
		}
		ident = next()
	} else if ident.Invalid || (ident.Type != tok.TokID && ident.Type != tok.TokFuncID) || (member.qualifier == "" && ident.Value() != member.name) {
		return false
	}
	if member.qualifier != "" {
		if ident.Value() != member.qualifier || next().Type != tok.TokDot {
			return false
		}
		ident = next()
		if ident.Invalid || (ident.Type != tok.TokID && ident.Type != tok.TokFuncID) {
			return false
		}
	}
	span := member.origin.Primary
	if uint32(blockStart+int(ident.Offset)) != span.Start || uint32(blockStart+int(ident.Offset+ident.Length)) != span.End || ident.Value() != member.name {
		return false
	}
	for ; depth > 0; depth-- {
		if next().Type != tok.TokCloseParen {
			return false
		}
	}
	return true
}

func blockTokens(contents []byte, filename string) func() tok.Token {
	lexer := tok.NewTokenizer(contents, filename)
	return func() tok.Token {
		for token := lexer.Next(); ; token = lexer.Next() {
			if token.Type != tok.TokComment && token.Type != tok.TokEOL {
				return token
			}
		}
	}
}

func matchesDirectValueBodyTokens(block *ast.Block, span Span, qualifier, importPath, name string, returned bool) bool {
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
	if importPath != "" {
		if ident.Type != tok.TokKwImport || next().Type != tok.TokOpenParen || next().Type != tok.TokStrLit || next().Type != tok.TokCloseParen || next().Type != tok.TokDot {
			return false
		}
		ident = next()
	} else if ident.Invalid || (ident.Type != tok.TokID && ident.Type != tok.TokFuncID) || (qualifier == "" && ident.Value() != name) {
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
	nextScope, nextExpr := p.nextBodyIDs()
	for _, body := range bodies {
		fn := &p.Functions[body.function]
		scope, ok := p.addFunctionBodyScope(fn, &nextScope)
		if !ok {
			continue
		}
		expr, diag, built := p.buildImportedBodyReference(scope, body, nextExpr)
		if diag != nil {
			p.Diagnostics = append(p.Diagnostics, *diag)
		}
		if !built {
			p.Scopes = p.Scopes[:len(p.Scopes)-1]
			continue
		}
		p.Expressions = append(p.Expressions, expr)
		fn.BodyReference = expr.ID
		nextExpr++
	}
}

func anonymousPositionalTupleTypeID(types TypeTable, elements []TypeID) (TypeID, bool) {
	for _, existing := range types {
		if existing.Kind != TypeTuple || existing.ElementNames != nil || existing.Declaration.Valid() || existing.DefaultConstructor.Valid() {
			continue
		}
		if slices.Equal(existing.Elements, elements) {
			return existing.ID, true
		}
	}
	return 0, false
}

// integerTupleExportTypeID is the anonymous positional tuple type for an
// exported integer-labeled tuple: one Int per logical slot, in slot order.
func (p *IndexedProgram) integerTupleExportTypeID(scope ScopeID, tuple *IntegerTupleTemplate) (TypeID, bool) {
	if tuple == nil || len(tuple.SourceMembers) == 0 || len(tuple.LogicalSlots) != len(tuple.SourceMembers) {
		return 0, false
	}
	intType, ok := p.defaultLiteralType(scope, CallArgument{Literal: LiteralInteger})
	if !ok {
		return 0, false
	}
	elements := make([]TypeID, len(tuple.LogicalSlots))
	for i := range elements {
		elements[i] = intType
	}
	return anonymousPositionalTupleTypeID(p.Types, elements)
}

// tupleMemberFitsSlot reports whether a direct literal template belongs in a
// logical result slot. Integer, float, and string templates take the type
// that an unconstrained literal of that kind resolves to at the use site.
// (1: right, 0: left) therefore fits the same slots as (left, right).
// Integer-tuple exports match when their anonymous tuple type equals the slot.
func (p *IndexedProgram) tupleMemberFitsSlot(scope ScopeID, declaration DeclID, slot TypeID) bool {
	decl, ok := p.Declarations.Find(declaration)
	if !ok {
		return false
	}
	if tuple := decl.IntegerTuple; tuple != nil {
		exportType, ok := p.integerTupleExportTypeID(scope, tuple)
		return ok && exportType == slot
	}
	var kind LiteralKind
	switch {
	case decl.IntegerLiteral != nil:
		kind = LiteralInteger
	case decl.FloatLiteral != nil:
		kind = LiteralFloat
	case decl.StringLiteral != nil:
		kind = LiteralString
	default:
		return false
	}
	resolved, ok := p.defaultLiteralType(scope, CallArgument{Literal: kind})
	return ok && resolved == slot
}

func (p *IndexedProgram) lowerParsedPositionalTupleBodies(bodies []parsedPositionalTupleBody) {
	nextScope, nextExpr := p.nextBodyIDs()
	for _, body := range bodies {
		fn := &p.Functions[body.function]
		result, found := p.Types.Find(fn.Result)
		if !found || result.Kind != TypeTuple || len(result.Elements) != len(body.members) || fn.BodyReference.Valid() {
			if body.unsupported.Code != "" {
				p.Diagnostics = append(p.Diagnostics, body.unsupported)
				orderNumericTupleDiagnostics(p.Diagnostics)
			}
			continue
		}
		scope, ok := p.addFunctionBodyScope(fn, &nextScope)
		if !ok {
			continue
		}
		exprs := make([]ReferenceExpr, 0, len(body.members))
		failed := false
		for _, member := range body.members {
			expr, diag, built := p.buildImportedBodyReference(scope, member, nextExpr)
			if diag != nil {
				p.Diagnostics = append(p.Diagnostics, *diag)
			}
			if !built {
				failed = true
				break
			}
			exprs = append(exprs, expr)
			nextExpr++
		}
		if !failed {
			for slot := range result.Elements {
				source := slot
				if body.logicalSlots != nil {
					source = int(body.logicalSlots[slot])
				}
				if source < 0 || source >= len(exprs) || !p.tupleMemberFitsSlot(scope.ID, exprs[source].Declaration, result.Elements[slot]) {
					failed = true
					break
				}
			}
		}
		if failed {
			p.Scopes = p.Scopes[:len(p.Scopes)-1]
			nextExpr -= ExprID(len(exprs))
			if body.unsupported.Code != "" {
				p.Diagnostics = append(p.Diagnostics, body.unsupported)
				orderNumericTupleDiagnostics(p.Diagnostics)
			}
			continue
		}
		p.Expressions = append(p.Expressions, exprs...)
		ids := make([]ExprID, len(exprs))
		for i := range exprs {
			ids[i] = exprs[i].ID
		}
		fn.BodyTuple = &TupleBody{Members: ids, LogicalSlots: body.logicalSlots}
	}
}

func (p *IndexedProgram) nextBodyIDs() (ScopeID, ExprID) {
	var nextScope ScopeID = 1
	var nextExpr ExprID = 1
	for _, expr := range p.Expressions {
		nextExpr = max(nextExpr, expr.ID+1)
	}
	return nextScope, nextExpr
}

func (p *IndexedProgram) addFunctionBodyScope(fn *Function, nextScope *ScopeID) (Scope, bool) {
	decl, ok := p.Declarations.Find(fn.Declaration)
	if !ok {
		return Scope{}, false
	}
	parent, ok := p.Scopes.Find(decl.Scope)
	if !ok {
		return Scope{}, false
	}
	for {
		if _, used := p.Scopes.Find(*nextScope); !used {
			break
		}
		*nextScope++
	}
	scope := Scope{ID: *nextScope, Parent: parent.ID, Module: parent.Module, Kind: ScopeFunction, Origin: fn.Origin, Function: fn.ID}
	p.Scopes = append(p.Scopes, scope)
	*nextScope++
	return scope, true
}

func (p *IndexedProgram) buildImportedBodyReference(scope Scope, body parsedValueBodyReference, id ExprID) (ReferenceExpr, *Diagnostic, bool) {
	target, ok := p.resolveImportedBodyValue(scope, body.qualifier, body.importPath, body.name)
	importModule := p.qualifiedImportTarget(scope.ID, body.qualifier)
	var importBinding BindingID
	var importOrigin Origin
	if binding, found := p.qualifiedImportBinding(scope.ID, body.qualifier); found {
		importBinding = binding.ID
		importOrigin = binding.Origin
	}
	if body.importPath != "" {
		importModule, ok = p.Modules.ResolveImport(scope.Module, body.importPath, p.ModuleResolution)
		importOrigin = body.importOrigin
		importBinding = 0
		if ok && importModule == scope.Module {
			diag := Diagnostic{Severity: SeverityError, Code: "IMPORT_SELF", Message: fmt.Sprintf("module cannot import itself: %q", body.importPath), Origin: body.importOrigin, ImportPath: body.importPath}
			return ReferenceExpr{}, &diag, false
		}
	}
	expr := ReferenceExpr{ID: id, Scope: scope.ID, Declaration: target, Name: body.name, Qualifier: body.qualifier,
		ImportPath: body.importPath, ImportPathLiteral: body.importPathLiteral, QualifierOrigin: body.qualifierOrigin, ImportBinding: importBinding, ImportModule: importModule, ImportOrigin: importOrigin, Origin: body.origin}
	if !ok || !expr.Valid() {
		return ReferenceExpr{}, nil, false
	}
	return expr, nil, true
}

func (p IndexedProgram) resolveImportedBodyValue(scope Scope, qualifier, importPath, name string) (DeclID, bool) {
	if importPath != "" {
		target, ok := p.Modules.ResolveImport(scope.Module, importPath, p.ModuleResolution)
		if !ok || target == scope.Module {
			return 0, false
		}
		decl, ok := p.findExportedModuleValue(target, name)
		return decl.ID, ok && decl.hasSupportedValueTemplate()
	}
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
		if !ok || !decl.hasSupportedValueTemplate() {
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
	return id, ok && owner.Module != scope.Module && decl.hasSupportedValueTemplate()
}
