package ir

import "github.com/rowland/tuppence/tup/ast"

// Publish the new value only after walking its RHS with the old bindings.
// A producer fixes the type of a new mutable series. A replacement must
// match its root even when the replacement is never read.
func (p *IndexedProgram) observeCallLocal(stmt ast.Statement, body *ast.BlockBody, index int, fn Function, scope ScopeID, locals arrayLocals, diagnostics []Diagnostic, computed templateEnvironment) bool {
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
	rhs := locals[parsedBareName(bind.Right)]
	node, isCall := bind.Right.(*ast.FunctionCall)
	if !isCall && !old.callDependent && !rhs.callDependent {
		return false
	}
	at := parsedFunctionOriginNode(bind.Right, p.SourceFiles)
	fail := func(code string) bool {
		p.Diagnostics = append(p.Diagnostics, parsedCallDiagnostic(at, code, arrayBindingMessage(code)))
		return true
	}
	if old.source != nil && !old.mutable {
		return fail("ARRAY_IMMUTABLE")
	}
	if old.mutable && bind.Mut {
		return fail("ARRAY_MUT_REDECLARED")
	}
	for _, d := range diagnostics {
		if d.Severity == SeverityError {
			locals[name] = arrayBinding{failed: true}
			return true
		}
	}
	if !isCall {
		def, code := locals.transition(bind, name, old, rhs, seen)
		if code != "" {
			return fail(code)
		}
		if def.mutable {
			builder := arrayBuilder{owner: fn, p: p, scope: scope, cache: arrayConstructors{}}
			if d := builder.bindMutable(def, body, index); d != nil {
				p.Diagnostics = append(p.Diagnostics, *d)
				locals[name] = arrayBinding{failed: true}
			}
		}
		return true
	}
	if seen && !old.mutable {
		return false
	}
	// Share the initializer probe with scalar discovery. Only a direct,
	// immutable operation in the complete prefix can introduce a typed local.
	result, ok := p.nestedCallArgument(scope, node, computed != nil)
	if computed != nil && ok && result.FromCall.Valid() && p.checkedScalar(result.Type) {
		computed[name] = localTemplate{owner: fn.ID, computed: result.Type}
	}
	typ, found := p.Types.Find(result.Type)
	if !ok || !found || typ.Kind != TypeArray {
		if old.mutable {
			p.Diagnostics = append(p.Diagnostics, parsedCallDiagnostic(at, "ARRAY_TYPE_MISMATCH", "expected a compatible array call result"))
			return true
		}
		return false
	}
	next := arrayBinding{source: node, mutable: bind.Mut || old.mutable, root: old.root, callDependent: true}
	local := ArrayLocal{Type: result.Type, Producer: result.FromCall, CallSite: at.Primary}
	if old.mutable {
		local.MutableRoot = parsedFunctionOriginNode(old.root, p.SourceFiles).Primary.Start
		owner, _ := p.Functions.Find(fn.ID)
		root := owner.arrayRoot(local.MutableRoot)
		if root == nil || !p.sameArrayShape(root.Type, result.Type) {
			p.Diagnostics = append(p.Diagnostics, parsedCallDiagnostic(at, "ARRAY_TYPE_MISMATCH", "call result does not match the original array type"))
			return true
		}
	} else if bind.Mut {
		next.root = node
		local.MutableRoot = at.Primary.Start
	}
	p.bindArray(fn.ID, local)
	locals[name] = next
	return true
}

func (p *IndexedProgram) returnArrayCallLocal(fn Function, locals arrayLocals, expr ast.Expression) {
	binding := locals[parsedBareName(expr)]
	if !binding.callDependent || binding.source == nil {
		return
	}
	at := parsedFunctionOriginNode(binding.source, p.SourceFiles)
	if d := p.returnBoundArray(fn, at); d != nil {
		p.Diagnostics = append(p.Diagnostics, *d)
	}
}

func (p IndexedProgram) validArrayProducer(owner Function, local ArrayLocal, scope ScopeID) bool {
	a := local.Init
	if local.TemplateUse != (Span{}) || a.Origin.Valid() || a.Length != 0 || a.Fill || a.Generator != nil || len(a.Elements) != 0 {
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
