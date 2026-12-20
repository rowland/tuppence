package ir

import "github.com/rowland/tuppence/tup/ast"

// Publish the new value only after walking its RHS with the old bindings.
// A producer fixes the type of a new mutable series. A replacement must
// match its root even when the replacement is never read.
func (p *IndexedProgram) installLocal(w localWrite, body *ast.BlockBody, index int, fn Function, scope ScopeID, locals localBindings, diagnostics []Diagnostic, computed templateEnvironment) {
	bind, name, old := w.bind, w.name, w.old
	// Permission is lexical even when value typing awaits specialization.
	if fn.Generic {
		locals.install(w, localBinding{mutable: bind.Mut || old.mutable})
		return
	}
	rhs := locals[parsedBareName(bind.Right)]
	node := bind.Right
	_, isCall := node.(*ast.FunctionCall)
	_, construction := node.(*ast.TypeConstructorCall)
	at := parsedFunctionOriginNode(bind.Right, p.SourceFiles)
	deferred := w.deferred(rhs)
	// A failed first definition still shadows outer names. A failed update
	// leaves the previous version visible.
	fail := func() {
		if !w.seen {
			locals[name] = localBinding{failed: true, mutable: bind.Mut}
		}
	}
	if deferred {
		for _, d := range diagnostics {
			if d.Severity == SeverityError {
				fail()
				return
			}
		}
	}
	if shift := p.arrayShift(fn.ID, locals, w.arrayScope, node); shift != nil {
		trial := p.arrayProbe()
		builder := arrayBuilder{owner: fn, p: &trial, scope: scope, cache: arrayConstructors{}, add: trial.callBodyAllocator()}
		id, init, d := builder.buildShift(shift, locals, w.arrayScope)
		if d != nil {
			p.Diagnostics = append(p.Diagnostics, *d)
			fail()
			return
		}
		if w.seen || bind.Mut {
			p.Diagnostics = append(p.Diagnostics, parsedCallDiagnostic(at, "ARRAY_REBIND_UNSUPPORTED", "array shifts require an immutable binding"))
			fail()
			return
		}
		trial.bindArray(fn.ID, ArrayLocal{Type: id, Init: *init})
		p.publishProbe(trial)
		locals[name] = localBinding{source: node, callDependent: true}
		return
	}
	if !isCall && !construction {
		next, code := locals.transition(w, rhs)
		if code != "" {
			if deferred {
				p.Diagnostics = append(p.Diagnostics, parsedCallDiagnostic(at, code, arrayBindingMessage(code)))
			}
			return
		}
		// Non-call-dependent constructions were checked at declaration time.
		if deferred && next.mutable && next.source != nil {
			builder := arrayBuilder{owner: fn, p: p, scope: scope, cache: arrayConstructors{}}
			if d := builder.bindMutable(next, body, index); d != nil {
				p.Diagnostics = append(p.Diagnostics, *d)
				fail()
				return
			}
		}
		locals.install(w, next)
		return
	}
	// Share the initializer probe with scalar discovery. A known scalar
	// result remains useful for diagnostics even in an incomplete body.
	result, ok := p.nestedCallArgument(scope, node, computed != nil)
	if computed != nil && ok && result.FromCall.Valid() && p.checkedNestedResult(scope, result.Type) {
		computed[name] = localTemplate{owner: fn.ID, computed: result.Type, producer: result.FromCall, producerSpan: at.Primary}
	}
	typ, found := p.Types.Find(result.Type)
	if !ok || !found || typ.Kind != TypeArray || w.seen && old.source == nil {
		if old.source != nil {
			p.Diagnostics = append(p.Diagnostics, parsedCallDiagnostic(at, "ARRAY_TYPE_MISMATCH", "expected a compatible array call result"))
		} else if !w.seen {
			locals[name] = localBinding{mutable: bind.Mut}
		}
		return
	}
	next := localBinding{source: node, mutable: bind.Mut || old.mutable, root: old.root, callDependent: true}
	local := ArrayLocal{Type: result.Type, Producer: result.FromCall, CallSite: at.Primary}
	if old.mutable {
		local.MutableRoot = parsedFunctionOriginNode(old.root, p.SourceFiles).Primary.Start
		owner, _ := p.Functions.Find(fn.ID)
		root := owner.arrayRoot(local.MutableRoot)
		if root == nil || !p.sameArrayShape(root.Type, result.Type) {
			p.Diagnostics = append(p.Diagnostics, parsedCallDiagnostic(at, "ARRAY_TYPE_MISMATCH", "call result does not match the original array type"))
			return
		}
	} else if bind.Mut {
		next.root = node
		local.MutableRoot = at.Primary.Start
	}
	p.bindArray(fn.ID, local)
	locals[name] = next
}

func (p *IndexedProgram) returnArrayCallLocal(fn Function, locals localBindings, expr ast.Expression) {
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
	if local.TemplateUse != (Span{}) || a.Origin.Valid() || a.Length != 0 || a.Fill || a.Generator != nil || a.Shift != nil || len(a.Elements) != 0 {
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
func (l localBindings) failedCallArgument(args *ast.FunctionArguments) bool {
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
