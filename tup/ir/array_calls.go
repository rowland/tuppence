package ir

import (
	"slices"

	"github.com/rowland/tuppence/tup/ast"
)

// ArrayOperand keeps construction evidence at the use, not on a shared
// template. A local literal's source span may precede the call.
type ArrayOperand struct {
	Owner     FunctionID
	Local     uint32 // Nonzero refers to one owner-local computation instead of Init.
	Init      *ArrayInit
	ShiftSite Span // Anchor the shift even when a same-type input is also visible.
}

func (l *ArrayLocal) operand(owner FunctionID) (TypeID, ArrayOperand) {
	a := ArrayOperand{Owner: owner, Local: l.site().Start}
	if l.Init.Shift != nil {
		a.ShiftSite = l.site()
	}
	return l.Type, a
}

func (p IndexedProgram) validArrayOperand(call CallExpr, arg CallArgument) bool {
	a := arg.Array
	fn, ok := p.findFunction(a.Owner)
	if !ok || fn.Generic || !fn.Origin.Primary.contains(call.Origin.Primary) {
		return false
	}
	decl, ok := p.findDeclaration(fn.Declaration)
	if !ok {
		return false
	}
	scope := decl.Scope
	if body, ok := p.functionBodyScope(fn.ID); ok {
		scope = body
	}
	if call.Scope != scope {
		return false
	}
	if a.Local != 0 {
		local := fn.arrayLocal(a.Local)
		if local != nil && local.Init.Shift != nil {
			if a.ShiftSite != local.site() || arg.Type != local.Type {
				return false
			}
		} else if a.ShiftSite != (Span{}) {
			return false
		}
		return local != nil && local.site().End <= call.Origin.Primary.Start && fn.visibleGuardOperand(local.site(), call.Origin.Primary) && p.sameArrayShape(local.Type, arg.Type) && a.Init == nil
	}
	if a.Init == nil || !fn.Origin.Primary.contains(a.Init.Origin.Primary) || !fn.visibleGuardOperand(a.Init.Origin.Primary, call.Origin.Primary) {
		return false
	}
	if a.Init.Shift != nil {
		if a.ShiftSite != a.Init.Origin.Primary || !call.Origin.Primary.contains(a.ShiftSite) {
			return false
		}
	} else if a.ShiftSite != (Span{}) {
		return false
	}
	t, ok := p.findType(arg.Type)
	return ok && p.validArraySource(fn, a.Init, t, scope)
}

func (l localBindings) source(e ast.Expression) ast.Expression {
	switch e.(type) {
	case *ast.ArrayLiteral, *ast.ArrayFunctionCall:
		return e
	}
	return l[parsedBareName(e)].source
}

func isGenerator(e ast.Expression) bool {
	switch a := e.(type) {
	case *ast.ArrayFunctionCall:
		return true
	case *ast.ArrayLiteral:
		return a.Initializer != nil
	}
	return false
}

// Never replay a computation at each use. Only literal trees are templates.
func templateArray(expr ast.Expression) bool {
	a, ok := expr.(*ast.ArrayLiteral)
	if !ok || a == nil || a.Initializer != nil {
		return false
	}
	for _, e := range a.Elements {
		if !templateElement(e) {
			return false
		}
	}
	return true
}

func templateElement(e ast.Expression) bool {
	switch value := e.(type) {
	case *ast.ArrayLiteral:
		return templateArray(value)
	case *ast.TupleLiteral:
		for _, m := range value.Members {
			if m == nil || !templateElement(m.Value) {
				return false
			}
		}
		return true
	default:
		_, _, ok := arrayScalar(e)
		return ok
	}
}

// Observe after visiting the RHS. During declaration checking an ordinary
// call has no recorded result yet. Defer its dependent names as well, so a
// later statement cannot accidentally reuse the pre-call value.
func (l localBindings) observe(stmt ast.Statement, owner Function) (localBinding, string) {
	if owner.Generic {
		return localBinding{}, "" // No concrete array context before specialization.
	}
	w := l.planWrite(stmt, owner)
	if w.name == "" {
		l.maskBreakout(stmt)
		return localBinding{}, ""
	}
	// A rejected write cannot supply array context. Let the body pass check
	// its RHS and diagnose it without aborting the signature batch here.
	if !w.allowed() {
		return localBinding{}, ""
	}
	next := l[parsedBareName(w.bind.Right)]
	if w.deferred(next) {
		l[w.name] = localBinding{callDependent: true, mutable: w.bind.Mut || w.old.mutable}
		return localBinding{}, ""
	}
	next, code := l.transition(w, next)
	if code != "" {
		return localBinding{}, code
	}
	l.install(w, next)
	if next.assignment != nil || next.source != nil && next.source == w.bind.Right && (next.mutable || !templateArray(next.source)) {
		return next, ""
	}
	return localBinding{}, ""
}

// Compute the next binding without replacing the visible value. The call
// pass may still reject a transfer while checking its original array shape.
func (l localBindings) transition(w localWrite, next localBinding) (localBinding, string) {
	bind, old := w.bind, w.old
	if w.seen && old.source == nil {
		return old, "" // No array facts for an opaque mutable scalar.
	}
	next.callDependent = next.callDependent || old.callDependent
	next.mutable = bind.Mut || old.mutable
	next.source = l.source(bind.Right)
	if !next.mutable || next.source == nil && !w.seen {
		return next, ""
	}
	if next.source == nil {
		if _, _, scalar := arrayScalar(bind.Right); scalar {
			return localBinding{}, "ARRAY_TYPE_MISMATCH"
		}
		return localBinding{}, "ARRAY_REBIND_UNSUPPORTED"
	}
	if next.source != bind.Right {
		// Capture the current value. A literal template gets a new use-site identity.
		next.assignment = bind.Right
		if next.root == nil && templateArray(next.source) {
			next.template = next.source.(*ast.ArrayLiteral)
			next.source = bind.Right
		}
	}
	next.root = old.root
	if next.root == nil {
		next.root = bind.Right
	}
	return next, ""
}

func (l localBindings) install(w localWrite, next localBinding) {
	next.assignment, next.template = nil, nil
	l[w.name] = next
}

// Visit array sources in argument order. The name is empty for inline values.
func (l localBindings) visitArguments(args *ast.FunctionArguments, visit func(string, ast.Expression) bool) bool {
	check := func(expr ast.Expression) bool {
		source := l.source(expr)
		return source != nil && visit(parsedBareName(expr), source)
	}
	if args.Args != nil {
		for _, a := range args.Args.Args {
			if a != nil && check(a.Expr) {
				return true
			}
		}
	}
	if args.LabeledArgs != nil {
		for _, a := range args.LabeledArgs.Args {
			if a != nil && a.Argument != nil && check(a.Argument.Expr) {
				return true
			}
		}
	}
	return false
}

// Probe concrete formals without publishing constructors from losing overloads.
// ensureStorageConstructor appends declarations, functions and scope entries.
func (p IndexedProgram) arrayProbe() IndexedProgram { return p.constructorProbe() }

// Keep contextual sources aligned with prior arguments already captured.
func (p IndexedProgram) arrayOperands(call CallExpr, owner FunctionID, arguments *ast.FunctionArguments, site parsedCallSite, source func(ast.Expression) ast.Expression, offset int) ([]CallArgument, bool, []ast.Expression, []bool, bool) {
	literals := make([]ast.Expression, offset)
	computed := make([]bool, offset)
	args, curry, ok := lowerArguments(arguments, func(e ast.Expression) (CallArgument, bool) {
		lit := source(e)
		literals = append(literals, lit)
		computed = append(computed, lit != nil && parsedBareName(e) != "" && (site.locals[parsedBareName(e)].root != nil || !templateArray(lit)))
		if lit != nil {
			return CallArgument{}, true
		}
		return p.scalarCallOperand(call.Scope, call.Origin, e, owner, site.templates)
	})
	return args, curry, literals, computed, ok
}

func (p IndexedProgram) arrayFormal(owner FunctionID, name string) bool {
	id, ok := p.parameterTypeOfEnclosingFunction(owner, name)
	typ, found := p.findType(id)
	return ok && found && typ.Kind == TypeArray
}

func (p *IndexedProgram) recordArrayCall(call CallExpr, site parsedCallSite, owner FunctionID, args *ast.FunctionArguments) bool {
	if call.hasReceiver() {
		// Only an array formal supplies a typed receiver without local or producer evidence.
		if !p.arrayFormal(owner, call.Receiver) || site.frame != nil || call.receiverToken == nil || call.receiverToken.producer.Valid() {
			return false
		}
	}
	locals, infer := site.locals, site.infer
	handled, ambiguous := p.tryArrayCall(call, site, owner, args, locals, nil, nil)
	if ambiguous && infer != nil {
		hints := infer()
		if report, conflict := hints.conflicts[call.Origin.Primary]; conflict {
			if report {
				p.Diagnostics = append(p.Diagnostics, parsedCallDiagnostic(call.Origin, "ARRAY_LOCAL_CONFLICT", "no common array type satisfies these calls"))
			}
			return true
		}
		if len(hints.shapes) > 0 {
			handled, ambiguous = p.tryArrayCall(call, site, owner, args, locals, hints.shapes, nil)
		}
	}
	if ambiguous {
		p.Diagnostics = append(p.Diagnostics, parsedCallDiagnostic(call.Origin, "OVERLOAD_CALL_AMBIGUOUS", "multiple applicable array parameter types; specify the array type"))
	}
	return handled
}

// Ambiguity publishes neither a candidate nor a diagnostic until the caller
// has had a chance to propagate constraints from other uses of this binding.
func (p *IndexedProgram) tryArrayCall(call CallExpr, site parsedCallSite, owner FunctionID, arguments *ast.FunctionArguments, locals localBindings, contexts arrayShapes, choices *arrayChoices) (handled, unresolved bool) {
	if arguments == nil {
		return false, false
	}
	// Do not recursively lower nested ordinary calls twice.
	argumentSource := func(e ast.Expression) ast.Expression {
		if p.arrayShift(owner, locals, site.arrayScope, e) != nil {
			return e
		}
		return locals.source(e)
	}
	hasArray := false
	visitArgumentExpressions(arguments, func(e ast.Expression) { hasArray = hasArray || argumentSource(e) != nil })
	if !hasArray {
		return false, false
	}
	// Structural array formals have no home module to bypass lexical shadowing.
	if call.Qualifier == "" && p.rejectShadowedReceiver(call, site, owner) {
		return true, false
	}
	site.locals = locals
	args, curry, literals, computed, ok := p.arrayOperands(call, owner, arguments, site, argumentSource, 0)
	if !ok {
		return false, false
	}
	call.Arguments = args
	call.Curry = curry
	if node, ok := site.expr.(*ast.FunctionCall); ok {
		if d := applyASTCallSiteSelectors(*p, call.Scope, node, p.SourceFiles, &call); d != nil {
			p.Diagnostics = append(p.Diagnostics, *d)
			return true, false
		}
	}
	fn, _ := p.findFunction(owner)
	// Shift results are typed before consumer selection. Never retry them as
	// templates, even if the consumer cannot accept the selected result.
	for _, source := range literals {
		if _, shift := source.(*ast.MulDivExpression); shift {
			return p.recordTypedArrayCall(call, fn, literals, computed, &site), false
		}
	}
	if p.visibleArrayGeneric(call) && p.recordTypedArrayCall(call, fn, literals, computed, nil) {
		return true, false
	}
	var winner *IndexedProgram
	var selected CallExpr
	var failure *Diagnostic
	best := int(^uint(0) >> 1)
	bestRest, bestView := false, false
	ambiguous := false
	for position, distance := range p.visibleFunctions(call) {
		candidate := p.functionAt(position)
		if candidate.Generic || candidate.Any {
			continue
		}
		if distance > best || !callMatchesOverloadSelectorPrefix(call, candidate) {
			continue
		}
		var slots []int
		if !mapCallArgumentSlots(call, candidate.Parameters, func(arg CallArgument, index int) bool {
			lit := literals[len(slots)]
			slots = append(slots, index)
			formal := candidate.Parameters[index]
			if lit == nil {
				return true
			}
			t, ok := p.findType(formal.Type)
			if ok && t.Kind == TypeArray {
				return true
			}
			if _, fromCall := lit.(*ast.FunctionCall); fromCall && failure == nil {
				d := parsedCallDiagnostic(call.Origin, "ARRAY_TYPE_MISMATCH", "no applicable overload accepts the bound array result")
				failure = &d
			}
			return false
		}) {
			continue
		}
		trial := p.arrayProbe()
		trial.Types = slices.Clip(trial.Types)
		builder := arrayBuilder{p: &trial, owner: fn, scope: call.Scope, cache: arrayConstructors{}, add: trial.callBodyAllocator()}
		probe := call
		probe.Arguments = slices.Clone(args)
		valid := true
		for i, lit := range literals {
			if lit == nil {
				formal := candidate.Parameters[slots[i]]
				if args[i].Literal.Valid() {
					trial.ensureStorageConstructor(formal.Type)
				}
				if !trial.argumentMatchesParameter(args[i], formal, candidate, call.Scope) {
					valid = false
					break
				}
				continue
			}
			target := candidate.Parameters[slots[i]].Type
			// An explicit fixed prefix determines the source even at a slice use.
			if a, ok := lit.(*ast.ArrayLiteral); ok && a.ArrayType != nil {
				if formal, _ := trial.findType(target); !formal.FixedLength && !trial.arrayPrefixMatches(call.Scope, a.ArrayType, formal) {
					source := builder.infer(a, &ArrayInit{Origin: parsedFunctionOriginNode(a, p.SourceFiles)})
					if trial.fixedToSlice(source, target) {
						target = source
					}
				}
			}
			if computed[i] {
				key := parsedFunctionOriginNode(lit, p.SourceFiles).Primary.Start
				local, _ := trial.findFunction(owner)
				prior := local.arrayLocal(key)
				shape := contexts[key]
				if prior != nil {
					shape = prior.Type
				}
				if trial.fixedToSlice(shape, target) {
					target = shape
				}
				if shape.Valid() && !trial.sameArrayShape(shape, target) {
					d := parsedCallDiagnostic(call.Origin, "ARRAY_LOCAL_CONFLICT", "computed array already has a different array type")
					failure = &d
					valid = false
					break
				}
				if prior == nil {
					_, init, d := builder.buildSource(lit, target)
					if d != nil {
						failure = d
						valid = false
						break
					}
					trial.bindArray(owner, ArrayLocal{Type: target, Init: *init})
				} else {
					// An equivalent formal need not share the producer's module-local ID.
					target = prior.Type
				}
				probe.Arguments[i].Type = target
				probe.Arguments[i].Array = &ArrayOperand{Owner: owner, Local: key}
				continue
			}
			_, init, d := builder.buildSource(lit, target)
			if d != nil {
				failure = d
				valid = false
				break
			}
			probe.Arguments[i].Type = target
			probe.Arguments[i].Array = &ArrayOperand{Owner: owner, Init: init}
		}
		if !valid {
			continue
		}
		view := trial.needsBoundaryAdaptation(probe, candidate)
		rest := candidate.hasRest() && !call.Curry
		// Rank before committing any contextual literal types. An inapplicable
		// fixed candidate must never suppress a successful rest probe.
		better := distance < best
		if distance == best {
			if rest != bestRest {
				if rest {
					continue
				}
				better = true
			} else if view != bestView {
				if view {
					continue
				}
				better = true
			}
		}
		if choices != nil {
			if better {
				choices.rows = nil
			}
			choices.add(probe)
		}
		if !better {
			if !sameArrayTargets(selected, probe) {
				ambiguous = true
			}
			continue
		}
		winner = &trial
		best = distance
		bestRest, bestView = rest, view
		ambiguous = false
		selected = probe
	}
	if ambiguous {
		return true, true
	}
	if winner == nil {
		if p.recordGenericArrayLiterals(call, fn, literals, computed) {
			return true, false
		}
		if failure == nil {
			failure = p.nestedArrayMismatch(call)
		}
		if failure == nil {
			if _, ok := p.constructorTarget(call); ok {
				d := p.constructorDiagnostic(call, "no matching constructor")
				failure = &d
			}
		}
		if failure == nil {
			return false, false
		}
		p.Diagnostics = append(p.Diagnostics, *failure)
		return true, false
	}
	return p.publishArrayCall(winner, selected, owner, site), false
}

func (p *IndexedProgram) publishArrayCall(winner *IndexedProgram, selected CallExpr, owner FunctionID, site parsedCallSite) bool {
	selected.ID = winner.nextCallExprID()
	if _, ok := winner.constructorTarget(selected); ok {
		before := len(winner.Diagnostics)
		winner.recordConstructorCall(selected, owner, site)
		if len(winner.Diagnostics) > before {
			p.Diagnostics = winner.Diagnostics
			return true
		}
	} else if !winner.recordCallExpr(selected, nil, nil) {
		return false
	}
	p.publishProbe(*winner)
	return true
}

func sameArrayTargets(a, b CallExpr) bool {
	for i, arg := range a.Arguments {
		if arg.Type != b.Arguments[i].Type {
			return false
		}
	}
	return true
}
