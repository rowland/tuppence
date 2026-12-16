package ir

import "github.com/rowland/tuppence/tup/ast"

// A call initializer is known only after its children and overloads have
// been checked. Unlike a literal, it cannot be reconstructed at a later use.
func (p *IndexedProgram) observeArrayCallLocal(stmt ast.Node, fn Function, scope ScopeID, locals arrayLocals, diagnostics []Diagnostic) bool {
	bind, ok := stmt.(*ast.Assignment)
	if !ok || fn.Generic {
		return false
	}
	lhs, ok := bind.Left.(*ast.OrdinalAssignmentLHS)
	if !ok || len(lhs.Identifiers) != 1 || lhs.RestOperator != nil {
		return false
	}
	name := lhs.Identifiers[0].Name
	if name == "" || name == "_" || namedParameterIndex(fn.Parameters, name) >= 0 {
		return false
	}
	old, seen := locals[name]
	if _, isCall := old.source.(*ast.FunctionCall); isCall && !old.mutable {
		at := parsedFunctionOriginNode(bind.Right, p.SourceFiles)
		p.Diagnostics = append(p.Diagnostics, parsedCallDiagnostic(at, "ARRAY_IMMUTABLE", "cannot reassign an immutable array binding"))
		return true
	}
	node, ok := bind.Right.(*ast.FunctionCall)
	if !ok || seen || bind.Mut {
		return false
	}
	for _, d := range diagnostics {
		if d.Severity == SeverityError {
			locals[name] = arrayBinding{failed: true}
			return true
		}
	}
	result, ok := p.nestedArrayArgument(scope, node)
	if !ok {
		return false
	}
	typ, ok := p.Types.Find(result.Type)
	if !ok || typ.Kind != TypeArray {
		return false
	}
	at := parsedFunctionOriginNode(node, p.SourceFiles)
	p.bindArray(fn.ID, ArrayLocal{Type: result.Type, Producer: result.FromCall, CallSite: at.Primary})
	locals[name] = arrayBinding{source: node}
	return true
}

func (p *IndexedProgram) returnArrayCallLocal(fn Function, locals arrayLocals, expr ast.Expression) {
	if ret, ok := expr.(*ast.ReturnExpression); ok {
		expr = ret.Expression
	}
	node, ok := locals[parsedBareName(expr)].source.(*ast.FunctionCall)
	if !ok {
		return
	}
	at := parsedFunctionOriginNode(node, p.SourceFiles)
	if d := p.returnBoundArray(fn, at); d != nil {
		p.Diagnostics = append(p.Diagnostics, *d)
	}
}

func (p IndexedProgram) validArrayProducer(owner Function, local ArrayLocal, scope ScopeID) bool {
	a := local.Init
	if local.MutableRoot != 0 || local.TemplateUse != (Span{}) || a.Origin.Valid() || a.Length != 0 || a.Fill || a.Generator != nil || len(a.Elements) != 0 {
		return false
	}
	if inner, ok := p.functionBodyScope(owner.ID); ok {
		scope = inner
	}
	call, ok := p.Calls.Find(local.Producer)
	if !ok || call.Scope != scope || call.Origin.Primary != local.CallSite {
		return false
	}
	result, ok := p.arrayCallResult(call)
	t, found := p.Types.Find(result)
	return ok && found && t.Kind == TypeArray && local.Type == result
}

// Suppress only the secondary unsupported-argument error from reading a
// diagnosed producer. Other diagnostics from the call remain intact.
func (l arrayLocals) failedCallArgument(args *ast.FunctionArguments) bool {
	if len(l) == 0 || args == nil {
		return false
	}
	failed := false
	lowerArguments(args, func(e ast.Expression) (CallArgument, bool) {
		if l[parsedBareName(e)].failed {
			failed = true
		}
		return CallArgument{}, true
	})
	return failed
}
