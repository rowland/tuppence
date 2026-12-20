package ir

import "github.com/rowland/tuppence/tup/ast"

// Bounded signatures must reject invalid bodies before their batch escapes.
// The same check runs in the body phase, where call identities are stable.
// Never publish a prefix, including constructors created by literal probes.
func (p *IndexedProgram) checkSwitchBody(fn Function, scope ScopeID, n *ast.SwitchExpression, body *parsedCallBody) *CheckedSwitch {
	publish := body != nil
	if fn.Effect != EffectPure || fn.Any || fn.Cast || !p.checkedScalar(fn.Result) || publish && !p.switchSignature(fn) {
		return nil
	}
	integer, ok := p.ResolveTypeName(scope, "Int")
	if !ok || integer != fn.Result {
		return nil
	}
	trial := p.guardProbe()
	trial.ensureStorageConstructor(integer)
	reads := bodyReads{p: &trial, fn: &fn, scope: scope, env: templateEnvironment{}, operands: operandResults{}}
	if publish && !fn.Generic {
		reads.complete, reads.moduleNames = true, body.moduleNames
	}
	root := reads.selection(n)
	if root == nil {
		return nil
	}
	if len(trial.Diagnostics) != len(p.Diagnostics) {
		if reads.complete {
			p.Diagnostics = trial.Diagnostics
		}
		return nil
	}
	fn.selection = root
	if !fn.Valid() || !trial.validSelection(fn, root, scope, fn.Origin.Primary) {
		return nil
	}
	if publish {
		// A shadowing call was checked as a normal call. It cannot authorize
		// specialization of the bounded declaration as a layout query.
		if fn.Generic {
			for _, c := range trial.Calls[len(p.Calls):] {
				if c.Qualifier == "" && c.Name == "sizeof" {
					return nil
				}
			}
		}
		p.publishProbe(trial)
	}
	return root
}

func (r bodyReads) selection(n *ast.SwitchExpression) *CheckedSwitch {
	if n == nil || len(n.Cases) == 0 || n.ElseBlock == nil {
		return nil
	}
	s := &CheckedSwitch{Origin: parsedFunctionOriginNode(n, r.p.SourceFiles).Primary, Result: r.fn.Result, owner: r.fn.ID, scope: r.scope}
	var ok bool
	s.Equal, s.Truth, ok = r.p.switchTest(*r.fn, r.scope)
	if !ok {
		return nil
	}
	s.Subject, ok = r.region(n.Expression)
	if !ok {
		return nil
	}
	for _, item := range n.Cases {
		if item == nil {
			return nil
		}
		var elements []ast.MatchElement
		switch c := item.Condition.(type) {
		case *ast.Constant:
			elements = []ast.MatchElement{c}
		case *ast.ListMatch:
			if c == nil || len(c.Elements) < 2 {
				return nil
			}
			elements = c.Elements
		default:
			return nil
		}
		var arm CheckedCase
		for _, element := range elements {
			c, ok := element.(*ast.Constant)
			if !ok || c == nil {
				return nil
			}
			lit, ok := c.Value.(*ast.IntegerLiteral)
			if !ok || lit == nil {
				return nil
			}
			key, ok := r.region(lit)
			if !ok {
				return nil
			}
			arm.Keys = append(arm.Keys, key)
		}
		arm.Body, ok = r.blockRegion(item.Body)
		if !ok {
			return nil
		}
		s.Cases = append(s.Cases, arm)
	}
	fallback, ok := r.blockRegion(n.ElseBlock)
	if !ok {
		return nil
	}
	s.Else = &fallback
	return s
}

func (r bodyReads) blockRegion(b *ast.FunctionBlock) (CheckedRegion, bool) {
	if b == nil || b.Parameters != nil || b.Body == nil || len(b.Body.Statements) != 0 {
		return CheckedRegion{}, false
	}
	return r.region(b.Body.Expression)
}

func (p IndexedProgram) switchTest(fn Function, scope ScopeID) (FunctionID, TruthPlan, bool) {
	boolean, ok := p.ResolveTypeName(scope, "Bool")
	if !ok || namedParameterIndex(fn.Parameters, "eq?") >= 0 {
		return 0, TruthPlan{}, false
	}
	a := CallArgument{Type: fn.Result}
	call := CallExpr{Scope: scope, Origin: fn.Origin, Name: "eq?", Arguments: []CallArgument{a, a}}
	result := p.FindCallCandidatesWithResolution(call)
	if len(result.Functions) != 1 || result.OverloadAmbiguity != nil {
		return 0, TruthPlan{}, false
	}
	equal := result.Functions[0]
	f, ok := p.findFunction(equal)
	if !ok || f.Generic || f.hasRest() || f.Effect != EffectPure || f.Result != boolean || len(f.Parameters) != 2 {
		return 0, TruthPlan{}, false
	}
	plan, ok := p.ResolveCallPlan(result.Call, equal)
	if !ok || len(plan.Arguments) != 2 || plan.Arguments[0].Adaptation != AdaptExact || plan.Arguments[1].Adaptation != AdaptExact {
		return 0, TruthPlan{}, false
	}
	// Truth belongs to the result type. Its predicate can be private to the
	// defining module, not a callable binding at the switch site.
	truth, ok := p.PlanTruthTest(boolean)
	return equal, truth, ok && equal.Valid()
}
