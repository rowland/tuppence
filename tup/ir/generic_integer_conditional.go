package ir

import (
	"slices"

	"github.com/rowland/tuppence/tup/ast"
)

// Collect both terminal regions privately. A single operation per arm fits
// CheckedConditional without flattening the selected call into its prefix.
func (p *IndexedProgram) checkIntegerConditional(body parsedCallBody, original, fn Function, n *ast.IfExpression) bool {
	if n == nil || !n.HasElse || len(n.Conditions) != 1 || len(n.Blocks) != 2 || len(fn.Parameters) != 1 || fn.Parameters[0].Name == "it" {
		return false
	}
	trial := p.guardProbe()
	trial.Functions[body.index] = fn
	c := &CheckedConditional{Owner: fn.ID, Scope: body.callScope, Origin: parsedFunctionOriginNode(n, p.SourceFiles).Primary}
	expr, _ := n.Conditions[0].(ast.Expression)
	test := trial.comparison(fn, c, expr, nil)
	if test == nil || !trial.resolveCondition(fn, c, test) {
		return false
	}
	c.Condition = *test
	c.Condition.Plan.detachBodySources()
	reads := bodyReads{p: &trial, fn: &fn, scope: c.Scope, env: templateEnvironment{}, operands: operandResults{}}
	for i, arm := range []*BodyOperation{&c.True, &c.False} {
		block := n.Blocks[i]
		if block == nil || block.Body == nil || len(block.Body.Statements) != 0 {
			return false
		}
		region, ok := reads.region(block.Body.Expression)
		if !ok || len(region.Operations) != 1 || region.Switch != nil || !trial.validRegion(fn, c.Scope, region) {
			return false
		}
		*arm = region.Operations[0]
	}
	if len(trial.Diagnostics) != len(p.Diagnostics) || len(trial.Types) != len(p.Types) {
		return false
	}
	c.namedOperands = c.collectNamedOperands()
	original.Conditional = c
	trial.Functions[body.index] = original
	if !trial.validConditional(original) {
		return false
	}
	p.publishProbe(trial)
	return true
}

// Check each concrete binary plan against its declaration-owned contract
// slot. Literal adaptation must select the same provider as (T,T).
func (p IndexedProgram) integerConditional(f Function, evidence []GenericOperationEvidence) (Function, bool) {
	c := *f.Conditional
	fn, ok := p.integerBodySignature(f, c.Scope)
	if !ok || len(fn.Parameters) != 1 || fn.Parameters[0].Name == "it" || len(c.Prefix) != 0 ||
		c.Next != nil || c.Right != nil || c.GuardReturn != (Span{}) || c.Condition.Call == 0 {
		return Function{}, false
	}
	for _, op := range []BodyOperation{c.Condition, c.True, c.False} {
		if !op.Call.Valid() {
			if op.Integer != nil || op.Sizeof != 0 {
				return Function{}, false
			}
			continue
		}
		call, found := p.findCall(op.Call)
		provider, known := p.findFunction(op.Plan.Function)
		if !found || !known || provider.Generic || op.Effect != EffectPure || len(call.Arguments) != 2 || call.Qualifier != "" || call.Shorthand || len(call.SelectorTypes) != 0 {
			return Function{}, false
		}
		result := op.Result
		if result == fn.Result {
			result = f.Result
		}
		needed := OperationRequirement{Name: call.Name, Parameters: []TypeID{f.Result, f.Result}, Result: result, Effect: EffectPure}
		j := slices.IndexFunc(f.Requirements, func(r OperationRequirement) bool { return sameTupleOperation(r, needed) })
		if j < 0 || evidence != nil && evidence[j] != (GenericOperationEvidence{Candidate: f.ID, Operation: provider.ID}) {
			return Function{}, false
		}
		if evidence == nil {
			m := genericArgumentMatch{TypeArguments: []TypeID{fn.Result}}
			id, _, _ := p.checkDirectOperation(f, f.Requirements[j], c.Scope, m, 0)
			if id != provider.ID {
				return Function{}, false
			}
		}
	}
	return fn, p.validConditionalPaths(fn, true)
}
