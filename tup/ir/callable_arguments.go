package ir

import (
	"slices"

	"github.com/rowland/tuppence/tup/ast"
)

// Retain bare function names until slot mapping gives each one a signature.
// Argument order is source order, including when labels reorder the slots.
func (p *IndexedProgram) recordCallableArguments(head CallExpr, node *ast.FunctionCall, owner FunctionID, site parsedCallSite) bool {
	var family []functionRoute
	onlyCallable := true
	rest := false
	for i, distance := range p.visibleFunctions(head) {
		fn := p.functionAt(i)
		rest = rest || fn.hasRest()
		if fn.Generic || fn.Any || !slices.ContainsFunc(fn.Parameters, func(param FunctionParameter) bool { t, _ := p.findType(param.Type); return t.Callable != nil }) {
			onlyCallable = false
			continue
		}
		family = append(family, functionRoute{i, distance})
	}
	block := node.FunctionBlock
	if len(family) == 0 && (block == nil || !rest) {
		return false
	}

	if block != nil && (block.Body == nil || !scalarStatements(block.Body.Statements) || block.Body.Expression == nil) {
		code := "CLOSURE_BODY_UNSUPPORTED"
		if rest {
			code = "REST_BLOCK_BODY_UNSUPPORTED"
		}
		p.Diagnostics = append(p.Diagnostics, parsedCallDiagnostic(head.Origin, code, "expected scalar bindings, direct return guards and a final expression"))
		return true
	}
	var names []string
	computed := false
	args, curry, ok := lowerArguments(node.Arguments, func(expr ast.Expression) (CallArgument, bool) {
		// A computed callable is a typed operand, not a declaration reference.
		// Keep its edge even when a sibling needs contextual specialization.
		var value CallArgument
		if local, seen := site.templates[parsedCallArgumentValueName(expr)]; seen {
			if !local.computedFor(owner) {
				return CallArgument{}, false
			}
			value.Type = local.computed
		} else if nestedBodyCall(expr) {
			value, _ = p.nestedCallArgument(head.Scope, expr, true)
		}
		if value.Type.Valid() {
			computed = true
			names = append(names, "")
			return value, true
		}
		a, found := p.parsedCallArgumentFromExpression(head.Scope, head.Origin, expr, owner)
		name := ""
		if !found {
			name = parsedBareName(expr)
			if name != "" && p.localValueVisible(head.Scope, site, owner, name) {
				return CallArgument{}, false
			}
		}
		names = append(names, name)
		return a, found || name != ""
	})
	if block != nil {
		if !ok || curry {
			p.Diagnostics = append(p.Diagnostics, parsedCallDiagnostic(head.Origin, "CLOSURE_ARGUMENTS", "expected complete call arguments before the block"))
			return true
		}
		args = append(args, CallArgument{})
		names = append(names, "")
	}
	if !ok || curry || (block == nil && (rest || computed) && !slices.ContainsFunc(names, func(s string) bool { return s != "" })) {
		return false
	}
	if d := applyASTCallSiteSelectors(*p, head.Scope, node, p.SourceFiles, &head); d != nil {
		p.Diagnostics = append(p.Diagnostics, *d)
		return true
	}
	head.ID = p.nextCallExprID()
	head.Arguments = args
	// Different expected signatures can produce different valid typed calls.
	// Rank those interpretations together before publishing a single probe.
	var viable []FunctionID
	trials := make(map[FunctionID]IndexedProgram)
	best := int(^uint(0) >> 1)
	var attempted, failedBody, checkedBody bool
	var failure Origin
	for _, route := range family {
		fn := p.functionAt(route.position)
		if !callMatchesOverloadSelectorPrefix(head, fn) {
			continue
		}
		call := head
		call.Arguments = slices.Clone(args)
		// A trailing closure follows even a named suffix; reserve the last
		// formal by ordinal without reordering any written arguments.
		if block != nil && len(args) > 1 {
			prev := args[len(args)-2]
			if prev.Name != "" || prev.Ordinal != nil {
				last := len(fn.Parameters) - 1
				call.Arguments[len(args)-1].Ordinal = &last
			}
		}
		trial := p.constructorProbe()
		actual := 0
		if !mapCallArgumentSlots(call, fn.Parameters, func(a CallArgument, slot int) bool {
			i := actual
			actual++
			typ, _ := p.findType(fn.Parameters[slot].Type)
			trailing := block != nil && i == len(args)-1
			if typ.Callable == nil {
				return !trailing && names[i] == ""
			}
			attempted = true
			if !trailing && names[i] == "" {
				return p.exactValueType(a.Type, typ.ID)
			}
			cb := &CallbackValue{Name: names[i]}
			if trailing {
				if slot != len(fn.Parameters)-1 {
					return false
				}
				e := &ScalarSpecialization{Owner: owner, Site: parsedFunctionOriginNode(block, p.SourceFiles)}
				if !trial.bindInputs(e, typ.Callable, block) {
					return false
				}
				if at, ok := trial.specializeScalar(call, typ.Callable, e, block.Body, site.prefix); !ok {
					if !failedBody {
						failure = at
					} else if failure.Primary != at.Primary {
						failure = head.Origin
					}
					failedBody = true
					return false
				}
				checkedBody = true
				cb.Expression = e
			} else if id := p.callbackFunction(call.Scope, names[i], typ.Callable); id.Valid() {
				cb.Function = id
			} else {
				id := p.genericReference(call.Scope, names[i], typ.Callable)
				def, ok := p.findFunction(id)
				if !ok {
					return false
				}
				e := &ScalarSpecialization{Owner: id, Definition: id, Site: def.Origin}
				for _, param := range def.Parameters {
					e.Parameters = append(e.Parameters, param.Name)
				}
				if _, ok := trial.specializeScalar(call, typ.Callable, e, site.definitions[id], nil); !ok {
					return false
				}
				cb.Expression = e
			}
			call.Arguments[i].Type = typ.ID
			call.Arguments[i].Callback = cb
			return true
		}) {
			continue
		}
		trial.provideCallLiterals(call, fn.Parameters)
		if !slices.Contains(trial.FindCallCandidatesWithResolution(call).Functions, fn.ID) {
			continue
		}
		distance := route.distance
		if distance > best {
			continue
		}
		if distance < best {
			best = distance
			viable = nil
		}
		viable = append(viable, fn.ID)
		trial.Calls = slices.Clip(trial.Calls)
		trial.appendCall(call)
		trials[fn.ID] = trial
	}
	viable = p.preferFixed(head, viable)
	if len(viable) == 1 {
		p.publishProbe(trials[viable[0]])
		// Only inline callable results participate here. Other callback calls
		// retain their existing specialized body and execution plans.
		if p.inlineCallableResult(viable[0]) {
			site.recordResult(head.ID, computed)
		}
		return true
	}
	if block == nil && ((!attempted && !onlyCallable) || len(p.FindCallCandidates(head)) > 0) {
		return false
	}
	code, msg := "CALLABLE_REFERENCE", "expected a unique compatible function reference"
	if rest {
		code, msg = "REST_CALLBACK_MISMATCH", "arguments do not match a rest overload with a final callable"
	}
	at := head.Origin
	if block != nil {
		if !rest {
			code, msg = "CLOSURE_SIGNATURE", "no unique matching trailing callable signature"
		}
		if failedBody && !checkedBody {
			code, msg = "CLOSURE_EXPRESSION", "expected a pure scalar expression matching the callback result type"
			if rest {
				code = "REST_BLOCK_EXPRESSION"
			}
			if failure.Valid() && head.Origin.Primary.contains(failure.Primary) {
				at = failure
			}
		}
	}
	p.Diagnostics = append(p.Diagnostics, parsedCallDiagnostic(at, code, msg))
	return true
}

func (p IndexedProgram) inlineCallableResult(id FunctionID) bool {
	fn, _ := p.findFunction(id)
	result, _ := p.findType(fn.Result)
	return result.Kind == TypeCallable
}

// A hidden producer must not supply a callback signature to another call.
// Check the selected overload, not unrelated declarations of the same name.
func (p IndexedProgram) returnsInlineCallable(call CallExpr) bool {
	ids := p.FindCallCandidates(call)
	return len(ids) == 1 && p.inlineCallableResult(ids[0])
}
