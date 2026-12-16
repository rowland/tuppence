package ir

import "github.com/rowland/tuppence/tup/ast"

// CallbackExpression uses the same typed postfix operations as pure array
// initializers. Names bind to block slots first, then to the enclosing
// function's parameters. Literals and operations retain provider identities.
type CallbackExpression struct {
	Owner      FunctionID
	Parameters []string
	Body       []ArrayStep
}

func (p *IndexedProgram) callbackChecker(call CallExpr, sig *CallableSignature, e *CallbackExpression) (generatorChecker, bool) {
	var g generatorChecker
	fn, ok := p.Functions.Find(e.Owner)
	if !ok || fn.Generic || !fn.Origin.Primary.contains(call.Origin.Primary) || len(e.Parameters) != len(sig.Parameters) {
		return g, false
	}
	decl, ok := p.Declarations.Find(fn.Declaration)
	if !ok {
		return g, false
	}
	scope := decl.Scope
	if body, found := p.functionBodyScope(fn.ID); found {
		scope = body
	}
	if scope != call.Scope {
		return g, false
	}
	bindings := make([]FunctionParameter, 0, len(e.Parameters)+len(fn.Parameters))
	for i, name := range e.Parameters {
		if name == "" || namedParameterIndex(bindings, name) >= 0 {
			return g, false
		}
		bindings = append(bindings, FunctionParameter{Name: name, Type: sig.Parameters[i].Type})
	}
	for _, outer := range fn.Parameters {
		if outer.Name != "" && namedParameterIndex(bindings, outer.Name) < 0 {
			bindings = append(bindings, FunctionParameter{Name: outer.Name, Type: outer.bindingType()})
		}
	}
	fn.Parameters = bindings
	g = generatorChecker{arrayBuilder: arrayBuilder{p: p, scope: scope, owner: fn, cache: arrayConstructors{}}, fn: fn}
	return g, true
}

func (p *IndexedProgram) callbackExpression(call CallExpr, owner FunctionID, names []string, expr ast.Expression, sig *CallableSignature) *CallbackExpression {
	e := &CallbackExpression{Owner: owner, Parameters: names}
	g, ok := p.callbackChecker(call, sig, e)
	if !ok {
		return nil
	}
	// Only the complete result receives contextual literal pressure. Operands
	// inside arithmetic use lexical defaults and ordinary operator lookup.
	if _, _, literal := arrayScalar(expr); literal {
		value, ok := g.element(expr, sig.Result, call.Origin)
		if !ok {
			return nil
		}
		e.Body = []ArrayStep{{Type: value.Type, Literal: &value}}
	} else if g.compile(expr, call.Origin, &e.Body) != sig.Result {
		return nil
	}
	return e
}
