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

// CallbackValue retains a resolved declaration or a block projecting one
// parameter. A bare callable-typed formal already carries its type directly.
type CallbackValue struct {
	Function   FunctionID
	Name       string
	Projection int // one-based block parameter
}

func (c CallbackValue) valid() bool {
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

func (p IndexedProgram) validCallback(scope ScopeID, a CallArgument) bool {
	typ, ok := p.Types.Find(a.Type)
	c := a.Callback
	if !ok || typ.Callable == nil || c == nil || !c.valid() {
		return false
	}
	sig := typ.Callable
	if c.Function.Valid() {
		return p.callbackFunction(scope, c.Name, sig) == c.Function
	}
	return c.Projection <= len(sig.Parameters) && sig.Parameters[c.Projection-1].Type == sig.Result
}

func projectionBlock(block *ast.FunctionBlock, sig *CallableSignature) int {
	if block.Parameters == nil || block.Body == nil || len(block.Body.Statements) != 0 {
		return 0
	}
	lhs, ok := block.Parameters.Parameters.(*ast.OrdinalAssignmentLHS)
	if !ok || lhs.RestOperator != nil || len(lhs.Identifiers) != len(sig.Parameters) {
		return 0
	}
	result := parsedBareName(block.Body.Expression)
	slot := 0
	seen := map[string]bool{}
	for i, id := range lhs.Identifiers {
		if id == nil || seen[id.Name] {
			return 0
		}
		seen[id.Name] = true
		if id.Name == result && result != "_" {
			slot = i + 1
		}
	}
	return slot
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
	if block != nil && (block.Body == nil || len(block.Body.Statements) != 0 || parsedBareName(block.Body.Expression) == "") {
		p.Diagnostics = append(p.Diagnostics, parsedCallDiagnostic(head.Origin, "REST_BLOCK_BODY_UNSUPPORTED", "trailing block must currently return a block parameter directly"))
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
	if block != nil {
		args = append(args, CallArgument{})
	}
	var winner *IndexedProgram
	var target TypeID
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
		cb := &CallbackValue{Name: ref}
		if block != nil {
			cb.Projection = projectionBlock(block, typ.Callable)
		} else {
			cb.Function = p.callbackFunction(head.Scope, ref, typ.Callable)
		}
		call := head
		call.Arguments = slices.Clone(args)
		last := &call.Arguments[len(args)-1]
		last.Type, last.Callback = typ.ID, cb
		if !p.validCallback(head.Scope, *last) {
			continue
		}
		trial := p.constructorProbe()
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
		return fail()
	}
	*p = *winner
	return true
}
