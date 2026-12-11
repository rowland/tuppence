package ir

func (p *IndexedProgram) lowerTupleReturnsToConstructorCalls() {
	for i := range p.Functions {
		p.lowerTupleReturnToConstructorCall(&p.Functions[i])
	}
}

func (p *IndexedProgram) lowerTupleReturnToConstructorCall(fn *Function) {
	if fn == nil || fn.BodyTuple == nil || !fn.BodyConstructor.Valid() || fn.BodyCall.Valid() {
		return
	}
	if fn.BodyTuple.Nested != nil {
		return
	}
	ctor, ok := p.Functions.Find(fn.BodyConstructor)
	if !ok || !ctor.GeneratedConstructor {
		return
	}
	ctorDecl, ok := p.Declarations.Find(ctor.Declaration)
	if !ok {
		return
	}
	result, ok := p.Types.Find(fn.Result)
	if !ok || result.Kind != TypeTuple {
		return
	}
	bodyScope, ok := p.functionBodyScope(fn.ID)
	if !ok {
		return
	}
	arguments, ok := p.tupleReturnCallArguments(*fn.BodyTuple, result.Elements, ctor.Parameters)
	if !ok {
		return
	}
	qualifier, name := p.constructorCallName(result, ctorDecl)
	id := p.nextCallExprID()
	call := CallExpr{
		ID:        id,
		Scope:     bodyScope,
		Qualifier: qualifier,
		Name:      name,
		Arguments: arguments,
		Origin:    fn.Origin,
	}
	if !call.Valid() {
		return
	}
	p.Calls = append(p.Calls, call)
	fn.BodyCall = id
}

func (p *IndexedProgram) functionBodyScope(function FunctionID) (ScopeID, bool) {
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

func (p *IndexedProgram) constructorCallName(_ Type, ctorDecl Declaration) (qualifier, name string) {
	name = ctorDecl.Name
	if !ctorDecl.OwnerType.Valid() {
		return "", name
	}
	owner, ok := p.Declarations.Find(ctorDecl.OwnerType)
	if !ok || owner.Kind != DeclType || owner.Name == "" {
		return "", name
	}
	return owner.Name, name
}

func (p *IndexedProgram) tupleReturnCallArguments(body TupleBody, slotTypes []TypeID, parameters []FunctionParameter) ([]CallArgument, bool) {
	if len(body.Members) != len(slotTypes) || len(slotTypes) != len(parameters) {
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
		memberID := body.Members[source]
		if !memberID.Valid() {
			return nil, false
		}
		expr, found := p.Expressions.Find(memberID)
		if !found {
			return nil, false
		}
		arg, ok := p.expressionCallArgument(expr, slot)
		if !ok {
			return nil, false
		}
		if parameters[i].Name != "" {
			arg.Name = parameters[i].Name
		}
		arguments[i] = arg
	}
	return arguments, true
}

func (p IndexedProgram) expressionCallArgument(expr ReferenceExpr, slot TypeID) (CallArgument, bool) {
	if expr.Literal.Valid() {
		if !expr.ResolvedType.Valid() || expr.ResolvedType != slot {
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
	var next ExprID = 1
	for _, expr := range p.Expressions {
		next = max(next, expr.ID+1)
	}
	for _, call := range p.Calls {
		next = max(next, call.ID+1)
	}
	return next
}

