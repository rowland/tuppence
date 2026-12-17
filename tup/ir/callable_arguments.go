package ir

import (
	"slices"

	"github.com/rowland/tuppence/tup/ast"
)

// Retain bare function names until slot mapping gives each one a signature.
// Argument order is source order, including when labels reorder the slots.
func (p *IndexedProgram) recordCallableArguments(head CallExpr, node *ast.FunctionCall, owner FunctionID) bool {
	var family []Function
	onlyCallable := true
	for _, fn := range p.Functions {
		decl, ok := p.Declarations.Find(fn.Declaration)
		if !ok {
			continue
		}
		if _, visible := p.callVisibilityDistance(head, decl); !visible {
			continue
		}
		if fn.Generic || fn.Any || !slices.ContainsFunc(fn.Parameters, func(param FunctionParameter) bool { t, _ := p.Types.Find(param.Type); return t.Callable != nil }) {
			onlyCallable = false
			continue
		}
		family = append(family, fn)
	}
	if len(family) == 0 {
		return false
	}
	rest := p.visibleRest(head)
	if node.FunctionBlock != nil {
		if rest {
			return false
		}
		p.Diagnostics = append(p.Diagnostics, parsedCallDiagnostic(head.Origin, "CALLABLE_BLOCK_UNSUPPORTED", "trailing closures on ordinary calls are not yet checked"))
		return true
	}
	var names []string
	args, curry, ok := lowerArguments(node.Arguments, func(expr ast.Expression) (CallArgument, bool) {
		a, found := p.parsedCallArgumentFromExpression(head.Scope, head.Origin, expr, owner)
		name := ""
		if !found {
			name = parsedBareName(expr)
		}
		names = append(names, name)
		return a, found || name != ""
	})
	if !ok || curry || (rest && !slices.ContainsFunc(names, func(s string) bool { return s != "" })) {
		return false
	}
	if d := applyASTCallSiteSelectors(*p, head.Scope, node, p.SourceFiles, &head); d != nil {
		p.Diagnostics = append(p.Diagnostics, *d)
		return true
	}
	head.ID = p.nextCallExprID()
	head.Arguments = args
	var winner *IndexedProgram
	var attempted, ambiguous bool
	for _, fn := range family {
		if !callMatchesOverloadSelectorPrefix(head, fn) {
			continue
		}
		call := head
		call.Arguments = slices.Clone(args)
		actual := 0
		if !mapCallArgumentSlots(call, fn.Parameters, func(a CallArgument, slot int) bool {
			i := actual
			actual++
			typ, _ := p.Types.Find(fn.Parameters[slot].Type)
			if typ.Callable == nil {
				return names[i] == ""
			}
			attempted = true
			if names[i] == "" {
				return a.Type == typ.ID
			}
			id := p.callbackFunction(call.Scope, names[i], typ.Callable)
			if !id.Valid() {
				return false
			}
			call.Arguments[i].Type = typ.ID
			call.Arguments[i].Callback = &CallbackValue{Function: id, Name: names[i]}
			return true
		}) {
			continue
		}
		trial := p.constructorProbe()
		trial.provideCallLiterals(call, fn.Parameters)
		if !slices.Contains(trial.FindCallCandidatesWithResolution(call).Functions, fn.ID) {
			continue
		}
		if winner != nil {
			ambiguous = true
			break
		}
		trial.Calls = append(slices.Clip(trial.Calls), call)
		winner = &trial
	}
	if !ambiguous && winner != nil {
		*p = *winner
		return true
	}
	if (!attempted && !onlyCallable) || len(p.FindCallCandidates(head)) > 0 {
		return false
	}
	code, msg := "CALLABLE_REFERENCE", "expected a unique compatible function reference"
	if rest {
		code, msg = "REST_CALLBACK_MISMATCH", "arguments do not match a rest overload with a final callable"
	}
	p.Diagnostics = append(p.Diagnostics, parsedCallDiagnostic(head.Origin, code, msg))
	return true
}
