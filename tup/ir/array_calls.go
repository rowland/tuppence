package ir

import (
	"slices"

	"github.com/rowland/tuppence/tup/ast"
)

// ArrayOperand keeps construction evidence at the use, not on a shared
// template. A local literal's source span may precede the call.
type ArrayOperand struct {
	Owner FunctionID
	Local uint32 // Nonzero refers to one owner-local computation instead of Init.
	Init  *ArrayInit
}

func (p IndexedProgram) validArrayOperand(call CallExpr, arg CallArgument) bool {
	a := arg.Array
	fn, ok := p.Functions.Find(a.Owner)
	if !ok || fn.Generic || !fn.Origin.Primary.contains(call.Origin.Primary) {
		return false
	}
	decl, ok := p.Declarations.Find(fn.Declaration)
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
		return local != nil && local.site().End <= call.Origin.Primary.Start && fn.visibleGuardOperand(local.site(), call.Origin.Primary) && p.sameArrayShape(local.Type, arg.Type) && a.Init == nil
	}
	if a.Init == nil || !fn.Origin.Primary.contains(a.Init.Origin.Primary) || !fn.visibleGuardOperand(a.Init.Origin.Primary, call.Origin.Primary) {
		return false
	}
	t, ok := p.Types.Find(arg.Type)
	return ok && p.validArraySource(fn, a.Init, t, scope)
}

// A name points at the value visible now. Aliases copy that value, never
// the right to rebind the original name.
type arrayBinding struct {
	callDependent bool // Resolve this series in the postorder call pass.
	failed        bool // The producer already reported an error.
	source        ast.Expression
	root          ast.Expression // first initializer of a mutable series, also on snapshots
	mutable       bool
	// Only present on the transition returned by observe, never on aliases.
	assignment ast.Expression
	template   *ast.ArrayLiteral
}
type arrayLocals map[string]arrayBinding

func (l arrayLocals) source(e ast.Expression) ast.Expression {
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
func (l arrayLocals) observe(stmt ast.Node, owner Function) (arrayBinding, string) {
	bind, ok := stmt.(*ast.Assignment)
	if !ok {
		return arrayBinding{}, ""
	}
	lhs, ok := bind.Left.(*ast.OrdinalAssignmentLHS)
	if !ok {
		return arrayBinding{}, ""
	}
	if len(lhs.Identifiers) != 1 || lhs.RestOperator != nil {
		for _, id := range lhs.Identifiers {
			l[id.Name] = arrayBinding{}
		}
		return arrayBinding{}, ""
	}
	name := lhs.Identifiers[0].Name
	if name == "" || name == "_" || namedParameterIndex(owner.Parameters, name) >= 0 {
		return arrayBinding{}, ""
	}
	old, seen := l[name]
	next := l[parsedBareName(bind.Right)]
	_, call := bind.Right.(*ast.FunctionCall)
	if (call || old.callDependent || next.callDependent) && (old.source == nil || old.mutable) {
		l[name] = arrayBinding{callDependent: true}
		return arrayBinding{}, ""
	}
	return l.transition(bind, name, old, next, seen)
}

func (l arrayLocals) transition(bind *ast.Assignment, name string, old, next arrayBinding, seen bool) (arrayBinding, string) {
	next.callDependent = next.callDependent || old.callDependent
	next.mutable = false
	next.source = l.source(bind.Right)
	direct := next.source != nil && next.source == bind.Right
	if old.source != nil && !old.mutable {
		return arrayBinding{}, "ARRAY_IMMUTABLE"
	}
	if old.mutable && bind.Mut {
		return arrayBinding{}, "ARRAY_MUT_REDECLARED"
	}
	if old.mutable || bind.Mut && next.source != nil {
		if !direct {
			if next.source != nil {
				// Capture the current value, but keep the destination's original type.
				// An unmaterialized template instead gets a fresh use-site identity.
				var template *ast.ArrayLiteral
				if next.root == nil && templateArray(next.source) {
					template = next.source.(*ast.ArrayLiteral)
					next.source = bind.Right
				}
				next.mutable = true
				next.root = old.root
				if next.root == nil {
					next.root = bind.Right
				}
				l[name] = next
				next.assignment = bind.Right
				next.template = template
				return next, ""
			}
			if _, _, scalar := arrayScalar(bind.Right); scalar {
				return arrayBinding{}, "ARRAY_TYPE_MISMATCH"
			}
			return arrayBinding{}, "ARRAY_REBIND_UNSUPPORTED"
		}
		next.mutable = true
		next.root = old.root
		if next.root == nil {
			next.root = next.source
		}
	} else if seen {
		next = arrayBinding{}
	}
	l[name] = next
	if direct && next.source != nil && (next.mutable || !templateArray(next.source)) {
		return next, ""
	}
	return arrayBinding{}, ""
}

func (l arrayLocals) hasArgument(args *ast.FunctionArguments) bool {
	return l.visitArguments(args, func(string, ast.Expression) bool { return true })
}

// Visit array sources in argument order. The name is empty for inline values.
func (l arrayLocals) visitArguments(args *ast.FunctionArguments, visit func(string, ast.Expression) bool) bool {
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

// Use the same concrete argument probes for T(...) and T.new(...).
// Brackets on a type head are generic arguments, not overload selectors.
func (p IndexedProgram) arrayCallHead(scope ScopeID, expr ast.Expression) (CallExpr, *ast.FunctionArguments, bool) {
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
		call.Name = n
		call.Origin = parsedFunctionOriginNode(node.TypeReference, p.SourceFiles)
		if _, ok := p.arrayTupleTarget(call); ok {
			return call, node.Arguments, true
		}
	}
	return call, nil, false
}

func (p IndexedProgram) arrayTupleTarget(call CallExpr) (Type, bool) {
	if call.Qualifier != "" && call.Name != "new" {
		return Type{}, false
	}
	typ, ok := p.Types.Find(p.callConstructorType(call))
	return typ, ok && typ.Kind == TypeTuple && typ.DefaultConstructor.Valid() && typ.Template == nil && typ.Application == nil
}

func (p *IndexedProgram) recordArrayCall(call CallExpr, site parsedCallSite, owner FunctionID) bool {
	locals, infer := site.locals, site.infer
	handled, ambiguous := p.tryArrayCall(call, site, owner, locals, nil, nil)
	if ambiguous && infer != nil {
		hints := infer()
		if report, conflict := hints.conflicts[call.Origin.Primary]; conflict {
			if report {
				p.Diagnostics = append(p.Diagnostics, parsedCallDiagnostic(call.Origin, "ARRAY_LOCAL_CONFLICT", "no common array type satisfies these calls"))
			}
			return true
		}
		if len(hints.shapes) > 0 {
			handled, ambiguous = p.tryArrayCall(call, site, owner, locals, hints.shapes, nil)
		}
	}
	if ambiguous {
		p.Diagnostics = append(p.Diagnostics, parsedCallDiagnostic(call.Origin, "OVERLOAD_CALL_AMBIGUOUS", "multiple applicable array parameter types; specify the array type"))
	}
	return handled
}

// Ambiguity publishes neither a candidate nor a diagnostic until the caller
// has had a chance to propagate constraints from other uses of this binding.
func (p *IndexedProgram) tryArrayCall(call CallExpr, site parsedCallSite, owner FunctionID, locals arrayLocals, contexts arrayShapes, choices *arrayChoices) (handled, unresolved bool) {
	var arguments *ast.FunctionArguments
	switch node := site.expr.(type) {
	case *ast.FunctionCall:
		arguments = node.Arguments
	case *ast.TypeConstructorCall:
		arguments = node.Arguments
	}
	if arguments == nil {
		return false, false
	}
	// Do not recursively lower nested ordinary calls twice.
	if !locals.hasArgument(arguments) {
		return false, false
	}
	var literals []ast.Expression
	var computed []bool
	args, curry, ok := lowerArguments(arguments, func(e ast.Expression) (CallArgument, bool) {
		lit := locals.source(e)
		literals = append(literals, lit)
		computed = append(computed, lit != nil && parsedBareName(e) != "" && (locals[parsedBareName(e)].root != nil || !templateArray(lit)))
		if lit != nil {
			return CallArgument{}, true
		}
		return p.parsedCallArgumentFromExpression(call.Scope, call.Origin, e, owner)
	})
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
	fn, _ := p.Functions.Find(owner)
	if p.recordTypedArrayCall(call, fn, literals, computed) {
		return true, false
	}
	var winner *IndexedProgram
	var selected CallExpr
	var failure *Diagnostic
	best := int(^uint(0) >> 1)
	ambiguous := false
	for _, candidate := range p.Functions {
		if candidate.Generic || candidate.Any {
			continue
		}
		decl, ok := p.Declarations.Find(candidate.Declaration)
		if !ok {
			continue
		}
		distance, visible := p.callVisibilityDistance(call, decl)
		if !visible || distance > best || !callMatchesOverloadSelectorPrefix(call, candidate) {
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
			t, ok := p.Types.Find(formal.Type)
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
		builder := arrayBuilder{p: &trial, owner: fn, scope: call.Scope, cache: arrayConstructors{}}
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
			if computed[i] {
				key := parsedFunctionOriginNode(lit, p.SourceFiles).Primary.Start
				local, _ := trial.Functions.Find(owner)
				prior := local.arrayLocal(key)
				shape := contexts[key]
				if prior != nil {
					shape = prior.Type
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
		if choices != nil {
			if distance < best {
				choices.rows = nil
			}
			choices.add(probe)
		}
		if distance == best {
			if !sameArrayTargets(selected, probe) {
				ambiguous = true
			}
			continue
		}
		winner = &trial
		best = distance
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
			if _, ok := p.arrayTupleTarget(call); ok {
				failure = tupleError(call.Origin, "TUPLE_CONSTRUCTOR_ARGUMENTS", "%s: no matching constructor", callLabel(call))
			}
		}
		if failure == nil {
			return false, false
		}
		p.Diagnostics = append(p.Diagnostics, *failure)
		return true, false
	}
	selected.ID = winner.nextCallExprID()
	if typ, ok := winner.arrayTupleTarget(selected); ok {
		before := len(winner.Diagnostics)
		winner.recordDeclaredTupleCall(selected, typ, owner, site.direct || site.result)
		if len(winner.Diagnostics) > before {
			p.Diagnostics = winner.Diagnostics
			return true, false
		}
	} else if !winner.recordCallExpr(selected, nil, nil) {
		return false, false
	}
	*p = *winner
	return true, false
}

func sameArrayTargets(a, b CallExpr) bool {
	for i, arg := range a.Arguments {
		if arg.Type != b.Arguments[i].Type {
			return false
		}
	}
	return true
}
