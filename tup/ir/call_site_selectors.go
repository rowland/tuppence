package ir

import (
	"fmt"

	"github.com/rowland/tuppence/tup/ast"
)

// resolveCallSiteOverloadSelectors resolves call-site bracket types at the call's scope.
// Selectors are return-first overload prefixes (not generic binder declarations).
func (p IndexedProgram) resolveCallSiteOverloadSelectors(scope ScopeID, selectors []ast.FunctionParameterType, origin Origin, files SourceFileTable) ([]TypeID, *Diagnostic) {
	if len(selectors) == 0 {
		return nil, nil
	}
	resolved := make([]TypeID, 0, len(selectors))
	for _, selector := range selectors {
		nodeOrigin := origin
		if selector != nil {
			nodeOrigin = parsedFunctionOriginNode(selector, files)
			if !nodeOrigin.Valid() {
				nodeOrigin = origin
			}
		}
		selected, diagnostic := p.resolveOverloadSelectorTypeReference(scope, selector, nodeOrigin)
		if diagnostic != nil {
			return nil, diagnostic
		}
		resolved = append(resolved, selected)
	}
	return resolved, nil
}

// overloadSelectorsForASTCall resolves FunctionCall.ParameterTypes for overload resolution.
func (p IndexedProgram) overloadSelectorsForASTCall(scope ScopeID, call *ast.FunctionCall, files SourceFileTable) ([]TypeID, *Diagnostic) {
	if call == nil || call.ParameterTypes == nil || len(call.ParameterTypes.Parameters) == 0 {
		return nil, nil
	}
	origin := parsedFunctionOriginNode(call, files)
	return p.resolveCallSiteOverloadSelectors(scope, call.ParameterTypes.Parameters, origin, files)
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
	return p.resolveCallSiteOverloadSelectors(scope, call.ParameterTypes.Parameters, origin, files)
}

// applyASTCallSiteSelectors fills call.SelectorTypes from a parsed call when present.
func applyASTCallSiteSelectors(p IndexedProgram, scope ScopeID, call *ast.FunctionCall, files SourceFileTable, site *CallExpr) *Diagnostic {
	if site == nil || call == nil {
		return nil
	}
	selectors, diagnostic := p.overloadSelectorsForASTCall(scope, call, files)
	if diagnostic != nil {
		return diagnostic
	}
	site.SelectorTypes = selectors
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
	site.SelectorTypes = selectors
	return nil
}

// recordCallExpr installs a call after optional AST overload brackets are resolved to TypeIDs.
func (p *IndexedProgram) recordCallExpr(call CallExpr, astCall *ast.FunctionCall, astCtor *ast.TypeConstructorCall) bool {
	if !call.Valid() {
		return false
	}
	if astCall != nil {
		if diagnostic := applyASTCallSiteSelectors(*p, call.Scope, astCall, p.SourceFiles, &call); diagnostic != nil {
			p.Diagnostics = append(p.Diagnostics, *diagnostic)
			return false
		}
	}
	if astCtor != nil {
		if diagnostic := applyASTTypeConstructorCallSiteSelectors(*p, call.Scope, astCtor, p.SourceFiles, &call); diagnostic != nil {
			p.Diagnostics = append(p.Diagnostics, *diagnostic)
			return false
		}
	}
	p.Calls = append(p.Calls, call)
	return true
}

// appendRecordedCallOverloadDiagnostics records ambiguity for each stored call site.
func (p *IndexedProgram) appendRecordedCallOverloadDiagnostics() {
	deferred := make(map[FunctionID][]CallExpr)
	for _, site := range p.Calls {
		if site.DeferredOwner.Valid() {
			deferred[site.DeferredOwner] = append(deferred[site.DeferredOwner], site)
		}
	}
	seen := make(map[ExprID]struct{}, len(p.Calls))
	for _, call := range p.Calls {
		if !call.Valid() || call.Indexed != nil || call.DeferredOwner.Valid() {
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
		// Revisit brackets in a generic body only when a unique caller has
		// supplied concrete bindings. Never rewrite the shared body.
		if len(result.Functions) == 1 && len(result.GenericBindings) == 1 && !result.GenericBindings[0].Deferred {
			for _, site := range deferred[result.Functions[0]] {
				if _, diag := p.ResolveBracketCall(site, result.GenericBindings[0].GenericCallBindings); diag != nil {
					p.Diagnostics = append(p.Diagnostics, *diag)
				}
			}
		}
		if len(result.Functions) == 0 && len(result.RequirementFailures) > 0 && (len(call.SelectorTypes) == 0 || p.visibleArrayGeneric(call)) {
			for _, failure := range result.RequirementFailures {
				p.Diagnostics = append(p.Diagnostics, failure.Diagnostic)
			}
			continue
		}
		if len(result.Functions) == 0 && len(call.SelectorTypes) == 0 {
			if p.visibleArrayGeneric(call) {
				p.Diagnostics = append(p.Diagnostics, parsedCallDiagnostic(call.Origin, "GENERIC_ARRAY_MISMATCH", "arguments do not match the generic array shape or element bindings"))
			} else if d := p.nestedArrayMismatch(call); d != nil {
				p.Diagnostics = append(p.Diagnostics, *d)
			} else if d := p.arrayShapeMismatch(call); d != nil {
				p.Diagnostics = append(p.Diagnostics, *d)
			}
		}
		if len(result.Functions) == 0 && len(call.SelectorTypes) > 0 {
			p.Diagnostics = append(p.Diagnostics, Diagnostic{
				Severity: SeverityError,
				Code:     "OVERLOAD_CALL_UNRESOLVED",
				Message:  fmt.Sprintf("no overload of %q matches call-site selectors", callLabel(call)),
				Origin:   call.Origin,
			})
		}
	}
}
