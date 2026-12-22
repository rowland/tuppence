package ir

// Expressions are fixed during call collection. The sparse prefix is indexed
// by first position; appendCall verifies that the suffix is one consecutive
// run starting at next. Its length lives in each trial's own slice header.
type callPositions struct {
	calls     map[ExprID]int
	baseCalls int
	next      ExprID
}

func indexCalls(p IndexedProgram) callPositions {
	return callPositions{positions(p.Calls, func(c CallExpr) ExprID { return c.ID }), len(p.Calls), p.scanNextCallExprID()}
}

func (p *IndexedProgram) appendCall(call CallExpr) {
	irregular := p.index != nil && (call.ID != p.nextCallExprID() || call.ID+1 == 0)
	p.Calls = append(p.Calls, call)
	if irregular {
		// Preserve scan semantics for non-allocator IDs and overflow. Do not
		// change a shared query or any sibling probe's positions.
		x := *p.index
		x.callPositions = indexCalls(*p)
		p.index = &x
	}
	p.installCallResult(call)
}
