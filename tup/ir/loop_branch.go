package ir

import "github.com/rowland/tuppence/tup/ast"

// LoopBranch tests a prefix comparison in the normal exit frame. Each
// expression has its own definitions and sees the same outer bindings.
type LoopBranch struct {
	Origin      Span
	Condition   BodyUse
	Truth       TruthPlan
	True, False CheckedRegion
	producer    ExprID
}

func (r bodyReads) loopTerminal(l *CheckedLoop, e ast.Expression, slots loopComparisons) bool {
	n, _ := e.(*ast.IfExpression)
	test := choiceCondition(n)
	if test == nil || !n.HasElse || len(n.Blocks) != 2 || slots == nil {
		value, ok := r.region(e)
		l.Terminal = &value
		return ok && value.Switch == nil
	}
	c := &LoopBranch{Origin: l.nextOrigin}
	at := parsedFunctionOriginNode(test, r.p.SourceFiles).Primary
	invalid := r.invalid(test, nil)
	var b CheckedBody
	c.Condition, _ = b.reference(*r.fn, parsedCallArgumentValueName(test), at)
	def, found := slots.comparison(*r.fn, nil, 0, c.Condition)
	ready := false
	if found && !invalid {
		c.producer = def.Call
		c.Truth, ready = r.p.comparisonTruth(r.scope, def, nil)
	}
	for i, arm := range []*CheckedRegion{&c.True, &c.False} {
		block := n.Blocks[i]
		if block == nil || block.Body == nil {
			ready = false
			continue
		}
		if len(block.Body.Statements) != 0 {
			r.checkArm(block.Body)
			ready = false
			continue
		}
		value, ok := r.region(block.Body.Expression)
		*arm = value
		ready = ready && ok && value.Switch == nil
	}
	l.Terminal, l.Branch = nil, c
	return ready
}

func (p IndexedProgram) validLoopBranch(fn Function, scope ScopeID, c *LoopBranch, slots loopComparisons) bool {
	u := c.Condition
	def, found := slots.comparison(fn, nil, 0, u)
	if !found || def.Call != c.producer || !c.Origin.contains(u.Origin) || u.Origin.Start <= c.Origin.Start || u.Origin.End-u.Origin.Start != uint32(len(u.Name)) {
		return false
	}
	truth, ok := p.comparisonTruth(scope, def, nil)
	if !ok || truth != c.Truth {
		return false
	}
	prev := u.Origin.End
	for _, arm := range []CheckedRegion{c.True, c.False} {
		if !c.Origin.contains(arm.Origin) || arm.Origin.Start <= prev || arm.Origin.End >= c.Origin.End || arm.Switch != nil || !p.validRegion(fn, scope, arm) {
			return false
		}
		prev = arm.Origin.End
	}
	return true
}
