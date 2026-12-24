package ir

import (
	"fmt"
	"slices"

	"github.com/rowland/tuppence/tup/ast"
)

// resolveCallSiteOverloadSelectors resolves call-site bracket types at the call's scope.
// Selectors are return-first overload prefixes (not generic binder declarations).
func (p IndexedProgram) resolveCallSiteOverloadSelectors(scope ScopeID, selectors []ast.FunctionParameterType, origin Origin, files SourceFileTable) ([]TypeID, int, *Diagnostic) {
	if len(selectors) == 0 {
		return nil, 0, nil
	}
	resolved := make([]TypeID, 0, len(selectors))
	restPosition := 0
	for i, selector := range selectors {
		selector, isRest, nodeOrigin := overloadSelectorElement(selector, files)
		if !nodeOrigin.Valid() {
			nodeOrigin = origin
		}
		if isRest {
			if i == 0 || restPosition != 0 || i < len(selectors)-2 {
				d := parsedCallDiagnostic(nodeOrigin, "CALL_SELECTOR_UNSUPPORTED", "only one callable selector may follow a rest selector")
				return nil, 0, &d
			}
			restPosition = i + 1
		}
		selected, diagnostic := p.resolveOverloadSelectorTypeReference(scope, selector, nodeOrigin)
		if diagnostic != nil {
			return nil, 0, diagnostic
		}
		if restPosition > 0 && i+1 > restPosition {
			typ, _ := p.findType(selected)
			if typ.Callable == nil {
				d := parsedCallDiagnostic(nodeOrigin, "CALL_SELECTOR_UNSUPPORTED", "only a callable selector may follow rest")
				return nil, 0, &d
			}
		}
		resolved = append(resolved, selected)
	}
	return resolved, restPosition, nil
}

// overloadSelectorsForASTCall resolves FunctionCall.ParameterTypes for overload resolution.
func (p IndexedProgram) overloadSelectorsForASTCall(scope ScopeID, call *ast.FunctionCall, files SourceFileTable) ([]TypeID, *Diagnostic) {
	if call == nil || call.ParameterTypes == nil || len(call.ParameterTypes.Parameters) == 0 {
		return nil, nil
	}
	var site CallExpr
	diagnostic := applyASTCallSiteSelectors(p, scope, call, files, &site)
	return site.SelectorTypes, diagnostic
}

// overloadSelectorsForASTTypeConstructor resolves TypeConstructorCall.ParameterTypes.
// Language intent: type arguments for generic instantiation, not function overload
// selectors (see SPECIFICATION.md § Parameterized types). Current IR may reuse
// CallExpr.SelectorTypes and overload prefix matching as a transitional path.
func (p IndexedProgram) overloadSelectorsForASTTypeConstructor(scope ScopeID, call *ast.TypeConstructorCall, files SourceFileTable) ([]TypeID, *Diagnostic) {
	if call == nil || call.ParameterTypes == nil || len(call.ParameterTypes.Parameters) == 0 {
		return nil, nil
	}
	origin := parsedFunctionOriginNode(call, files)
	selectors, rest, diagnostic := p.resolveCallSiteOverloadSelectors(scope, call.ParameterTypes.Parameters, origin, files)
	if rest != 0 {
		d := parsedCallDiagnostic(origin, "CALL_SELECTOR_UNSUPPORTED", "a type argument cannot be a rest selector")
		return nil, &d
	}
	return selectors, diagnostic
}

// applyASTCallSiteSelectors fills call.SelectorTypes from a parsed call when present.
func applyASTCallSiteSelectors(p IndexedProgram, scope ScopeID, call *ast.FunctionCall, files SourceFileTable, site *CallExpr) *Diagnostic {
	if site == nil || call == nil {
		return nil
	}
	if call.ParameterTypes == nil {
		site.SelectorTypes, site.SelectorRest = nil, 0
		return nil
	}
	selectors, rest, diagnostic := p.resolveCallSiteOverloadSelectors(scope, call.ParameterTypes.Parameters, parsedFunctionOriginNode(call, files), files)
	if diagnostic != nil {
		return diagnostic
	}
	site.SelectorTypes, site.SelectorRest = selectors, rest
	return nil
}

// applyASTTypeConstructorCallSiteSelectors fills call.SelectorTypes from a type constructor call.
func applyASTTypeConstructorCallSiteSelectors(p IndexedProgram, scope ScopeID, call *ast.TypeConstructorCall, files SourceFileTable, site *CallExpr) *Diagnostic {
	if site == nil || call == nil {
		return nil
	}
	selectors, diagnostic := p.overloadSelectorsForASTTypeConstructor(scope, call, files)
	if diagnostic != nil {
		return diagnostic
	}
	site.SelectorTypes, site.SelectorRest = selectors, 0
	return nil
}

// recordCallExpr installs a call after optional AST overload brackets are resolved to TypeIDs.
func (p *IndexedProgram) recordCallExpr(call CallExpr, astCall *ast.FunctionCall, astCtor *ast.TypeConstructorCall) bool {
	return p.recordCallExprWithIndexPayload(call, astCall, astCtor, parsedCallSite{}, "")
}

func (p *IndexedProgram) recordCallExprWithIndexPayload(call CallExpr, astCall *ast.FunctionCall, astCtor *ast.TypeConstructorCall, site parsedCallSite, shadowedProducer string) bool {
	valid := call.Valid()
	if !valid && (astCall == nil || !p.knownCallBoundary(call)) {
		if astCall != nil && astCall.ParameterTypes == nil && !p.callArgumentsHaveNoGenericTypes(call.Arguments) {
			p.diagnoseRejectedCall(call)
		}
		return false
	}
	if astCall != nil {
		if diagnostic := applyASTCallSiteSelectors(*p, call.Scope, astCall, p.SourceFiles, &call); diagnostic != nil {
			p.Diagnostics = append(p.Diagnostics, *diagnostic)
			return false
		}
		// Repeated labels fail before slot mapping. Preserve the resolution
		// error and its ordering without publishing an invalid call row.
		if !valid {
			p.diagnoseRejectedCall(call)
			return false
		}
		// Only the selected overload determines the producer signature. Check
		// the same selector-bearing call that would otherwise be published.
		if shadowedProducer != "" && p.returnsInlineCallable(call) {
			p.Diagnostics = append(p.Diagnostics, parsedCallDiagnostic(call.Origin, "PARSED_CALL_LOCAL_UNSUPPORTED", "parameter shadows call head "+shadowedProducer))
			return false
		}
		if payload := site.indexPayload; payload.Valid() && !p.acceptsIndexConsumer(call, payload) {
			p.Diagnostics = append(p.Diagnostics, unsupportedCallArguments(call.Origin, callLabel(call), astCall.ParameterTypes != nil))
			return false
		}
	}
	if astCtor != nil {
		if diagnostic := applyASTTypeConstructorCallSiteSelectors(*p, call.Scope, astCtor, p.SourceFiles, &call); diagnostic != nil {
			p.Diagnostics = append(p.Diagnostics, *diagnostic)
			return false
		}
	}
	// Only a deferred selector can carry its owner's open terms. Preserve
	// the resolution diagnostic that would otherwise require a stored row.
	if !call.DeferredOwner.Valid() {
		// Even fixed overloads need closed arguments before the private
		// inference pass can decide applicability. Do not hide a written
		// selector error or change the ordinary diagnostic pass.
		if site.await != nil {
			for _, arg := range call.Arguments {
				if v, ok := p.findType(arg.Type); ok && p.errorMarker(v) >= 0 {
					if !site.await.Valid() {
						*site.await = arg.Type
					}
					site.suspend()
					return false
				}
			}
		}
		switch p.callDomain(call) {
		case invalidTerms:
			p.diagnoseRejectedCall(call)
			return false
		case pendingErrors:
			site.suspend()
			return false
		}
	}
	p.appendCall(call)
	return true
}

func (p *IndexedProgram) diagnoseRejectedCall(call CallExpr) {
	failures, _ := p.unresolvedCallDiagnostics(call, CallCandidateResult{}, false)
	for i := range failures {
		failures[i].resolutionSlot = len(p.Calls) + 1
	}
	if len(failures) == 0 {
		failures = append(failures, unsupportedCallArguments(call.Origin, callLabel(call), len(call.SelectorTypes) != 0))
	}
	p.Diagnostics = append(p.Diagnostics, failures...)
}

func (p IndexedProgram) possibleEntryRange(call CallExpr) bool {
	if len(call.Arguments) != 1 {
		return false
	}
	arg := call.Arguments[0]
	if arg.IntegerLiteral == nil || arg.LiteralApplicability.Allows(arg.LiteralNegated, StorageI64) {
		return false
	}
	fn, _ := p.findFunction(p.templateFunction(call.Origin.Primary))
	d, _ := p.findDeclaration(fn.Declaration)
	return d.Scope == ScopeID(p.PrimaryModule) && d.Name == "main" && fn.Effect == Effectful && len(fn.Parameters) == 0
}

// LowerPrimaryMain reports the initializer's range only for the failed call
// linked from the published, sole main. An earlier failure can own that link.
func (p IndexedProgram) entryReportsRange(primary *ast.Module, call CallExpr) bool {
	if primary == nil || len(primary.TopLevelItems) != 1 {
		return false
	}
	main, _ := parsedModuleFunction(primary.TopLevelItems[0])
	if main == nil || main.Type == nil || !main.Type.InferredReturn || main.Type.ReturnType != nil ||
		main.LHS == nil || main.LHS.ParameterTypes != nil || main.LHS.BoundedTypeParameter != nil {
		return false
	}
	fn, _ := p.findFunction(p.templateFunction(call.Origin.Primary))
	return fn.StraightLine != nil && fn.StraightLine.UnsupportedCall == call.ID
}

func (call CallExpr) readsTemplate() bool {
	if len(call.LocalTemplates) > 0 {
		return true
	}
	// Indexed module reads retain the initializer's origin, unlike inline literals.
	for _, arg := range call.Arguments {
		if arg.fold != nil && len(arg.fold.reads) != 0 {
			return true
		}
		if lit := arg.IntegerLiteral; lit != nil && !call.Origin.Primary.contains(lit.Origin.Primary) {
			return true
		}
	}
	return false
}

func unresolvedTemplateCall(call CallExpr) Diagnostic {
	return parsedCallDiagnostic(call.Origin, "BODY_CALL_UNRESOLVED", fmt.Sprintf("no applicable overload of %q accepts these arguments", callLabel(call)))
}

// Only uniquely selected direct invocations have an effect here. Use the
// declaration chosen by the resolver, not a name or an executable plan.
func (p *IndexedProgram) checkSelectedEffects(caller Function, calls []CallExpr, selected map[ExprID]CallCandidateResult, start int) {
	if caller.Effect != EffectPure {
		return
	}
	for _, call := range calls {
		r, ok := selected[call.ID]
		if !ok || call.Curry || call.Callee.Valid() {
			continue
		}
		callee, ok := p.findFunction(r.Functions[0])
		if !ok {
			continue
		}
		at := call.Origin.Primary
		if d := bodyEffectError(caller.Effect, callee.Effect, at); d != nil {
			// A later statement may already have a recording or resolution
			// error. Keep nested calls in their recorded (child-first) order.
			for start < len(p.Diagnostics) {
				s := p.Diagnostics[start].Origin.Primary
				if s.End > at.End && caller.Origin.Primary.contains(s) {
					break
				}
				start++
			}
			p.Diagnostics = slices.Insert(p.Diagnostics, start, *d)
			start++
		}
	}
}

// appendRecordedCallOverloadDiagnostics records ambiguity for each stored call site.
// Return unique selections with their contextualized argument facts so body
// publication need not perform a second candidate search.
func (p *IndexedProgram) appendRecordedCallOverloadDiagnostics(computedReads map[ExprID]bool) (map[ExprID]CallCandidateResult, []CallExpr) {
	// Keep resolution errors in call collection order, including sites
	// rejected before publication. Leave recording errors in their phase.
	var rejected []Diagnostic
	p.Diagnostics = slices.DeleteFunc(p.Diagnostics, func(d Diagnostic) bool {
		if d.resolutionSlot == 0 {
			return false
		}
		rejected = append(rejected, d)
		return true
	})
	return p.resolveCallDiagnostics(p.Calls, computedReads, rejected)
}

func (p *IndexedProgram) appendCallDiagnostics(calls []CallExpr, computedReads map[ExprID]bool) (map[ExprID]CallCandidateResult, []CallExpr) {
	return p.resolveCallDiagnostics(calls, computedReads, nil)
}

func (p *IndexedProgram) resolveCallDiagnostics(calls []CallExpr, computedReads map[ExprID]bool, rejected []Diagnostic) (map[ExprID]CallCandidateResult, []CallExpr) {
	var pendingRange []CallExpr
	selected := make(map[ExprID]CallCandidateResult)
	deferred := make(map[FunctionID][]CallExpr)
	for _, site := range calls {
		if site.DeferredOwner.Valid() {
			deferred[site.DeferredOwner] = append(deferred[site.DeferredOwner], site)
		}
	}
	seen := make(map[ExprID]struct{}, len(calls))
	for i, call := range calls {
		for len(rejected) > 0 && rejected[0].resolutionSlot <= i+1 {
			rejected[0].resolutionSlot = 0
			p.Diagnostics = append(p.Diagnostics, rejected[0])
			rejected = rejected[1:]
		}
		if !call.Valid() || call.Indirect != nil || call.Indexed != nil || call.DeferredOwner.Valid() {
			continue
		}
		if _, exists := seen[call.ID]; exists {
			continue
		}
		seen[call.ID] = struct{}{}
		result := p.FindCallCandidatesWithResolution(call)
		if result.OverloadAmbiguity != nil {
			p.Diagnostics = append(p.Diagnostics, *result.OverloadAmbiguity)
			continue
		}
		if len(result.Functions) == 1 {
			if p.selectedRelayMismatch(call, result.Functions[0]) {
				p.Diagnostics = append(p.Diagnostics, relayMismatchDiagnostic(call.Origin))
				continue
			}
			selected[call.ID] = result
		}
		// Revisit brackets in a generic body only when a unique caller has
		// supplied concrete bindings. Never rewrite the shared body.
		if len(result.Functions) == 1 && len(result.GenericBindings) == 1 && !result.GenericBindings[0].Deferred {
			for _, site := range deferred[result.Functions[0]] {
				if _, diag := p.ResolveBracketCall(site, result.GenericBindings[0].GenericCallBindings); diag != nil {
					p.Diagnostics = append(p.Diagnostics, *diag)
				}
			}
		}
		if len(result.Functions) == 0 {
			failures, pending := p.unresolvedCallDiagnostics(call, result, computedReads[call.ID])
			p.Diagnostics = append(p.Diagnostics, failures...)
			if pending {
				pendingRange = append(pendingRange, call)
			}
		}
	}
	for _, d := range rejected {
		d.resolutionSlot = 0
		p.Diagnostics = append(p.Diagnostics, d)
	}
	return selected, pendingRange
}

func relayMismatchDiagnostic(at Origin) Diagnostic {
	return parsedCallDiagnostic(at, "ARRAY_TYPE_MISMATCH", "no applicable overload accepts the array argument in the specialized body")
}

// Check an immediate second stage without publishing a flattened call or
// changing the captured operands. General curry execution remains separate.
func (p *IndexedProgram) checkImmediateApplication(prior, node *ast.FunctionCall, scope ScopeID, owner FunctionID, origin Origin, site parsedCallSite) {
	if prior.Arguments == nil || !prior.Arguments.PartialApplication || node.Arguments == nil || node.Arguments.PartialApplication {
		return
	}
	at := parsedFunctionOriginNode(prior, p.SourceFiles).Primary
	for i := len(p.Calls) - 1; i >= 0; i-- {
		captured := p.Calls[i]
		if !captured.Curry || captured.Scope != scope || captured.Origin.Primary != at {
			continue
		}
		selected := p.FindCallCandidatesWithResolution(captured)
		if len(selected.Functions) != 1 {
			return
		}
		fn, ok := p.findFunction(selected.Functions[0])
		if !ok || fn.arrayRelay == nil {
			return
		}
		captured.Origin = origin
		operands := p.ordinaryCallOperands(scope, origin, owner, site, node.Arguments, false, len(captured.Arguments))
		if operands.diagnosedLocal {
			return
		}
		var sources []ast.Expression
		var computed []bool
		if !operands.ok {
			operands.uses = nil
			operands.arguments, _, sources, computed, operands.ok = p.arrayOperands(captured, owner, node.Arguments, site, site.locals.source, len(captured.Arguments))
		}
		if !operands.ok {
			visitArgumentExpressions(node.Arguments, func(e ast.Expression) { p.diagnoseFold(e, site.templates) })
			p.rejectUnsupportedOperands(site, node.Arguments, origin, parsedCallLabel(captured.Qualifier, captured.Name))
			return
		}
		if !mapRemainingArguments(captured, fn.Parameters, operands.arguments) {
			return
		}
		captured.Arguments = slices.Concat(captured.Arguments, operands.arguments)
		captured.LocalTemplates = slices.Concat(captured.LocalTemplates, operands.uses)
		captured.Curry = false
		// Complete only the temporary view, not the recorded capture.
		if captured.receiverToken != nil {
			token := *captured.receiverToken
			token.curry = false
			captured.receiverToken = &token
		}
		view := p
		if len(sources) > 0 {
			trial := p.arrayProbe()
			trial.Types = slices.Clip(trial.Types)
			trial.Calls = slices.Clip(trial.Calls)
			caller, _ := trial.findFunction(owner)
			if d := trial.lowerGenericArrays(&captured, fn, caller, sources, computed); d != nil {
				p.Diagnostics = append(p.Diagnostics, *d)
				return
			}
			view = &trial
		}
		if !captured.Valid() {
			return
		}
		// Resolve the completed view through the ordinary diagnostic pass.
		// Only diagnostics escape; the recorded call remains a capture.
		check := *view
		check.Diagnostics = nil
		check.appendCallDiagnostics([]CallExpr{captured}, map[ExprID]bool{captured.ID: operands.readsComputed})
		for _, d := range check.Diagnostics {
			d.resolutionSlot = len(p.Calls) + 1
			p.Diagnostics = append(p.Diagnostics, d)
		}
		return
	}
}

// The second stage has its own positional prefix. Translate its slots back
// to the original signature without reordering or rewriting captured reads.
func mapRemainingArguments(captured CallExpr, params []FunctionParameter, args []CallArgument) bool {
	bound := make([]bool, len(params))
	if !mapCallArgumentSlots(captured, params, func(_ CallArgument, slot int) bool {
		bound[slot] = true
		return true
	}) {
		return false
	}
	var remaining []FunctionParameter
	var slots []int
	for i, param := range params {
		if !bound[i] {
			remaining = append(remaining, param)
			slots = append(slots, i)
		}
	}
	i := 0
	return mapCallArgumentSlots(CallExpr{Arguments: args}, remaining, func(arg CallArgument, slot int) bool {
		if arg.Name == "" {
			args[i].Ordinal = &slots[slot]
		}
		i++
		return true
	})
}

// A lack of candidates is not itself an error. Keep the dependency walk
// and final pass in agreement about which producers have a primary error.
func (p IndexedProgram) unresolvedCallDiagnostics(call CallExpr, result CallCandidateResult, computed bool) ([]Diagnostic, bool) {
	return p.callResolutionFailures(call, result, computed || call.readsTemplate() || p.knownCallBoundary(call))
}

// Diagnose a completed typed call independently of how its operands were
// written. Lookup has already checked labels, arity, types and bindings.
// Do not mistake an absent declaration or open operand for a mismatch.
func (p IndexedProgram) knownCallBoundary(call CallExpr) bool {
	// Literal-only calls can prepare constructors but do not establish a
	// generic binding or trigger the typed-argument diagnostic policy.
	return (len(call.Arguments) == 0 || slices.ContainsFunc(call.Arguments, func(a CallArgument) bool { return a.Type.Valid() })) && p.ordinaryLiteralBoundary(call)
}

func (p IndexedProgram) ordinaryLiteralBoundary(call CallExpr) bool {
	// Construction has separate applicability and deferred lowering rules.
	if !call.completeResultCall() || call.Indirect != nil || (call.Qualifier == "" || call.Name == "new") && p.callConstructorType(call).Valid() {
		return false
	}
	seen := make(map[TypeID]bool)
	for _, arg := range call.Arguments {
		if arg.Literal.Valid() {
			continue
		}
		if !p.concreteProjectionType(arg.Type, seen) {
			return false
		}
	}
	for range p.visibleFunctions(call) {
		return true
	}
	return false
}

func (p IndexedProgram) callResolutionFailures(call CallExpr, result CallCandidateResult, reportNoMatch bool) ([]Diagnostic, bool) {
	var ds []Diagnostic
	if len(result.RequirementFailures) > 0 && (len(call.SelectorTypes) == 0 || p.visibleArrayGeneric(call)) {
		for _, failure := range result.RequirementFailures {
			ds = append(ds, failure.Diagnostic)
		}
		return ds, false
	}
	if len(call.SelectorTypes) == 0 {
		if p.visibleArrayGeneric(call) {
			ds = append(ds, parsedCallDiagnostic(call.Origin, "GENERIC_ARRAY_MISMATCH", "arguments do not match the generic array shape or element bindings"))
		} else if d := p.nestedArrayMismatch(call); d != nil {
			ds = append(ds, *d)
		} else if d := p.arrayShapeMismatch(call); d != nil {
			ds = append(ds, *d)
		} else if p.visibleRest(call) {
			ds = append(ds, parsedCallDiagnostic(call.Origin, "REST_CALL_UNRESOLVED", "no applicable overload accepts the rest arguments"))
		} else if !call.Curry && reportNoMatch {
			// Only body publication can identify the first failed entry call.
			if p.possibleEntryRange(call) {
				return nil, true
			}
			ds = append(ds, unresolvedTemplateCall(call))
		}
	}
	if len(call.SelectorTypes) > 0 {
		ds = append(ds, Diagnostic{
			Severity: SeverityError,
			Code:     "OVERLOAD_CALL_UNRESOLVED",
			Message:  fmt.Sprintf("no overload of %q matches call-site selectors", callLabel(call)),
			Origin:   call.Origin,
		})
	}
	return ds, false
}
