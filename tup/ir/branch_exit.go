package ir

import (
	"maps"

	"github.com/rowland/tuppence/tup/ast"
)

// The ordinary collector owns the leading bindings. Keep the source tree
// for lexical boundaries; index only its checked transfers and return leaves.
type branchExits struct {
	prefix int
	values argumentTransfers
}

// The same syntax has three distinct destinations for a missing else.
type branchUse uint8

const (
	guardBranch   branchUse = iota // fall through
	returnBranch                   // require a complete function result in this collector
	bindingBranch                  // join Nil on a reachable unmatched path
)

func (s transferSyntax) branchValue(expr ast.Expression, use branchUse, values argumentTransfers) bool {
	expr = exitExpression(expr)
	if n, ok := expr.(*ast.IfExpression); ok {
		return s.branchSyntax(n, use, values)
	}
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
			if len(ops) != 1 || prop {
				return false
			}
			plan, ok := s.transferArguments(op, values)
			if !ok {
				return false
			}
			maps.Copy(values, plan)
			continue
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
// nested guard may fall through; a binding can instead receive Nil.
func (s transferSyntax) branchSyntax(n *ast.IfExpression, use branchUse, values argumentTransfers) bool {
	if n == nil || len(n.Conditions) == 0 || use == returnBranch && !n.HasElse {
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
				if !s.branchSyntax(g, guardBranch, values) {
					return false
				}
				continue
			}
			name, rhs := immutableBinding(stmt)
			if name == nil || !s.branchValue(rhs, bindingBranch, values) {
				return false
			}
		}
		dest := use
		if isReturnArm(body) {
			dest = returnBranch
		}
		e := exitExpression(body.Expression)
		if _, child := e.(*ast.IfExpression); !child && dest == guardBranch {
			return false
		}
		if !s.branchValue(e, dest, values) {
			return false
		}
	}
	return true
}

// A call starts branch collection only if it contains a conditional.
// Once inside, a bound value and its inline form use the same eager walk.
func (s transferSyntax) branchCall(expr ast.Expression, values argumentTransfers) (bool, bool) {
	plan, ok := s.transferArguments(expr, values)
	if !ok || len(values) == 0 {
		return false, ok
	}
	maps.Copy(values, plan)
	values[expr] = argumentTransfer{operands: []ast.Expression{expr}}
	return true, true
}

func (s transferSyntax) branchExits(stmts []ast.Statement, tail ast.Expression) *branchExits {
	_, final := tail.(*ast.IfExpression)
	b := &branchExits{values: make(argumentTransfers)}
	for _, stmt := range stmts {
		if g, ok := stmt.(*ast.IfExpression); ok {
			if !s.branchSyntax(g, guardBranch, b.values) {
				return nil
			}
			continue
		}
		name, rhs := immutableBinding(stmt)
		if name == nil {
			return nil
		}
		_, choice := rhs.(*ast.IfExpression)
		if choice || len(b.values) > 0 {
			if !s.branchValue(rhs, bindingBranch, b.values) {
				return nil
			}
			continue
		}
		if branch, ok := s.branchCall(rhs, b.values); !ok {
			return nil
		} else if branch {
			continue
		}
		b.prefix++
	}
	if !final && len(b.values) == 0 {
		if branch, _ := s.branchCall(tail, b.values); !branch {
			return nil
		}
	} else if !s.branchValue(tail, returnBranch, b.values) {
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
	// In an unreachable initializer, check the local value for later written
	// calls without making it a function exit or requiring its type eagerly.
	diagnostic *branchJoin
}

func (r bodyReads) bindBranchExits(b *branchExits, body *ast.BlockBody, visit func(parsedCallSite)) ([]terminalExit, bool) {
	c := branchCollector{values: b.values, visit: visit, complete: true}
	c.block(r, body, b.prefix, r.locals, *r.fn, !r.flow.stopped, nil)
	return c.exits, c.complete
}

// Only implicit tails feed a local join. Explicit returns always target the function.
type branchJoin struct {
	normal  []TypeID
	invalid bool
	pending TypeID
}

func (c *branchCollector) continuation(r bodyReads, exit terminalExit, use valueUse) TypeID {
	name := use.name
	if c.diagnostic != nil && !r.flow.stopped {
		var local initializerFlow
		probe := r
		probe.flow = &local
		id := probe.continuingType(exit, use)
		if local.await.Valid() {
			if name == "" {
				c.diagnostic.pending = local.await
			} else {
				r.flow.deferBinding(name, local.await)
			}
		}
		r.flow.stopped = local.stopped
		if local.stopped && use.expr != nil {
			c.complete = false
		}
		return id
	}
	id := r.continuingType(exit, use)
	for _, escaped := range r.flow.escaped {
		c.exits = append(c.exits, terminalExit{returnValue: returnValue{at: exit.at, typ: escaped}})
	}
	r.flow.escaped = nil
	return id
}

func (c *branchCollector) tail(r bodyReads, expr ast.Expression, live bool, join *branchJoin) bool {
	if n, ok := expr.(*ast.IfExpression); ok {
		return c.branch(r, n, live, join)
	}
	v := c.values[expr]
	exit := r.bindOperands(v.operands, v.propagate, live && c.diagnostic == nil, c.visit)
	if live && !r.flow.stopped {
		if join == nil {
			c.exits = append(c.exits, exit)
		} else if id := c.continuation(r, exit, valueUse{}); id.Valid() {
			join.normal = append(join.normal, id)
		} else if !r.flow.stopped {
			join.invalid = true
		}
	}
	return false
}

func (c *branchCollector) branch(r bodyReads, n *ast.IfExpression, live bool, join *branchJoin) bool {
	falls := false
	for i, arm := range n.Blocks {
		reached := live
		if i < len(n.Conditions) {
			test := r.bindOperands([]ast.Expression{n.Conditions[i].(ast.Expression)}, false, live && c.diagnostic == nil, c.visit)
			if live {
				step, ok := r.p.transferStep(test.typ, true, false)
				if !ok {
					if t, found := r.p.findType(test.typ); found && r.p.errorMarker(t) >= 0 && !r.flow.await.Valid() {
						if c.diagnostic != nil {
							c.diagnostic.pending = test.typ
						} else {
							r.flow.await = test.typ
						}
					}
					c.complete = false
				}
				reached = ok && len(step.normal) > 0
				live = ok && step.more
			}
		} else {
			live = false
		}
		if c.block(r, arm.Body, 0, localBindings{}, Function{}, reached, join) {
			falls = true
		}
	}
	if live && join != nil {
		id := r.p.conditionalNil(r.scope, parsedFunctionOriginNode(n, r.p.SourceFiles))
		if !id.Valid() {
			join.invalid = true
		} else {
			join.normal = append(join.normal, id)
		}
		return false
	}
	return falls || live
}

func (c *branchCollector) block(r bodyReads, body *ast.BlockBody, start int, declared localBindings, owner Function, live bool, join *branchJoin) bool {
	r.branches = c
	r.transfers = c.values
	parent := r.flow
	flow := initializerFlow{stopped: !live, deferred: maps.Clone(parent.deferred)}
	r.flow = &flow

	if len(body.Statements) > 0 {
		r.env = maps.Clone(r.env)
		r.locals = maps.Clone(r.locals)
	}
	for i := start; i < len(body.Statements); i++ {
		stmt := body.Statements[i]
		if g, ok := stmt.(*ast.IfExpression); ok {
			live = c.branch(r, g, live, nil)
			flow.stopped = !live
			continue
		}
		write := declared.planWrite(stmt, owner)
		before := len(r.p.Diagnostics)
		rhs := write.bind.Right
		var continuing TypeID
		invalid := false
		if n, ok := rhs.(*ast.IfExpression); ok {
			continuing = c.initializer(r, n, write, live)
			invalid = !continuing.Valid()
		} else {
			v := c.values[rhs]
			exit := r.bindOperands(v.operands, v.propagate, live && c.diagnostic == nil, c.visit)
			deferredAlias := (!live || c.diagnostic != nil) && flow.deferred[parsedBareName(rhs)].Valid()
			if !write.seen {
				delete(flow.deferred, write.name)
			}
			invalid = !exit.at.Valid()
			if deferredAlias || v.propagate || len(v.operands) > 1 {
				continuing = c.continuation(r, exit, valueUse{rhs, write.name})
				invalid = !continuing.Valid()
			}
		}
		live = !flow.stopped
		if write.name == "" {
			c.complete = false
			continue
		}
		if r.p.rejectWrite(write, r.env) {
			continue
		}
		if r.failedWrite(write, invalid) {
			if live && !flow.deferred[write.name].Valid() {
				c.complete = false
			}
		} else {
			alias := r.p.typedAlias(*r.fn, r.env, write)
			r.env = r.env.after(r.p, stmt, *r.fn, write)
			r.installBinding(write, body, i, before, r.env, continuing, alias)
		}
		declared[write.name] = r.locals[write.name]
	}
	if isReturnArm(body) {
		join = nil
	}
	falls := c.tail(r, exitExpression(body.Expression), live, join)
	if !parent.await.Valid() {
		parent.await = flow.await
	}
	return falls
}

func (c *branchCollector) initializer(r bodyReads, n *ast.IfExpression, write localWrite, live bool) TypeID {
	var j branchJoin
	target := branchCollector{values: c.values, visit: c.visit, complete: true}
	if !live || c.diagnostic != nil {
		target.diagnostic = &j
	}
	target.branch(r, n, true, &j)
	if target.diagnostic == nil {
		c.exits = append(c.exits, target.exits...)
	}
	if write.name != "" && !write.seen {
		delete(r.flow.deferred, write.name)
	}
	if j.pending.Valid() {
		if write.name == "" {
			if !r.flow.await.Valid() {
				r.flow.await = j.pending
			}
		} else {
			r.flow.deferBinding(write.name, j.pending)
		}
		return 0
	}
	if j.invalid || !target.complete {
		return 0
	}
	if len(j.normal) == 0 {
		// Explicit returns bypass the local join. Require their reachable
		// operands before diagnosing it, but leave return compatibility to
		// the function checker, which still sees each independent exit.
		for _, exit := range target.exits {
			for {
				step, ok := r.transferOperandStep(exit, write.name)
				if !ok {
					return 0
				}
				if !step.more {
					break
				}
				exit = exit.next()
			}
		}
		return r.noContinuation(valueUse{n, write.name})
	}
	return r.p.joinContinuations(parsedFunctionOriginNode(n, r.p.SourceFiles), j.normal)
}

// As for ?T, prefer the lexical Nil declaration. A program without core
// reuses the implicit leaf, even if this is the first nilable body value.
func (p *IndexedProgram) conditionalNil(scope ScopeID, at Origin) TypeID {
	if id, ok := p.ResolveTypeName(scope, "Nil"); ok {
		return id
	}
	b := p.bodyTupleBuilder()
	id := b.shape(*p, Type{Kind: TypeImplicitNil, Origin: at})
	if b.err != nil || !id.Valid() {
		return 0
	}
	p.publishBodyTuples(*b.extra)
	return id
}
