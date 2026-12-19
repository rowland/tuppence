package ir

import (
	"reflect"

	"github.com/rowland/tuppence/tup/ast"
)

// Check the actual parameter return on a Bool truth predicate. Neither the
// predicate's name nor its signature alone proves that the test is identity.
func (p IndexedProgram) truthIdentity(fn Function, name string) bool {
	if name == "" || len(fn.Parameters) != 1 || fn.Parameters[0].Name != name || fn.Parameters[0].Type != fn.Result || p.IntrinsicStorage(fn.Result) != StorageBOOL {
		return false
	}
	truth, ok := p.PlanTruthTest(fn.Result)
	return ok && truth.Mode == TruthPredicate && truth.Predicate == fn.ID
}

// CheckedConditional evaluates Condition once, applies Truth to that result,
// and returns only the selected arm. Parameter positions are one-based.
type CheckedConditional struct {
	Owner       FunctionID
	Scope       ScopeID
	Origin      Span
	Condition   BodyOperation
	Truth       TruthPlan
	True, False BodyOperation
}

func (p *IndexedProgram) checkConditional(fn Function, scope ScopeID, n *ast.IfExpression) *CheckedConditional {
	if n == nil || !n.HasElse || len(n.Blocks) != 2 || len(n.Conditions) != 1 || !p.checkedScalar(fn.Result) {
		return nil
	}
	cmp, ok := n.Conditions[0].(*ast.RelationalComparison)
	if !ok || cmp == nil || nilBodyNode(cmp.Left) || !signedInteger(cmp.Right) {
		return nil
	}
	predicate := map[ast.RelOp]string{ast.OpLt: "lt?", ast.OpGt: "gt?", ast.OpEq: "eq?"}[cmp.Operator]
	if predicate == "" {
		return nil
	}
	c := &CheckedConditional{Owner: fn.ID, Scope: scope, Origin: parsedFunctionOriginNode(n, p.SourceFiles).Primary}
	name := parsedCallArgumentValueName(cmp.Left)
	pos := namedParameterIndex(fn.Parameters, name)
	if name == "" || pos < 0 || !p.checkedScalar(fn.Parameters[pos].Type) {
		return nil
	}
	right, ok := p.parsedCallArgumentFromExpression(scope, fn.Origin, cmp.Right, fn.ID)
	if !ok {
		return nil
	}
	lhs := parsedFunctionOriginNode(cmp.Left, p.SourceFiles).Primary
	rhs := parsedFunctionOriginNode(cmp.Right, p.SourceFiles).Primary
	// RelationalComparison itself has no parser span.
	at := Span{File: lhs.File, Start: lhs.Start, End: rhs.End}
	call := CallExpr{ID: p.nextCallExprID(), Scope: scope, Name: predicate, Origin: Origin{Primary: at}, Arguments: []CallArgument{{Type: fn.Parameters[pos].Type}, right}}
	// Do not leak a comparison call or storage constructors on a failed match.
	trial := p.constructorProbe()
	if !trial.recordCallExpr(call, nil, nil) {
		return nil
	}
	trial.prepareCallLiterals(call)
	c.Condition = BodyOperation{Origin: at, Call: call.ID, Uses: []BodyUse{{Name: name, Parameter: pos + 1, Origin: lhs}, {Origin: rhs}}}
	fn.Conditional = c
	// The comparison executes even when an arm cannot be lowered.
	if !trial.resolveCondition(fn, c) {
		return nil
	}
	if d := c.effectError(fn); d != nil {
		p.Diagnostics = append(p.Diagnostics, *d)
		return nil
	}
	for j, arm := range []*BodyOperation{&c.True, &c.False} {
		block := n.Blocks[j]
		if block == nil || block.Body == nil || len(block.Body.Statements) != 0 {
			return nil
		}
		expr := block.Body.Expression
		if nilBodyNode(expr) || !signedInteger(expr) && parsedCallArgumentValueName(expr) == "" {
			return nil
		}
		b := CheckedBody{Scope: scope}
		b.observe(&trial, fn, expr, 0, true, nil)
		if b.Unsupported.Valid() || b.Result != 1 || b.scalarResultError(fn) != nil {
			return nil
		}
		*arm = b.Operations[0]
	}
	if !trial.validConditionalArms(fn, c) {
		return nil
	}
	c.Condition.Plan.detachBodySources()
	p.publishProbe(trial)
	return c
}

func (c CheckedConditional) effectError(fn Function) *Diagnostic {
	b := CheckedBody{Operations: []BodyOperation{c.Condition}}
	return b.effectError(fn.Effect)
}

func (p IndexedProgram) validConditional(fn Function) bool {
	c := *fn.Conditional
	return p.resolveCondition(fn, &c) && c.effectError(fn) == nil && p.validConditionalArms(fn, &c) &&
		c.Truth == fn.Conditional.Truth && reflect.DeepEqual(c.Condition, fn.Conditional.Condition)
}

// Rebuild the call and truth plans from the structural links alone.
func (p IndexedProgram) resolveCondition(fn Function, c *CheckedConditional) bool {
	decl, ok := p.findDeclaration(fn.Declaration)
	span := fn.Origin.Primary
	if !ok || !fn.Valid() || !p.straightLineSignature(fn) || !p.checkedScalar(fn.Result) ||
		span.File != c.Origin.File || span.Start >= c.Origin.Start || c.Origin.End >= span.End {
		return false
	}
	scope, found := p.functionBodyScope(fn.ID)
	if !found {
		scope = decl.Scope
	}
	if scope != c.Scope {
		return false
	}
	for _, in := range p.Intrinsics {
		if in.Owner == fn.ID {
			return false
		}
	}
	op := c.Condition
	if op.Name != "" || len(op.Uses) != 2 || op.Uses[0].Parameter == 0 || op.Uses[1].Parameter != 0 ||
		op.Origin.Start != op.Uses[0].Origin.Start || op.Origin.End != op.Uses[1].Origin.End ||
		// The parameter must be separated from the if keyword.
		uint64(c.Origin.Start)+3 > uint64(op.Origin.Start) || op.Uses[0].Origin.End >= op.Uses[1].Origin.Start {
		return false
	}
	// The comparison is not the function result. Each arm independently is.
	b := CheckedBody{Scope: scope, Operations: []BodyOperation{op}}
	if !p.validBodyOperations(fn, &b, c.Origin) {
		return false
	}
	call, ok := p.findCall(op.Call)
	if !ok || call.Callee != 0 || (call.Name != "lt?" && call.Name != "gt?" && call.Name != "eq?") || call.Qualifier != "" || len(call.SelectorTypes) != 0 || len(call.LocalTemplates) != 0 ||
		call.Arguments[0].Name != "" || call.Arguments[1].Name != "" || call.Arguments[0].Ordinal != nil || call.Arguments[1].Ordinal != nil {
		return false
	}
	// Equality needs two bytes between operands, not just one as for < and >.
	if call.Name == "eq?" && uint64(op.Uses[0].Origin.End)+2 > uint64(op.Uses[1].Origin.Start) {
		return false
	}
	r := p.FindCallCandidatesWithResolution(call)
	target, ok := p.checkedTarget(r)
	boolean, visible := p.ResolveTypeName(scope, "Bool")
	if !ok || !visible || target.Result != boolean || p.IntrinsicStorage(boolean) != StorageBOOL ||
		len(target.Parameters) != 2 || !p.checkedScalar(target.Parameters[0].Type) || !p.checkedScalar(target.Parameters[1].Type) {
		return false
	}
	plan, ok := p.ResolveCallPlan(r.Call, target.ID)
	if !ok || plan.Arguments[0].Adaptation != AdaptExact || plan.Arguments[1].Adaptation != AdaptLiteral || plan.Arguments[1].Storage != StorageI64 {
		return false
	}
	c.Condition.Plan, c.Condition.Result, c.Condition.Effect = plan, target.Result, target.Effect
	c.Truth, ok = p.PlanTruthTest(target.Result)
	return ok && c.Truth.Mode == TruthPredicate
}

func (p IndexedProgram) validConditionalArms(fn Function, c *CheckedConditional) bool {
	// Even without trivia the arms are separated by "}else{".
	if c.Condition.Origin.End >= c.True.Origin.Start || uint64(c.True.Origin.End)+6 > uint64(c.False.Origin.Start) ||
		c.False.Origin.End >= c.Origin.End {
		return false
	}
	for _, arm := range []BodyOperation{c.True, c.False} {
		b := CheckedBody{Scope: c.Scope, Operations: []BodyOperation{arm}, Result: 1}
		if arm.Call != 0 || !p.validBodyOperations(fn, &b, c.Origin) {
			return false
		}
		// A runtime branch defaults before joining, never from the return annotation.
		if arm.Integer != nil {
			if id, ok := p.defaultLiteralType(c.Scope, *arm.Integer); !ok || id != fn.Result {
				return false
			}
		} else if arm.Uses[0].Name == "it" {
			return false
		}
	}
	return true
}
