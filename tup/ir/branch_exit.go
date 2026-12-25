package ir

import "github.com/rowland/tuppence/tup/ast"

// A sequence of return guards, optionally ending in a complete if expression.
// Each true path exits; only the false path reaches the next test. The last
// result is unconditional on the remaining path. No branch-local scope escapes.
type branchExits struct {
	prefix  int
	tests   []ast.Expression
	results []argumentTransfer
}

func (s transferSyntax) branchExits(stmts []ast.Statement, tail ast.Expression) *branchExits {
	if _, ok := tail.(*ast.IfExpression); !ok {
		if len(stmts) == 0 {
			return nil
		}
		if _, guard := stmts[len(stmts)-1].(*ast.IfExpression); !guard {
			return nil
		}
	}
	b := &branchExits{}
	add := func(expr ast.Expression) bool {
		expr = exitExpression(expr)
		ops, prop := s.transferOperands(expr)
		if len(ops) == 0 {
			ops = []ast.Expression{expr}
		}
		for _, op := range ops {
			if name := parsedBareName(op); name != "" {
				if name == "it" {
					return false
				}
				continue
			}
			if !s.simpleExitCall(op) {
				return false
			}
			args, ok := s.argumentCall(op)
			if !ok {
				return false
			}
			visitArgumentExpressions(args, func(v ast.Expression) {
				if parsedBareName(v) == "it" {
					ok = false
				}
			})
			if !ok {
				return false
			}
		}
		b.results = append(b.results, argumentTransfer{ops, prop})
		return true
	}
	branch := func(n *ast.IfExpression, final bool) bool {
		if n == nil || n.HasElse != final || len(n.Conditions) == 0 {
			return false
		}
		count := len(n.Conditions)
		if final {
			count++
		}
		if len(n.Blocks) != count {
			return false
		}
		for _, c := range n.Conditions {
			e, ok := c.(ast.Expression)
			if !ok || parsedBareName(e) == "" || parsedBareName(e) == "it" {
				return false
			}
			b.tests = append(b.tests, e)
		}
		for _, arm := range n.Blocks {
			if arm == nil || arm.Body == nil || len(arm.Body.Statements) != 0 || !final && !isReturnArm(arm.Body) || !add(arm.Body.Expression) {
				return false
			}
		}
		return true
	}
	for _, stmt := range stmts {
		if n, ok := stmt.(*ast.IfExpression); ok {
			if !branch(n, false) {
				return nil
			}
			continue
		}
		if len(b.tests) != 0 {
			return nil
		}
		name, rhs := immutableBinding(stmt)
		if name == nil {
			return nil
		}
		if _, ok := s.transferArguments(rhs); !ok {
			return nil
		}
		b.prefix++
	}
	if n, ok := tail.(*ast.IfExpression); ok {
		if !branch(n, true) {
			return nil
		}
	} else if len(b.tests) == 0 || !add(tail) {
		return nil
	}
	return b
}

// Keep checking written operands after a path stops. Only reachable, closed
// values are evidence; a missing type cannot establish an empty error set.
func (r bodyReads) bindBranchExits(b *branchExits, flow *initializerFlow, visit func(parsedCallSite)) ([]terminalExit, bool) {
	live, complete := !flow.stopped, true
	var exits []terminalExit
	for i, arm := range b.results {
		reached := live
		if i < len(b.tests) {
			test := r.bindTransfer(b.tests[i:i+1], false, visit)
			if live {
				step, ok := r.p.transferStep(test.typ, true, false)
				if !ok {
					if t, found := r.p.findType(test.typ); found && r.p.errorMarker(t) >= 0 && !flow.await.Valid() {
						flow.await = test.typ
					}
					// An unknown test cannot justify sealing even the preceding exits.
					complete = false
				}
				reached = ok && len(step.normal) > 0
				live = ok && step.more
			}
		}
		exit := r.bindTransfer(arm.operands, arm.propagate, visit)
		if reached {
			exits = append(exits, exit)
		}
	}
	return exits, complete
}
