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
	structured   *parsedStructuredTupleBody
	logicalSlots []uint32
	unsupported  Diagnostic
}

type parsedStructuredTupleBody struct {
	members          []parsedTupleBodyMember
	logicalSlots     []uint32
	numericLabels    bool
	identifierLabels bool
	memberLabels     []string
}

type parsedTupleBodyMember struct {
	ref     *parsedValueBodyReference
	literal *tupleBodyLiteral
	nested  *parsedStructuredTupleBody
}

type tupleBodyLiteral struct {
	argument CallArgument
	text     string
	origin   Origin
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
	if ok {
		return body, true
	}
	return parsedStructuredPositionalTupleBodyReference(fn, owner, files)
}

func parsedStructuredPositionalTupleBodyReference(fn *ast.FunctionDeclaration, owner Origin, files SourceFileTable) (parsedPositionalTupleBody, bool) {
	expr, _, ok := statementFreeBodyExpression(fn)
	if !ok {
		return parsedPositionalTupleBody{}, false
	}
	structured, ok := parseStructuredTupleLiteral(expr, fn, owner, files)
	if !ok || !structuredTupleBodyNeedsStructuredLowering(structured) {
		return parsedPositionalTupleBody{}, false
	}
	return parsedPositionalTupleBody{structured: &structured}, true
}

func structuredBodyHasNested(body parsedStructuredTupleBody) bool {
	for _, member := range body.members {
		if member.nested != nil {
			return true
		}
	}
	return false
}

func structuredTupleBodyNeedsStructuredLowering(body parsedStructuredTupleBody) bool {
	for _, member := range body.members {
		if member.nested != nil || member.literal != nil {
			return true
		}
	}
	return body.identifierLabels
}

func parseStructuredTupleLiteral(expr ast.Node, fn *ast.FunctionDeclaration, owner Origin, files SourceFileTable) (parsedStructuredTupleBody, bool) {
	tuple, ok := expr.(*ast.TupleLiteral)
	if !ok || tuple == nil {
		return parsedStructuredTupleBody{}, false
	}
	n := len(tuple.Members)
	if n == 0 {
		return parsedStructuredTupleBody{}, false
	}
	bySlot := make([]parsedTupleBodyMember, n)
	sourceOrder := make([]parsedTupleBodyMember, n)
	logical := make([]uint32, n)
	seen := make([]bool, n)
	numericSeen := false
	identifierSeen := false
	memberLabels := make([]string, n)
	positional := 0
	for i, member := range tuple.Members {
		if member == nil {
			return parsedStructuredTupleBody{}, false
		}
		hasIdentifier := member.Label != nil
		hasNumeric := member.NumericLabel != ""
		if hasIdentifier && hasNumeric {
			return parsedStructuredTupleBody{}, false
		}
		if hasIdentifier {
			if numericSeen {
				return parsedStructuredTupleBody{}, false
			}
			identifierSeen = true
			memberLabels[i] = member.Label.Name
		} else if hasNumeric {
			if identifierSeen {
				return parsedStructuredTupleBody{}, false
			}
			numericSeen = true
		} else if identifierSeen || numericSeen {
			return parsedStructuredTupleBody{}, false
		}
		parsed, ok := parseTupleBodyMemberValue(member.Value, fn, owner, files)
		if !ok {
			return parsedStructuredTupleBody{}, false
		}
		if identifierSeen {
			if member.Label == nil {
				return parsedStructuredTupleBody{}, false
			}
			sourceOrder[i] = parsed
			continue
		}
		if parsed.nested != nil && parsed.nested.numericLabels {
			numericSeen = true
		}
		slot, slotOK := parsedIntegerTupleSlot(member.NumericLabel, positional, n)
		if !slotOK || seen[slot] {
			return parsedStructuredTupleBody{}, false
		}
		if member.NumericLabel == "" {
			positional++
		}
		seen[slot] = true
		bySlot[slot] = parsed
		logical[slot] = uint32(i)
		sourceOrder[i] = parsed
	}
	if identifierSeen {
		return parsedStructuredTupleBody{
			members:          sourceOrder,
			identifierLabels: true,
			memberLabels:     memberLabels,
		}, true
	}
	if numericSeen {
		return parsedStructuredTupleBody{members: sourceOrder, logicalSlots: logical, numericLabels: true}, true
	}
	return parsedStructuredTupleBody{members: bySlot, numericLabels: false}, true
}

func parseTupleBodyMemberValue(expr ast.Node, fn *ast.FunctionDeclaration, owner Origin, files SourceFileTable) (parsedTupleBodyMember, bool) {
	if ref, ok := directValueReference(expr, fn, owner, files); ok {
		return parsedTupleBodyMember{ref: &ref}, true
	}
	if literal, ok := tupleBodyScalarLiteral(expr, fn, owner, files); ok {
		return parsedTupleBodyMember{literal: &literal}, true
	}
	if nested, ok := parseStructuredTupleLiteral(expr, fn, owner, files); ok {
		member := nested
		return parsedTupleBodyMember{nested: &member}, true
	}
	return parsedTupleBodyMember{}, false
}

func tupleBodyLiteralOwner(fn *ast.FunctionDeclaration, owner Origin, files SourceFileTable) Origin {
	fnOwner := parsedFunctionOriginNode(fn, files)
	if fnOwner.Valid() {
		return fnOwner
	}
	return owner
}

func tupleBodyScalarLiteral(expr ast.Node, fn *ast.FunctionDeclaration, owner Origin, files SourceFileTable) (tupleBodyLiteral, bool) {
	owner = tupleBodyLiteralOwner(fn, owner, files)
	switch literal := expr.(type) {
	case *ast.IntegerLiteral:
		if literal == nil {
			return tupleBodyLiteral{}, false
		}
		sign, _, magnitude, factsOK := integerLiteralFacts(literal.Value)
		if !factsOK || sign != IntegerLiteralSignPositive {
			return tupleBodyLiteral{}, false
		}
		origin := parsedFunctionOriginNode(literal, files)
		span := origin.Primary
		file, indexed := files.Find(span.File)
		if !indexed || file.Path != literal.Pos().Filename || file.Path != fn.Pos().Filename ||
			!owner.Primary.contains(span) || span.Start <= owner.Primary.Start || span.End >= owner.Primary.End {
			return tupleBodyLiteral{}, false
		}
		return tupleBodyLiteral{
			argument: CallArgument{Literal: LiteralInteger, LiteralTemplate: true, LiteralApplicability: IntegerLiteralApplicabilityForMagnitude(magnitude)},
			text:     literal.Value,
			origin:   origin,
		}, true
	case *ast.StringLiteral:
		if literal == nil {
			return tupleBodyLiteral{}, false
		}
		decoded, decodedOK := decodeStringLiteral(literal.Value)
		if !decodedOK || decoded != literal.StringValue {
			return tupleBodyLiteral{}, false
		}
		origin := parsedFunctionOriginNode(literal, files)
		span := origin.Primary
		file, indexed := files.Find(span.File)
		if !indexed || file.Path != literal.Pos().Filename || file.Path != fn.Pos().Filename ||
			!owner.Primary.contains(span) || span.Start <= owner.Primary.Start || span.End >= owner.Primary.End {
			return tupleBodyLiteral{}, false
		}
		return tupleBodyLiteral{
			argument: CallArgument{Literal: LiteralString, LiteralTemplate: true},
			text:     literal.Value,
			origin:   origin,
		}, true
	}
	return tupleBodyLiteral{}, false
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
	if len(bodies) == 0 {
		return
	}
	// Only scope rows grow here. Keep identity positions on a private copy,
	// not a Query: speculative scopes can disappear and their rows be reused.
	batch := *p
	batch.index = nil
	batch.bodyRows = &bodyPositions{
		declarations: positions(p.Declarations, func(d Declaration) DeclID { return d.ID }),
		functions:    positions(p.Functions, func(f Function) FunctionID { return f.ID }),
		scopes:       positions(p.Scopes, func(s Scope) ScopeID { return s.ID }),
	}
	batch.lowerDirectBodies(bodies)
	p.Scopes, p.Expressions, p.Diagnostics = batch.Scopes, batch.Expressions, batch.Diagnostics
}

type bodyPositions struct {
	declarations map[DeclID]int
	functions    map[FunctionID]int
	scopes       map[ScopeID]int
}

func (p *IndexedProgram) lowerDirectBodies(bodies []parsedValueBodyReference) {
	nextScope, nextExpr := p.nextBodyIDs()
	for _, body := range bodies {
		fn := &p.Functions[body.function]
		scope, ok := p.addFunctionBodyScope(fn, &nextScope)
		if !ok {
			continue
		}
		p.bodyRows.scopes[scope.ID] = len(p.Scopes) - 1
		expr, diag, built := p.buildBodyValueReference(scope, body, nextExpr)
		if diag != nil {
			p.Diagnostics = append(p.Diagnostics, *diag)
		}
		if !built {
			delete(p.bodyRows.scopes, scope.ID)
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
	if c := decl.EmptyConstructor; c != nil {
		return c.Result == slot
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

func (p *IndexedProgram) lowerStructuredPositionalTupleBody(index int, structured *parsedStructuredTupleBody, nextScope *ScopeID, nextExpr *ExprID) {
	fn := &p.Functions[index]
	if structured == nil || fn.BodyReference.Valid() {
		return
	}
	result, found := p.Types.Find(fn.Result)
	if !found || result.Kind != TypeTuple || len(result.Elements) != len(structured.members) {
		return
	}
	// Identifier-labeled bodies require a named result tuple; numeric labels work on positional results.
	if structured.identifierLabels && result.ElementNames == nil {
		return
	}
	scope, ok := p.addFunctionBodyScope(fn, nextScope)
	if !ok {
		return
	}
	// A later member can fail after earlier literals acquired constructors.
	trial := p.constructorProbe()
	trial.Expressions = slices.Clip(p.Expressions)
	body, exprCount, ok := trial.lowerStructuredTupleBody(scope, structured, result.Elements, result.ElementNames, *nextExpr)
	if !ok {
		p.Diagnostics = trial.Diagnostics
		p.Scopes = p.Scopes[:len(p.Scopes)-1]
		return
	}
	*nextExpr += ExprID(exprCount)
	trial.Functions[index].BodyTuple = &body
	p.publishProbe(trial)
}

// lowerStructuredWholeSlotNestedRef accepts ((ref), ...) when ref fills an entire
// tuple slot (for example an integer-tuple export in one inner grouping).
func (p *IndexedProgram) lowerStructuredWholeSlotNestedRef(scope Scope, inner *parsedStructuredTupleBody, slot TypeID, nextExpr ExprID) (ExprID, int, bool) {
	if inner == nil || len(inner.members) != 1 || inner.members[0].nested != nil || inner.members[0].literal != nil || inner.members[0].ref == nil {
		return 0, 0, false
	}
	expr, diag, built := p.buildBodyValueReference(scope, *inner.members[0].ref, nextExpr)
	if diag != nil {
		p.Diagnostics = append(p.Diagnostics, *diag)
	}
	if !built || !p.tupleMemberFitsSlot(scope.ID, expr.Declaration, slot) {
		return 0, 0, false
	}
	p.Expressions = append(p.Expressions, expr)
	return expr.ID, 1, true
}

func logicalSlotsFromIdentifierLabels(memberLabels []string, elementNames []string) ([]uint32, bool) {
	if elementNames == nil {
		return nil, true
	}
	if len(memberLabels) != len(elementNames) {
		return nil, false
	}
	logical := make([]uint32, len(elementNames))
	seen := make([]bool, len(memberLabels))
	for logicalIdx, wantName := range elementNames {
		found := false
		for sourceIdx, label := range memberLabels {
			if label == wantName {
				logical[logicalIdx] = uint32(sourceIdx)
				seen[sourceIdx] = true
				found = true
				break
			}
		}
		if !found {
			return nil, false
		}
	}
	for _, used := range seen {
		if !used {
			return nil, false
		}
	}
	return logical, true
}

func structuredBodyLogicalSlots(structured *parsedStructuredTupleBody, elementNames []string) ([]uint32, bool) {
	if structured == nil {
		return nil, false
	}
	if structured.identifierLabels {
		return logicalSlotsFromIdentifierLabels(structured.memberLabels, elementNames)
	}
	return structured.logicalSlots, true
}

func (p *IndexedProgram) lowerStructuredTupleBody(scope Scope, structured *parsedStructuredTupleBody, slotTypes []TypeID, slotElementNames []string, nextExpr ExprID) (TupleBody, int, bool) {
	if structured == nil || len(structured.members) != len(slotTypes) {
		return TupleBody{}, 0, false
	}
	if structured.identifierLabels && slotElementNames == nil {
		return TupleBody{}, 0, false
	}
	logicalSlots, ok := structuredBodyLogicalSlots(structured, slotElementNames)
	if !ok {
		return TupleBody{}, 0, false
	}
	n := len(structured.members)
	members := make([]ExprID, n)
	nested := make([]*TupleBody, n)
	exprCount := 0
	current := nextExpr
	for logical := range slotTypes {
		source := logical
		if logicalSlots != nil {
			source = int(logicalSlots[logical])
		}
		if source < 0 || source >= n {
			return TupleBody{}, 0, false
		}
		member := structured.members[source]
		slot := slotTypes[logical]
		switch {
		case member.nested != nil:
			if whole, count, ok := p.lowerStructuredWholeSlotNestedRef(scope, member.nested, slot, current); ok {
				members[source] = whole
				exprCount += count
				current += ExprID(count)
				break
			}
			slotType, ok := p.Types.Find(slot)
			if !ok || slotType.Kind != TypeTuple {
				return TupleBody{}, 0, false
			}
			inner, count, ok := p.lowerStructuredTupleBody(scope, member.nested, slotType.Elements, slotType.ElementNames, current)
			if !ok {
				return TupleBody{}, 0, false
			}
			nested[source] = &inner
			exprCount += count
			current += ExprID(count)
		case member.literal != nil:
			expr, ok := p.buildTupleBodyLiteral(scope, *member.literal, slot, current)
			if !ok {
				return TupleBody{}, 0, false
			}
			p.Expressions = append(p.Expressions, expr)
			members[source] = expr.ID
			exprCount++
			current++
		case member.ref != nil:
			expr, diag, built := p.buildBodyValueReference(scope, *member.ref, current)
			if diag != nil {
				p.Diagnostics = append(p.Diagnostics, *diag)
			}
			if !built || !p.tupleMemberFitsSlot(scope.ID, expr.Declaration, slot) {
				return TupleBody{}, 0, false
			}
			p.Expressions = append(p.Expressions, expr)
			members[source] = expr.ID
			exprCount++
			current++
		default:
			return TupleBody{}, 0, false
		}
	}
	if !slices.ContainsFunc(nested, func(b *TupleBody) bool { return b != nil }) {
		nested = nil
	}
	return TupleBody{Members: members, Nested: nested, LogicalSlots: logicalSlots}, exprCount, true
}

func (p *IndexedProgram) tupleBodyLiteralConstructor(scope ScopeID, literal tupleBodyLiteral, resolved TypeID) (FunctionID, bool) {
	p.ensureStorageConstructor(resolved)
	if constructor, ok := p.defaultLiteralConstructor(CallExpr{Scope: scope}, literal.argument, resolved); ok {
		return constructor, true
	}
	typ, ok := p.Types.Find(resolved)
	if !ok || !typ.DefaultConstructor.Valid() {
		return 0, false
	}
	fn, ok := p.functionByDeclaration(typ.DefaultConstructor)
	if !ok {
		return 0, false
	}
	return fn.ID, true
}

func (p *IndexedProgram) buildTupleBodyLiteralReference(scope Scope, literal tupleBodyLiteral, resolved TypeID, constructor FunctionID, id ExprID) (ReferenceExpr, bool) {
	expr := ReferenceExpr{
		ID:                   id,
		Scope:                scope.ID,
		Literal:              literal.argument.Literal,
		LiteralText:          literal.text,
		LiteralTemplate:      true,
		LiteralApplicability: literal.argument.LiteralApplicability,
		LiteralNegated:       literal.argument.LiteralNegated,
		ResolvedType:         resolved,
		Constructor:          constructor,
		Adaptation:           AdaptLiteral,
		Origin:               literal.origin,
	}
	if literal.argument.Literal == LiteralString {
		decoded, ok := decodeStringLiteral(literal.text)
		if !ok {
			return ReferenceExpr{}, false
		}
		expr.LiteralValue = decoded
	}
	if !expr.Valid() {
		return ReferenceExpr{}, false
	}
	return expr, true
}

func (p *IndexedProgram) buildTupleBodyLiteral(scope Scope, literal tupleBodyLiteral, slot TypeID, id ExprID) (ReferenceExpr, bool) {
	resolved, ok := p.defaultLiteralType(scope.ID, literal.argument)
	if !ok {
		return ReferenceExpr{}, false
	}
	if resolved != slot {
		return p.buildTupleBodyLiteralUnrestricted(scope, literal, resolved, id)
	}
	constructor, ok := p.tupleBodyLiteralConstructor(scope.ID, literal, resolved)
	if !ok {
		return ReferenceExpr{}, false
	}
	return p.buildTupleBodyLiteralReference(scope, literal, resolved, constructor, id)
}

func (p *IndexedProgram) buildTupleBodyLiteralUnrestricted(scope Scope, literal tupleBodyLiteral, resolved TypeID, id ExprID) (ReferenceExpr, bool) {
	constructor, ok := p.tupleBodyLiteralConstructor(scope.ID, literal, resolved)
	if !ok {
		return ReferenceExpr{}, false
	}
	return p.buildTupleBodyLiteralReference(scope, literal, resolved, constructor, id)
}

func (p *IndexedProgram) reconcileParsedPositionalTupleBodies(parsed map[ModuleID]*ast.Module) {
	if p == nil || len(parsed) == 0 {
		return
	}
	// The fallback historically selected the first overload in table order,
	// before checking its body. Do not skip ahead to a more convenient peer.
	decls := positions(p.Declarations, func(d Declaration) DeclID { return d.ID })
	first := make(map[scopedFunctionName]int, len(p.Functions))
	for i := range p.Functions {
		d, ok := row(p.Declarations, decls, p.Functions[i].Declaration)
		if !ok || d.Kind != DeclFunction {
			continue
		}
		key := scopedFunctionName{d.Scope, d.Name}
		if _, found := first[key]; !found {
			first[key] = i
		}
	}
	var missed []parsedPositionalTupleBody
	for _, module := range p.Modules {
		syntax := parsed[module.ID]
		if syntax == nil {
			continue
		}
		rootScope := ScopeID(module.ID)
		for _, item := range syntax.TopLevelItems {
			declaration, exported := parsedModuleFunction(item)
			if declaration == nil || exported || declaration.LHS == nil || declaration.LHS.Name == nil {
				continue
			}
			idx, ok := first[scopedFunctionName{rootScope, declaration.LHS.Name.Name}]
			if !ok {
				continue
			}
			irFn := &p.Functions[idx]
			if irFn.Generic || irFn.BodyTuple != nil || irFn.BodyReference.Valid() {
				continue
			}
			owner := parsedFunctionOriginNode(declaration, p.SourceFiles)
			tuple, ok := parsedPositionalTupleBodyReference(declaration, owner, p.SourceFiles)
			if !ok {
				continue
			}
			tuple.function = idx
			missed = append(missed, tuple)
		}
	}
	if len(missed) != 0 {
		p.lowerParsedPositionalTupleBodies(missed)
	}
}

func (p *IndexedProgram) lowerParsedPositionalTupleBodies(bodies []parsedPositionalTupleBody) {
	nextScope, nextExpr := p.nextBodyIDs()
	for _, body := range bodies {
		fn := &p.Functions[body.function]
		if body.structured != nil {
			p.lowerStructuredPositionalTupleBody(body.function, body.structured, &nextScope, &nextExpr)
			continue
		}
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
			expr, diag, built := p.buildBodyValueReference(scope, member, nextExpr)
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
			if failed && p.declaredPositionalTupleConstructorMatch(scope.ID, result, exprs, body.logicalSlots) {
				failed = false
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
	decl, ok := p.findDeclaration(fn.Declaration)
	if !ok {
		return Scope{}, false
	}
	parent, ok := p.findScope(decl.Scope)
	if !ok {
		return Scope{}, false
	}
	for {
		if _, used := p.findScope(*nextScope); !used {
			break
		}
		*nextScope++
	}
	return p.appendFunctionBodyScope(fn, parent, nextScope), true
}

func (p *IndexedProgram) appendFunctionBodyScope(fn *Function, parent Scope, nextScope *ScopeID) Scope {
	scope := Scope{ID: *nextScope, Parent: parent.ID, Module: parent.Module, Kind: ScopeFunction, Origin: fn.Origin, Function: fn.ID}
	p.Scopes = append(p.Scopes, scope)
	*nextScope++
	return scope
}

func (p *IndexedProgram) buildBodyValueReference(scope Scope, body parsedValueBodyReference, id ExprID) (ReferenceExpr, *Diagnostic, bool) {
	target, ok := p.resolveBodyValue(scope, body.qualifier, body.importPath, body.name)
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

func (p IndexedProgram) resolveBodyValue(scope Scope, qualifier, importPath, name string) (DeclID, bool) {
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
	decl, _ := p.findDeclaration(id)
	return id, decl.hasSupportedValueTemplate()
}
