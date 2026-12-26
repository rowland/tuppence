package ir

import "github.com/rowland/tuppence/tup/ast"

// Use the same concrete argument probes for T(...) and T.new(...).
// Brackets on a type head are generic arguments, not overload selectors.
func (p IndexedProgram) concreteCallHead(scope ScopeID, expr ast.Expression) (CallExpr, *ast.FunctionArguments, bool) {
	call := CallExpr{Scope: scope}
	switch node := expr.(type) {
	case *ast.FunctionCall:
		call.Origin = parsedFunctionOriginNode(node, p.SourceFiles)
		q, n, ok := parsedCallExpressionHead(node.Function)
		call.Qualifier, call.Name = q, n
		return call, node.Arguments, ok
	case *ast.TypeConstructorCall:
		q, n, ok := parsedTypeConstructorHead(node.TypeReference)
		if !ok || q != "" || node.ParameterTypes != nil || node.FunctionBlock != nil {
			break
		}
		call.Qualifier, call.Name, call.Shorthand = n, "new", true
		call.Origin = parsedFunctionOriginNode(node, p.SourceFiles)
		if !call.Origin.Valid() {
			call.Origin = parsedFunctionOriginNode(node.TypeReference, p.SourceFiles)
		}
		if _, ok := p.constructorTarget(call); ok {
			return call, node.Arguments, true
		}
	}
	return call, nil, false
}

func (p IndexedProgram) constructorTarget(call CallExpr) (Type, bool) {
	if call.Qualifier == "" || call.Name != "new" {
		return Type{}, false
	}
	typ, ok := p.findType(p.callConstructorType(call))
	return typ, ok && (typ.Representation.Valid() || typ.Kind == TypeTuple && typ.DefaultConstructor.Valid() && typ.Template == nil && typ.Application == nil)
}

func (p IndexedProgram) constructorDiagnostic(call CallExpr, reason string) Diagnostic {
	code := "TUPLE_CONSTRUCTOR_ARGUMENTS"
	if t, ok := p.constructorTarget(call); ok && t.Representation.Valid() {
		code = "STORAGE_CONSTRUCTOR_ARGUMENTS"
	}
	return parsedCallDiagnostic(call.Origin, code, callLabel(call)+": "+reason)
}

// Normalize both concrete constructor spellings before lowering any arguments.
// Type arguments stay on generic type heads; selectors stay on explicit new.
func (p *IndexedProgram) recordConcreteConstructor(scope ScopeID, site parsedCallSite, enclosing FunctionID, genericBody bool) bool {
	if node, ok := site.expr.(*ast.FunctionCall); ok && node.FunctionBlock != nil {
		return false
	}
	call, args, ok := p.concreteCallHead(scope, site.expr)
	if !ok {
		return false
	}
	if binder := site.integerBinder; binder != "" && !site.bracketOverload {
		n, function := site.expr.(*ast.FunctionCall)
		if _, shadow := site.locals[binder]; !shadow && function && parsedConstructorBinder(n.Function) == binder {
			call.Qualifier, call.Name, call.Shorthand = "Int", "new", call.Qualifier == ""
		}
	}
	target, ok := p.constructorTarget(call)
	if !ok {
		return false
	}
	if !genericBody && p.recordArrayCall(call, site, enclosing, args) {
		return true
	}
	if node, ok := site.expr.(*ast.FunctionCall); ok && site.bracketOverload {
		if d := applyASTCallSiteSelectors(*p, scope, node, p.SourceFiles, &call); d != nil {
			p.Diagnostics = append(p.Diagnostics, *d)
			return true
		}
	}
	call.ID = p.nextCallExprID()
	ordinaryStorage := !genericBody && target.Representation.Valid()
	if !ordinaryStorage && !site.transferValue {
		call.Arguments, call.Curry, ok = lowerArguments(args, func(expr ast.Expression) (CallArgument, bool) {
			return p.parsedCallArgumentFromExpression(scope, call.Origin, expr, enclosing)
		})
	} else {
		operands := p.ordinaryCallOperands(scope, call.Origin, enclosing, site, args, false, 0)
		call.Arguments, call.Curry, call.LocalTemplates, ok = operands.arguments, operands.curry, operands.uses, operands.ok
	}
	if !ok {
		if ordinaryStorage {
			before := len(p.Diagnostics)
			visitArgumentExpressions(args, func(e ast.Expression) { p.diagnoseFold(e, site.templates) })
			if len(p.Diagnostics) > before {
				return true
			}
		}
		p.Diagnostics = append(p.Diagnostics, p.constructorDiagnostic(call, "expected complete constructor arguments"))
		return true
	}
	if site.transferValue && p.suspendOpenArgument(site, call.Arguments) {
		return true
	}
	handled := p.recordConstructorCall(call, enclosing, site)
	empty := target.DefaultConstructor.Valid() && len(target.Elements) == 0 && len(call.Arguments) == 0
	if site.recorded != nil && (p.checkedScalar(target.ID) || empty || target.IsError || site.transferValue) && len(p.Calls) > 0 && p.Calls[len(p.Calls)-1].ID == call.ID {
		*site.recorded = call.ID
	}
	return handled
}

func (p *IndexedProgram) recordConstructorCall(call CallExpr, enclosing FunctionID, site parsedCallSite) bool {
	trial := p.constructorProbe()
	if typ, ok := p.constructorTarget(call); ok && typ.Representation.Valid() && len(call.Arguments) == 1 && call.Arguments[0].Literal.Valid() {
		trial.ensureStorageConstructor(typ.ID)
	}
	// Materialize literal providers for user-defined new overloads as well as
	// the generated field constructor. Other factories are not candidates.
	for pos := range p.visibleFunctions(call) {
		fn := p.functionAt(pos)
		decl, ok := p.findDeclaration(fn.Declaration)
		if !ok || decl.Name != "new" || fn.Generic || !callMatchesOverloadSelectorPrefix(call, fn) {
			continue
		}
		mapCallArgumentSlots(call, fn.Parameters, func(arg CallArgument, i int) bool {
			if arg.Literal.Valid() {
				trial.ensureStorageConstructor(fn.Parameters[i].Type)
			}
			return true
		})
	}
	result := trial.FindCallCandidatesWithResolution(call)
	if len(result.Functions) == 0 && result.OverloadAmbiguity == nil && len(result.RequirementFailures) == 0 {
		p.Diagnostics = append(p.Diagnostics, p.constructorDiagnostic(call, "no matching constructor"))
		return true
	}
	if (site.direct || site.result) && !call.Curry && len(result.Functions) == 1 {
		selected, _ := trial.findFunction(result.Functions[0])
		owner, _ := trial.findFunction(enclosing)
		// A checked region can have a different result from its enclosing function.
		if site.frame != nil && site.frame.ID == enclosing {
			owner = *site.frame
		}
		expected, _ := trial.findType(owner.Result)
		if !selected.Generic && selected.Result.Valid() && owner.Result.Valid() && owner.Result != selected.Result && (expected.Kind == TypeNominal || expected.Kind == TypeArray || owner.DeclaredArrayUnion || expected.Kind == TypeTuple && expected.DefaultConstructor.Valid()) {
			p.Diagnostics = append(p.Diagnostics, p.constructorDiagnostic(call, "constructor does not match result type"))
			return true
		}
	}
	trial.recordCallExpr(call, nil, nil)
	p.publishProbe(trial)
	return true
}
