package ir

import (
	"slices"

	"github.com/rowland/tuppence/tup/ast"
)

func sameCallback(a, b *CallableSignature) bool {
	return a != nil && b != nil && a.Result == b.Result && a.Effect == b.Effect && slices.Equal(a.Parameters, b.Parameters)
}

// Collect all references before resolving any part of the signature.
func restCallbackSpec(fn *ast.FunctionType, scope ScopeID, files SourceFileTable, origin Origin) (pendingFunctionType, bool) {
	if fn == nil || fn.ReturnType == nil {
		return pendingFunctionType{}, false
	}
	s := &pendingFunctionStructured{kind: TypeCallable, effect: EffectPure, origin: origin}
	if fn.HasSideEffects {
		s.effect = Effectful
	}
	for _, arg := range fn.Parameters {
		name, node := parsedFunctionParameter(arg)
		spec, ok := parsedFunctionTypeSpec(node, scope, files)
		if !ok || isRestFormal(arg) || spec.ref == nil || name != "" && slices.Contains(s.elementNames, name) {
			return pendingFunctionType{}, false
		}
		s.members = append(s.members, spec)
		s.elementNames = append(s.elementNames, name)
	}
	result, ok := parsedFunctionTypeSpec(fn.ReturnType, scope, files)
	if !ok || result.ref == nil {
		return pendingFunctionType{}, false
	}
	s.members = append(s.members, result)
	return pendingFunctionType{structured: s}, true
}

// CallbackValue retains a resolved declaration, projection or checked expression.
// A callable-typed formal already carries its type directly.
type CallbackValue struct {
	Expression *CallbackExpression
	Function   FunctionID
	Name       string
	Projection int // one-based block parameter
}

func (c CallbackValue) valid() bool {
	if c.Expression != nil {
		return !c.Function.Valid() && c.Name == "" && c.Projection == 0 && len(c.Expression.Body) > 0
	}
	if c.Function.Valid() {
		return c.Name != "" && c.Projection == 0
	}
	return c.Name == "" && c.Projection > 0
}

func (p IndexedProgram) callbackFunction(scope ScopeID, name string, sig *CallableSignature) FunctionID {
	var winner FunctionID
	best := int(^uint(0) >> 1)
	for _, fn := range p.Functions {
		if fn.Generic || fn.Any || fn.hasRest() || fn.Result != sig.Result || fn.Effect != sig.Effect || !sameParameterTypes(fn.Parameters, sig.Parameters) {
			continue
		}
		decl, ok := p.Declarations.Find(fn.Declaration)
		if !ok {
			continue
		}
		distance, ok := p.functionVisibilityDistance(scope, name, decl)
		if !ok || distance > best {
			continue
		}
		if distance == best {
			winner = 0
			continue
		}
		best = distance
		winner = fn.ID
	}
	return winner
}

func (p IndexedProgram) validCallback(call CallExpr, a CallArgument) bool {
	typ, ok := p.Types.Find(a.Type)
	c := a.Callback
	if !ok || typ.Callable == nil || c == nil || !c.valid() {
		return false
	}
	sig := typ.Callable
	if c.Function.Valid() {
		return p.callbackFunction(call.Scope, c.Name, sig) == c.Function
	}
	if e := c.Expression; e != nil {
		g, ok := p.callbackChecker(call, sig, e)
		return ok && g.validate(e.Body, call.Origin) == sig.Result
	}
	return c.Projection <= len(sig.Parameters) && sig.Parameters[c.Projection-1].Type == sig.Result
}

// Decode the binders once, before probing any candidate signatures.
func callbackBinders(block *ast.FunctionBlock) ([]string, bool) {
	if block.Parameters == nil {
		return nil, false
	}
	lhs, ok := block.Parameters.Parameters.(*ast.OrdinalAssignmentLHS)
	if !ok || lhs.RestOperator != nil {
		return nil, false
	}
	var names []string
	for _, id := range lhs.Identifiers {
		if id == nil || id.Name == "" || slices.Contains(names, id.Name) {
			return nil, false
		}
		names = append(names, id.Name)
	}
	return names, true
}

// Contextualize a reference or trailing block against visible signatures.
// Commit only a unique interpretation; ordinary overload ranking still
// decides between functions accepting that same callable type.
func (p *IndexedProgram) recordRestCallback(head CallExpr, node *ast.FunctionCall, owner FunctionID) bool {
	if !p.visibleRest(head) {
		return false
	}
	var ref string
	block := node.FunctionBlock
	if block != nil && (block.Body == nil || len(block.Body.Statements) != 0 || block.Body.Expression == nil) {
		p.Diagnostics = append(p.Diagnostics, parsedCallDiagnostic(head.Origin, "REST_BLOCK_BODY_UNSUPPORTED", "expected a single expression in the trailing block"))
		return true
	}
	args, curry, ok := lowerArguments(node.Arguments, func(expr ast.Expression) (CallArgument, bool) {
		a, ok := p.parsedCallArgumentFromExpression(head.Scope, head.Origin, expr, owner)
		if !ok && block == nil && ref == "" {
			ref = parsedBareName(expr)
			if ref != "" {
				return CallArgument{}, true
			}
		}
		return a, ok
	})
	if block == nil && (ref == "" || !ok || len(args) == 0 || args[len(args)-1].Valid()) {
		return false
	}
	fail := func() bool {
		p.Diagnostics = append(p.Diagnostics, parsedCallDiagnostic(head.Origin, "REST_CALLBACK_MISMATCH", "arguments do not match a rest overload with a final callable"))
		return true
	}
	if !ok || curry {
		return fail()
	}
	if d := applyASTCallSiteSelectors(*p, head.Scope, node, p.SourceFiles, &head); d != nil {
		p.Diagnostics = append(p.Diagnostics, *d)
		return true
	}
	var names []string
	var projection int
	if block != nil {
		names, ok = callbackBinders(block)
		if !ok {
			return fail()
		}
		if result := parsedBareName(block.Body.Expression); result != "_" {
			projection = slices.Index(names, result) + 1
		}
		args = append(args, CallArgument{})
	}
	var winner *IndexedProgram
	var target TypeID
	var checkedBody, failedBody bool
	for _, fn := range p.Functions {
		i := restSlot(fn.Parameters)
		if i < 0 || i+2 != len(fn.Parameters) || !callMatchesOverloadSelectorPrefix(head, fn) {
			continue
		}
		decl, _ := p.Declarations.Find(fn.Declaration)
		if _, visible := p.callVisibilityDistance(head, decl); !visible {
			continue
		}
		typ, _ := p.Types.Find(fn.Parameters[i+1].Type)
		if typ.Callable == nil || target == typ.ID {
			continue
		}
		trial := p.constructorProbe()
		cb := &CallbackValue{Name: ref}
		if block != nil {
			if len(names) != len(typ.Callable.Parameters) {
				continue
			}
			cb.Projection = projection
			if projection == 0 {
				cb.Expression = trial.callbackExpression(head, owner, names, block.Body.Expression, typ.Callable)
				if cb.Expression == nil {
					failedBody = true
					continue
				}
			}
		} else {
			cb.Function = p.callbackFunction(head.Scope, ref, typ.Callable)
		}
		call := head
		call.Arguments = slices.Clone(args)
		last := &call.Arguments[len(args)-1]
		last.Type, last.Callback = typ.ID, cb
		if !trial.validCallback(call, *last) {
			continue
		}
		checkedBody = true
		trial.prepareRestLiterals(call)
		if len(trial.FindCallCandidatesWithResolution(call).Functions) == 0 {
			continue
		}
		if winner != nil {
			return fail()
		}
		call.ID = trial.nextCallExprID()
		trial.Calls = slices.Clip(trial.Calls)
		if !trial.recordCallExpr(call, nil, nil) {
			return fail()
		}
		winner = &trial
		target = typ.ID
	}
	if winner == nil {
		if failedBody && !checkedBody {
			at := parsedFunctionOriginNode(block.Body.Expression, p.SourceFiles)
			if !at.Valid() || !head.Origin.Primary.contains(at.Primary) {
				at = head.Origin
			}
			p.Diagnostics = append(p.Diagnostics, parsedCallDiagnostic(at, "REST_BLOCK_EXPRESSION", "expected a pure scalar expression matching the callback result type"))
			return true
		}
		return fail()
	}
	*p = *winner
	return true
}
