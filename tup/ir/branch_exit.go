package ir

import (
	"maps"

	"github.com/rowland/tuppence/tup/ast"
)

// The ordinary collector owns the leading bindings. Keep the source tree
// for lexical boundaries; index only its checked transfers and return leaves.
type branchExits struct {
	prefix int
	guards []ast.Statement
	tail   ast.Expression
	values argumentTransfers
}

func (s transferSyntax) branchValue(expr ast.Expression, values argumentTransfers) bool {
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

	values[expr] = argumentTransfer{ops, prop}
	return true
}

// In a guard a plain final value does not return from the function. A
// nested guard may fall through; an implicit result requires a final else.
func (s transferSyntax) branchSyntax(n *ast.IfExpression, result bool, values argumentTransfers) bool {
	if n == nil || len(n.Conditions) == 0 || result && !n.HasElse {
		return false
	}
	count := len(n.Conditions)
	if n.HasElse {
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
	}
	for _, arm := range n.Blocks {
		if arm == nil || arm.Body == nil {
			return false
		}
		body := arm.Body
		for _, stmt := range body.Statements {
			if g, ok := stmt.(*ast.IfExpression); ok {
				if !s.branchSyntax(g, false, values) {
					return false
				}
				continue
			}
			name, rhs := immutableBinding(stmt)
			if name == nil || !s.branchValue(rhs, values) {
				return false
			}
		}
		returning := result || isReturnArm(body)
		e := exitExpression(body.Expression)
		if child, ok := e.(*ast.IfExpression); ok {
			if !s.branchSyntax(child, returning, values) {
				return false
			}
		} else if !returning || !s.branchValue(e, values) {
			return false
		}
	}
	return true
}

func (s transferSyntax) branchExits(stmts []ast.Statement, tail ast.Expression) *branchExits {
	n, final := tail.(*ast.IfExpression)
	if !final {
		if len(stmts) == 0 {
			return nil
		}
		if _, ok := stmts[len(stmts)-1].(*ast.IfExpression); !ok {
			return nil
		}
	}
	b := &branchExits{tail: tail, values: make(argumentTransfers)}
	for _, stmt := range stmts {
		if g, ok := stmt.(*ast.IfExpression); ok {
			if !s.branchSyntax(g, false, b.values) {
				return nil
			}
			continue
		}
		if len(b.values) > 0 {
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
	b.guards = stmts[b.prefix:]
	if final {
		if !s.branchSyntax(n, true, b.values) {
			return nil
		}
	} else if !s.branchValue(tail, b.values) {
		return nil
	}
	return b
}

// The collector owns only ordered exits and readiness. Every arm has a
// separate lexical frame and stop state; only fallthrough rejoins its parent.
type branchCollector struct {
	values   argumentTransfers
	visit    func(parsedCallSite)
	exits    []terminalExit
	complete bool
}

func (r bodyReads) bindBranchExits(b *branchExits, flow *initializerFlow, visit func(parsedCallSite)) ([]terminalExit, bool) {
	c := branchCollector{values: b.values, visit: visit, complete: true}
	live := !flow.stopped
	for _, stmt := range b.guards {
		live = c.branch(r, stmt.(*ast.IfExpression), live)
	}
	c.tail(r, b.tail, live)
	return c.exits, c.complete
}

func (c *branchCollector) tail(r bodyReads, expr ast.Expression, live bool) bool {
	if n, ok := expr.(*ast.IfExpression); ok {
		return c.branch(r, n, live)
	}
	v := c.values[expr]
	exit := r.bindOperands(v.operands, v.propagate, live, c.visit)
	if live {
		c.exits = append(c.exits, exit)
	}
	return false
}

func (c *branchCollector) branch(r bodyReads, n *ast.IfExpression, live bool) bool {
	falls := false
	for i, arm := range n.Blocks {
		reached := live
		if i < len(n.Conditions) {
			test := r.bindOperands([]ast.Expression{n.Conditions[i].(ast.Expression)}, false, live, c.visit)
			if live {
				step, ok := r.p.transferStep(test.typ, true, false)
				if !ok {
					if t, found := r.p.findType(test.typ); found && r.p.errorMarker(t) >= 0 && !r.flow.await.Valid() {
						r.flow.await = test.typ
					}
					c.complete = false
				}
				reached = ok && len(step.normal) > 0
				live = ok && step.more
			}
		} else {
			live = false
		}
		if c.arm(r, arm.Body, reached) {
			falls = true
		}
	}
	return falls || live
}

func (c *branchCollector) arm(r bodyReads, body *ast.BlockBody, live bool) bool {
	parent := r.flow
	flow := initializerFlow{stopped: !live, deferred: maps.Clone(parent.deferred)}
	r.flow = &flow
	declared := localBindings{}
	if len(body.Statements) > 0 {
		r.env = maps.Clone(r.env)
		r.locals = maps.Clone(r.locals)
	}
	for i, stmt := range body.Statements {
		if g, ok := stmt.(*ast.IfExpression); ok {
			live = c.branch(r, g, live)
			flow.stopped = !live
			continue
		}
		write := declared.planWrite(stmt, Function{})
		before := len(r.p.Diagnostics)
		rhs := write.bind.Right
		v := c.values[rhs]
		exit := r.bindOperands(v.operands, v.propagate, live, c.visit)
		deferredAlias := !live && flow.deferred[parsedBareName(rhs)].Valid()
		if !write.seen {
			delete(flow.deferred, write.name)
		}
		var continuing TypeID
		invalid := !exit.at.Valid()
		if deferredAlias || v.propagate || len(v.operands) > 1 {
			continuing = r.p.continuingType(r.fn.Result, exit, &flow, write.name)
			for _, id := range flow.escaped {
				c.exits = append(c.exits, terminalExit{returnValue: returnValue{at: exit.at, typ: id}})
			}
			flow.escaped = nil
			invalid = !continuing.Valid()
			live = !flow.stopped
		}
		if r.p.rejectWrite(write, r.env) {
			continue
		}
		if r.failedWrite(write, invalid) {
			if live {
				c.complete = false
			}
		} else {
			alias := r.p.typedAlias(*r.fn, r.env, write)
			r.env = r.env.after(r.p, stmt, *r.fn, write)
			r.installBinding(write, body, i, before, r.env, continuing, alias)
		}
		declared[write.name] = r.locals[write.name]
	}
	falls := c.tail(r, exitExpression(body.Expression), live)
	if !parent.await.Valid() {
		parent.await = flow.await
	}
	return falls
}
