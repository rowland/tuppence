package ir

import "strings"

func (p *IndexedProgram) lowerTupleReturnsToConstructorCalls() {
	for i := range p.Functions {
		p.lowerTupleReturnToConstructorCall(&p.Functions[i])
	}
}

func (p *IndexedProgram) lowerTupleReturnToConstructorCall(fn *Function) {
	if fn == nil || fn.BodyTuple == nil || fn.BodyCall.Valid() {
		return
	}
	result, ok := p.Types.Find(fn.Result)
	if !ok || result.Kind != TypeTuple || !p.resultTypeSupportsConstructorLowering(result) {
		return
	}
	bodyScope, ok := p.functionBodyScope(fn.ID)
	if !ok {
		return
	}
	if !p.lowerNestedTupleBodyConstructorCalls(fn.BodyTuple, result.Elements, bodyScope) {
		return
	}
	arguments, ok := p.tupleReturnCallArgumentsForResult(*fn.BodyTuple, result)
	if !ok {
		return
	}
	qualifier, ok := p.typeConstructorQualifier(result)
	if !ok {
		return
	}
	const ctorName = "new"
	id := p.nextCallExprID()
	call := CallExpr{
		ID:        id,
		Scope:     bodyScope,
		Qualifier: qualifier,
		Name:      ctorName,
		Arguments: arguments,
		Origin:    fn.Origin,
	}
	if !call.Valid() {
		return
	}
	candidates := p.FindCallCandidates(call)
	if len(candidates) != 1 {
		return
	}
	if !p.recordCallExpr(call, nil, nil) {
		return
	}
	fn.BodyCall = id
	fn.BodyConstructor = candidates[0]
}

func (p *IndexedProgram) lowerNestedTupleBodyConstructorCalls(body *TupleBody, slotTypes []TypeID, bodyScope ScopeID) bool {
	if body == nil || len(slotTypes) == 0 {
		return body != nil && len(slotTypes) == 0
	}
	if body.Nested != nil {
		if body.NestedCall == nil {
			body.NestedCall = make([]ExprID, len(body.Members))
		}
		for i, slot := range slotTypes {
			source := i
			if body.LogicalSlots != nil {
				source = int(body.LogicalSlots[i])
			}
			if source < 0 || source >= len(body.Nested) || body.Nested[source] == nil {
				continue
			}
			if body.NestedCall[source].Valid() {
				continue
			}
			slotType, ok := p.Types.Find(slot)
			if !ok || slotType.Kind != TypeTuple || !p.resultTypeSupportsConstructorLowering(slotType) {
				return false
			}
			nested := body.Nested[source]
			if !p.lowerNestedTupleBodyConstructorCalls(nested, slotType.Elements, bodyScope) {
				return false
			}
			arguments, ok := p.tupleReturnCallArgumentsForResult(*nested, slotType)
			if !ok {
				return false
			}
			qualifier, ok := p.typeConstructorQualifier(slotType)
			if !ok {
				return false
			}
			origin := fnOriginFromTupleBody(*p, nested)
			id := p.nextCallExprID()
			call := CallExpr{
				ID:        id,
				Scope:     bodyScope,
				Qualifier: qualifier,
				Name:      "new",
				Arguments: arguments,
				Origin:    origin,
			}
			if !call.Valid() {
				return false
			}
			if len(p.FindCallCandidates(call)) != 1 {
				return false
			}
			if !p.recordCallExpr(call, nil, nil) {
				return false
			}
			body.NestedCall[source] = id
		}
	}
	return true
}

func fnOriginFromTupleBody(p IndexedProgram, body *TupleBody) Origin {
	if body == nil {
		return Origin{}
	}
	for _, id := range body.Members {
		if !id.Valid() {
			continue
		}
		if expr, ok := p.Expressions.Find(id); ok && expr.Origin.Valid() {
			return expr.Origin
		}
	}
	if body.Nested != nil {
		for _, nested := range body.Nested {
			if nested == nil {
				continue
			}
			if origin := fnOriginFromTupleBody(p, nested); origin.Valid() {
				return origin
			}
		}
	}
	return Origin{}
}

func (p *IndexedProgram) functionBodyScope(function FunctionID) (ScopeID, bool) {
	if p.index != nil {
		match := p.index.bodyScopes[function]
		return match.id, match.unique
	}
	var found ScopeID
	count := 0
	for _, scope := range p.Scopes {
		if scope.Function == function && scope.Kind == ScopeFunction {
			found = scope.ID
			count++
		}
	}
	return found, count == 1
}

func (p IndexedProgram) resultTypeSupportsConstructorLowering(typ Type) bool {
	return typ.DefaultConstructor.Valid() || typ.Declaration.Valid()
}

func (p IndexedProgram) typeConstructorQualifier(typ Type) (string, bool) {
	if typ.Declaration.Valid() {
		owner, ok := p.Declarations.Find(typ.Declaration)
		return owner.Name, ok && owner.Kind == DeclType && owner.Name != ""
	}
	if !typ.DefaultConstructor.Valid() {
		return "", false
	}
	ctorDecl, ok := p.Declarations.Find(typ.DefaultConstructor)
	if !ok {
		return "", false
	}
	owner, ok := p.Declarations.Find(ctorDecl.OwnerType)
	return owner.Name, ok && owner.Kind == DeclType && owner.Name != ""
}

func (p *IndexedProgram) tupleReturnCallArgumentsForResult(body TupleBody, result Type) ([]CallArgument, bool) {
	return p.tupleReturnCallArguments(body, result.Elements, result.ElementNames)
}

func (p *IndexedProgram) tupleReturnCallArguments(body TupleBody, slotTypes []TypeID, elementNames []string) ([]CallArgument, bool) {
	if len(body.Members) != len(slotTypes) {
		return nil, false
	}
	arguments := make([]CallArgument, len(slotTypes))
	for i, slot := range slotTypes {
		source := i
		if body.LogicalSlots != nil {
			source = int(body.LogicalSlots[i])
		}
		if source < 0 || source >= len(body.Members) {
			return nil, false
		}
		if body.Nested != nil && source < len(body.Nested) && body.Nested[source] != nil {
			if body.NestedCall == nil || source >= len(body.NestedCall) || !body.NestedCall[source].Valid() {
				return nil, false
			}
			arg := CallArgument{Type: slot}
			if elementNames != nil && i < len(elementNames) {
				arg.Name = elementNames[i]
			}
			arguments[i] = arg
			continue
		}
		memberID := body.Members[source]
		if !memberID.Valid() {
			return nil, false
		}
		expr, found := p.Expressions.Find(memberID)
		if !found {
			return nil, false
		}
		arg, ok := p.expressionCallArgumentForConstructor(expr, slot)
		if !ok {
			return nil, false
		}
		if !arg.Literal.Valid() && elementNames != nil && i < len(elementNames) {
			arg.Name = elementNames[i]
		}
		arguments[i] = arg
	}
	return arguments, true
}

func (p IndexedProgram) declaredPositionalTupleConstructorMatch(scope ScopeID, result Type, exprs []ReferenceExpr, logicalSlots []uint32) bool {
	qualifier, ok := p.typeConstructorQualifier(result)
	if !ok || strings.HasPrefix(qualifier, "$tuple_") {
		return false
	}
	args, ok := p.tupleReturnArgumentsFromReferences(scope, result.Elements, result.ElementNames, exprs, logicalSlots)
	if !ok {
		return false
	}
	call := CallExpr{Scope: scope, Qualifier: qualifier, Name: "new", Arguments: args}
	return call.Valid() && len(p.FindCallCandidates(call)) == 1
}

func (p IndexedProgram) tupleReturnArgumentsFromReferences(scope ScopeID, slotTypes []TypeID, elementNames []string, exprs []ReferenceExpr, logicalSlots []uint32) ([]CallArgument, bool) {
	if len(exprs) != len(slotTypes) {
		return nil, false
	}
	arguments := make([]CallArgument, len(slotTypes))
	for i, slot := range slotTypes {
		source := i
		if logicalSlots != nil {
			source = int(logicalSlots[i])
		}
		if source < 0 || source >= len(exprs) {
			return nil, false
		}
		arg, ok := p.expressionCallArgumentForConstructor(exprs[source], slot)
		if !ok {
			return nil, false
		}
		if !arg.Literal.Valid() && elementNames != nil && i < len(elementNames) {
			arg.Name = elementNames[i]
		}
		arguments[i] = arg
	}
	return arguments, true
}

func (p IndexedProgram) expressionCallArgumentForConstructor(expr ReferenceExpr, slot TypeID) (CallArgument, bool) {
	if expr.Literal.Valid() {
		if !expr.Valid() {
			return CallArgument{}, false
		}
		return CallArgument{
			Literal:                  expr.Literal,
			LiteralTemplate:          expr.LiteralTemplate,
			LiteralAmbiguous:         expr.LiteralAmbiguous,
			LiteralOutOfIntegerRange: expr.LiteralOutOfRange,
			LiteralApplicability:     expr.LiteralApplicability,
			LiteralNegated:           expr.LiteralNegated,
		}, true
	}
	if expr.Name == "" {
		return CallArgument{}, false
	}
	return CallArgument{Type: slot}, true
}

func (p *IndexedProgram) nextCallExprID() ExprID {
	if x := p.index; x != nil {
		return x.next + ExprID(len(p.Calls)-x.baseCalls)
	}
	return p.scanNextCallExprID()
}

func (p IndexedProgram) scanNextCallExprID() ExprID {
	var next ExprID = 1
	for _, expr := range p.Expressions {
		next = max(next, expr.ID+1)
	}
	for _, call := range p.Calls {
		next = max(next, call.ID+1)
	}
	return next
}
