package ir

import (
	"maps"
	"reflect"
	"slices"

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
// then (only if Logical requires it) tests Right using the same lexical Bool
// truth plan. Only the selected arm returns. Parameter positions are one-based.
type CheckedConditional struct {
	Owner  FunctionID
	Scope  ScopeID
	Origin Span
	// Prefix contains calls and immutable reads since the previous guard. Definition links
	// index the concatenated prefixes from the first guard, starting at one.
	Prefix        []BodyOperation
	aliases       []bodyAlias
	namedOperands []bodyOperand
	Condition     BodyOperation
	Logical       string
	Right         *BodyOperation
	Truth         TruthPlan
	True, False   BodyOperation
	// For a guard, Origin covers only the if. True supplies the explicit
	// return. On failure continue at Next, or return False at the last guard.
	GuardReturn Span
	Next        *CheckedConditional
}

// Classify syntax only. Non-scalar guards still belong to the ordinary
// collector (in particular its array-return checks).
func scalarGuardSyntax(n *ast.IfExpression) bool {
	if n == nil || len(n.Conditions) != 1 || nilBodyNode(n.Conditions[0]) {
		return false
	}
	switch n.Conditions[0].(type) {
	case *ast.RelationalComparison, *ast.LogicalOrExpression, *ast.LogicalAndExpression:
		return true
	}
	return false
}

// Decide ownership before collecting any guard calls. Once checking starts,
// rejection discards the executable plan, not the lexical facts needed by
// later diagnostics. Only a shape outside this traversal returns handled=false.
func (p *IndexedProgram) checkConditional(fn Function, pending *CheckedBody, n *ast.IfExpression, tail ast.Expression, rest []ast.Statement, reads bodyReads, returns *[]pendingArrayReturn) (*CheckedConditional, bool) {
	env, locals := reads.env, reads.locals
	executable := p.checkedScalar(fn.Result)
	result, _ := p.findType(fn.Result)
	if !scalarGuardSyntax(n) || !executable && (pending.isEntry() || result.Kind != TypeNominal || fn.ResultPending) {
		return nil, false
	}
	if len(rest) > 0 {
		// A trailing assignment is not a scalar fallthrough guard.
		if _, ok := rest[len(rest)-1].(*ast.IfExpression); !ok {
			return nil, false
		}
		for _, stmt := range rest {
			if branch, guard := stmt.(*ast.IfExpression); guard {
				if !scalarGuardSyntax(branch) {
					return nil, false
				}
				continue
			}
			name, rhs := immutableBinding(stmt)
			if name == nil || nilBodyNode(rhs) || env == nil {
				return nil, false
			}
			switch call := rhs.(type) {
			case *ast.FunctionCall:
				if call.FunctionBlock != nil {
					return nil, false
				}
			case *ast.AddSubExpression, *ast.MulDivExpression, *ast.Identifier, *ast.FunctionIdentifier:
			default:
				// Integer templates participate in diagnosis, never execution.
				if !signedInteger(rhs) {
					return nil, false
				}
			}
		}
		env = maps.Clone(env)
		locals = maps.Clone(locals)
	}
	before := len(p.Diagnostics)
	trial := p.guardProbe()
	reads.p, reads.env, reads.locals = &trial, env, locals
	b := CheckedBody{Scope: pending.Scope, Operations: slices.Clone(pending.Operations), aliases: slices.Clip(pending.aliases)}
	for i := range b.Operations {
		op := &b.Operations[i]
		if !op.Call.Valid() {
			continue
		}
		if !trial.resolveBodyCall(op) {
			return nil, false
		}
		op.Plan.detachBodySources()
	}
	// The public prefix is diagnosed by the ordinary call pass. An invalid
	// prefix still prevents publication of the private suffix.
	supported := executable && !p.diagnosedChild(fn.Origin) && b.effectError(fn.Effect) == nil
	root := &CheckedConditional{}
	fn.Conditional = root
	start := 0
	after := fn.Origin.Primary.Start
	for c := root; ; c = c.Next {
		c.Owner, c.Scope, c.Prefix = fn.ID, b.Scope, b.Operations
		c.aliases, b.aliases = slices.Clip(b.aliases), nil
		if len(rest) > 0 {
			c.Next = &CheckedConditional{}
		}
		checkedReturn := false
		var checked checkedPredicates
		if !executable || !trial.checkBranch(fn, c, n, tail, start, after, &checked) {
			checkedReturn = reads.checkGuardArms(n, checked, !pending.isEntry(), tail == nil)
			supported = false
		}
		if _, ret := arrayGuardReturn(n); !checkedReturn && trial.rejectArrayGuardResult(ret, locals) {
			supported = false
		}
		c.Prefix = slices.Clip(b.Operations[start:])
		c.namedOperands = c.collectNamedOperands()
		start = len(b.Operations)
		after = c.Origin.End
		if c.Next == nil {
			break
		}
		for len(rest) > 0 {
			stmt := rest[0]
			rest = rest[1:]
			if guard, ok := stmt.(*ast.IfExpression); ok {
				n = guard
				break
			}
			if !trial.guardBinding(fn, &b, locals.planWrite(stmt, fn), reads, nil, 0) {
				supported = false
			}
		}
	}
	if !supported && tail != nil {
		trial.diagnoseGuardTail(fn, b.Scope, tail, reads, returns, !pending.isEntry())
	}
	if supported && len(trial.Diagnostics) == before {
		if d := root.unusedError(); d != nil {
			trial.Diagnostics = append(trial.Diagnostics, *d)
		}
	}
	if !supported || len(trial.Diagnostics) != before {
		p.Diagnostics = append(p.Diagnostics, trial.Diagnostics[before:]...)
		return nil, true
	}
	p.publishProbe(trial)
	return root, true
}

// A branch plan can record at most two direct predicates. Nested logical
// operands may contain further comparisons that were never attempted.
type checkedPredicates [2]*ast.RelationalComparison

// Recover operand reads without replaying the predicate calls and effects
// already checked by checkBranch. Neither side depends on the other.
func (r bodyReads) checkConditionReads(expr ast.Node, checked checkedPredicates) {
	if nilBodyNode(expr) {
		return
	}
	var operands []ast.Expression
	switch v := expr.(type) {
	case *ast.LogicalOrExpression:
		operands = v.Operands
	case *ast.LogicalAndExpression:
		operands = v.Operands
	case *ast.RelationalComparison:
		operands = []ast.Expression{v.Left, v.Right}
		if !slices.Contains(checked[:], v) {
			// An unsupported prefix bypasses checkBranch. Resolve each
			// independent predicate privately, without an execution plan.
			trial := r.p.guardProbe()
			first := len(trial.Calls)
			trial.comparison(*r.fn, &CheckedConditional{Scope: r.scope}, v, r.env)
			trial.diagnoseCallSuffix(*r.fn, first, nil)
			r.p.Diagnostics = append(r.p.Diagnostics, trial.Diagnostics[len(r.p.Diagnostics):]...)
		}
	case ast.Expression:
		trial := r.p.guardProbe()
		first := len(trial.Calls)
		reads, _ := trial.checkGuardExpression(*r.fn, r.scope, v, r, false)
		trial.diagnoseCallSuffix(*r.fn, first, reads)
		r.p.Diagnostics = append(r.p.Diagnostics, trial.Diagnostics[len(r.p.Diagnostics):]...)
	}
	for _, operand := range operands {
		r.checkConditionReads(operand, checked)
	}
}

// Unsupported scalar arms can still contain independently checkable reads.
// Keep each arm private: a declaration shadows, never updates, the enclosing
// binding. Neither calls nor bindings from this probe can escape the block.
// Report whether a direct guard return was checked in its own scope, so
// the array checker does not check it again against the outer bindings.
func (r bodyReads) checkArms(n *ast.IfExpression, checked checkedPredicates) bool {
	return r.checkGuardArms(n, checked, false, false)
}

func (r bodyReads) checkGuardArms(n *ast.IfExpression, checked checkedPredicates, terminal, implicit bool) bool {
	if !r.complete || !scalarGuardSyntax(n) {
		return false
	}
	// Terminal if/else expressions retain their separate rollback policy.
	if !n.HasElse {
		r.checkConditionReads(n.Conditions[0], checked)
	}
	checkedReturn := false
	for _, block := range n.Blocks {
		if block == nil || block.Body == nil {
			continue
		}
		if r.checkGuardArm(block.Body, terminal && (implicit && n.HasElse || isReturnArm(block.Body))) {
			checkedReturn = true
		}
	}
	return checkedReturn
}

func isReturnArm(block *ast.BlockBody) bool {
	_, ok := block.Expression.(*ast.ReturnExpression)
	return ok
}

func (r bodyReads) checkArm(block *ast.BlockBody) bool { return r.checkGuardArm(block, false) }

func (r bodyReads) checkGuardArm(block *ast.BlockBody, terminal bool) bool {
	parent := r.p
	trial := parent.guardProbe()
	r.p = &trial
	// Region frames may have only parameters. Each arm still needs writable
	// private maps for its first declaration, even with no inherited locals.
	env, locals := templateEnvironment{}, localBindings{}
	maps.Copy(env, r.env)
	maps.Copy(locals, r.locals)
	r.env, r.locals = env, locals
	before := len(parent.Diagnostics)
	defer func() {
		parent.Diagnostics = append(parent.Diagnostics, trial.Diagnostics[before:]...)
	}()
	// Only arm declarations govern writes. Reads still see the enclosing
	// parameters and locals until the first initializer has been checked.
	declared := localBindings{}
	b := CheckedBody{Owner: r.fn.ID, Scope: r.scope}
	for index, stmt := range block.Statements {
		write := declared.planWrite(stmt, Function{})
		if write.bind == nil || nilBodyNode(write.bind.Right) {
			return false
		}
		trial.guardBinding(*r.fn, &b, write, r, block, index)
		declared[write.name] = r.locals[write.name]
	}
	ret, _ := block.Expression.(*ast.ReturnExpression)
	if !trial.rejectArrayGuardResult(ret, r.locals) {
		trial.diagnoseGuardTail(*r.fn, r.scope, block.Expression, r, nil, terminal)
	}
	return ret != nil
}

func (p *IndexedProgram) checkGuardExpression(fn Function, scope ScopeID, expr ast.Expression, deps bodyReads, result bool) (map[ExprID]bool, ExprID) {
	var root ExprID
	expr = (runtimeOperators{p, &fn, deps.env, scope}).expression(expr)
	reads := make(map[ExprID]bool)
	deps.p, deps.computed = p, reads
	deps.walk(expr, func(site parsedCallSite) {
		site.result = result && site.expr == expr
		if site.result {
			site.recorded = &root
		}
		site.templates, site.computedReads, site.locals = deps.env, reads, deps.locals
		p.recordParsedCallSiteExpression(scope, site, fn.Origin, fn.ID, false)
	}, nil)
	p.diagnoseFold(expr, deps.env)
	return reads, root
}

func (p *IndexedProgram) diagnoseGuardTail(fn Function, scope ScopeID, tail ast.Expression, deps bodyReads, returns *[]pendingArrayReturn, terminal bool) {
	if ret, ok := tail.(*ast.ReturnExpression); ok && ret != nil {
		tail = ret.Expression
	}
	if branch, ok := tail.(*ast.IfExpression); ok && terminal && branch != nil && branch.HasElse {
		// Each arm is a separate exit, even when another arm failed.
		deps.checkGuardArms(branch, checkedPredicates{}, true, true)
		return
	}
	first := len(p.Calls)
	before := len(p.Diagnostics)
	reads, root := p.checkGuardExpression(fn, scope, tail, deps, true)
	if !p.checkFinalArrayCall(fn, scope, tail, first, returns, true) {
		p.returnArrayCallLocal(fn, deps.locals, tail)
	}
	// The probe is discarded. Resolve only new sites, not the prefix or guards.
	clean := len(p.Diagnostics) == before
	selected := p.diagnoseCallSuffix(fn, first, reads)
	if terminal && clean {
		if _, d := p.checkNominalReturn(fn.Result, deps.returnOperand(tail, root), selected); d != nil {
			p.Diagnostics = append(p.Diagnostics, *d)
		}
	}
}

// Keep the complete call table available for FromCall lookups. Only the new
// sites need diagnostics; the enclosing trial decides whether to publish them.
func (p *IndexedProgram) diagnoseCallSuffix(fn Function, first int, reads map[ExprID]bool) map[ExprID]CallCandidateResult {
	if first != len(p.Calls) {
		before := len(p.Diagnostics)
		selected, _ := p.appendCallDiagnostics(p.Calls[first:], reads)
		p.checkSelectedEffects(fn, p.Calls[first:], selected, before)
		return selected
	}
	return nil
}

func (p *IndexedProgram) guardBinding(fn Function, b *CheckedBody, write localWrite, deps bodyReads, block *ast.BlockBody, index int) bool {
	env, locals := deps.env, deps.locals
	bind := *write.bind
	first, before := len(p.Calls), len(p.Diagnostics)
	reads := make(map[ExprID]bool)
	expr := (runtimeOperators{p, &fn, env, b.Scope}).expression(bind.Right)
	var id ExprID
	deps.computed, deps.consumed = reads, true
	invalid := deps.walk(expr, func(site parsedCallSite) {
		if site.expr == expr {
			site.recorded = &id
		}
		site.templates, site.computedReads, site.locals = env, reads, locals
		p.recordParsedCallSiteExpression(b.Scope, site, fn.Origin, fn.ID, false)
	}, nil)
	// The RHS sees only prior definitions. Observe into a private suffix so
	// even a partially observed initializer cannot change the valid prefix.
	candidate := *b
	bind.Right = expr
	write.bind = &bind
	// As in ordinary bodies, retain the selected producer's type before
	// reporting call diagnostics. A forbidden effect does not make its
	// result type unknown to subsequent consumers in this private trial.
	defer p.diagnoseCallSuffix(fn, first, reads)
	if p.rejectWrite(write, env) {
		return false
	}
	if deps.failedWrite(write, invalid) {
		return false
	}
	if block != nil && (bind.Mut || write.seen) {
		// Mutable values are diagnostic-only, never reusable templates.
		env.after(p, &bind, fn, write)
		p.installLocal(write, block, index, fn, b.Scope, locals, p.Diagnostics[before:], nil)
		return false
	}
	if alias := p.typedAlias(fn, b.Scope, env, write); alias.computed.Valid() {
		// Keep the type for recovery even when its producer has no executable slot.
		env[write.name] = alias
		locals[write.name] = localBinding{}
		candidate.observeAlias(p, fn, write, alias.computed)
		if candidate.Unsupported.Valid() {
			return false
		}
		*b = candidate
		return true
	}
	fresh := write.name != "" && !write.seen
	if id.Valid() {
		candidate.observe(p, fn, &bind, id, false, env)
	} else if !fresh {
		p.diagnoseFold(expr, env)
	}
	n := len(b.Operations)
	if fresh && !candidate.Unsupported.Valid() && len(candidate.Operations) == n+1 && p.resolveBodyCall(&candidate.Operations[n]) {
		op := &candidate.Operations[n]
		op.Plan.detachBodySources()
		b.Operations = candidate.Operations
		locals[write.name] = localBinding{}
		env[write.name] = localTemplate{owner: fn.ID, computed: op.Result}
		return true
	}
	if fresh {
		if _, call := expr.(*ast.FunctionCall); call {
			// Use the recorded producer, never replay the private prefix.
			env[write.name] = localTemplate{diagnosed: len(p.Diagnostics) > before}
		} else {
			// Retain the template for diagnostics, not execution.
			env.after(p, &bind, fn, write)
		}
		p.installLocal(write, block, index, fn, b.Scope, locals, p.Diagnostics[before:], env)
	}
	return false
}

func (p *IndexedProgram) checkBranch(fn Function, c *CheckedConditional, n *ast.IfExpression, tail ast.Expression, start int, after uint32, checked *checkedPredicates) bool {
	if tail != nil {
		if n.HasElse || len(n.Blocks) != 1 {
			return false
		}
	} else if !n.HasElse || len(n.Blocks) != 2 {
		return false
	}
	c.Origin = parsedFunctionOriginNode(n, p.SourceFiles).Primary
	var operands []ast.Expression
	c.Logical, operands = comparisonOperands(n.Conditions[0])
	if len(operands) == 0 || !p.validGuardPrefix(fn, c, start, after) {
		return false
	}

	valid := true
	for i, expr := range operands {
		first := len(p.Calls)
		op := p.comparison(fn, c, expr, nil)
		if op != nil {
			checked[i], _ = expr.(*ast.RelationalComparison)
		}
		p.diagnoseCallSuffix(fn, first, nil)
		if op == nil || !p.resolveCondition(fn, c, op) {
			valid = false
			continue
		}
		op.Plan.detachBodySources()
		if i == 0 {
			c.Condition = *op
		} else {
			c.Right = op
		}
	}
	return valid && (tail != nil || len(c.Prefix) == 0) && p.conditionalArms(fn, n, c, tail)
}

// Scalar conditions admit one comparison or a short-circuit pair.
func comparisonOperands(expr ast.Node) (string, []ast.Expression) {
	switch v := expr.(type) {
	case *ast.LogicalOrExpression:
		if len(v.Operands) == 2 {
			return "||", v.Operands
		}
	case *ast.LogicalAndExpression:
		if len(v.Operands) == 2 {
			return "&&", v.Operands
		}
	case *ast.RelationalComparison:
		return "", []ast.Expression{v}
	}
	return "", nil
}

func (p *IndexedProgram) comparison(fn Function, c *CheckedConditional, expr ast.Expression, recovery templateEnvironment) *BodyOperation {
	scope := c.Scope
	cmp, ok := expr.(*ast.RelationalComparison)
	if !ok || cmp == nil || nilBodyNode(cmp.Left) || nilBodyNode(cmp.Right) {
		return nil
	}
	predicate := comparisonName(cmp.Operator)
	if predicate == "" {
		return nil
	}
	b := c.path()
	args := make([]CallArgument, 2)
	uses := make([]BodyUse, 2)
	for i, e := range []ast.Expression{cmp.Left, cmp.Right} {
		span := parsedFunctionOriginNode(e, p.SourceFiles).Primary
		use := BodyUse{Origin: span}
		var arg CallArgument
		if i == 1 && signedInteger(e) {
			arg, ok = p.parsedCallArgumentFromExpression(scope, fn.Origin, e, fn.ID)
		} else if local, found := recovery[parsedCallArgumentValueName(e)]; found {
			arg.Type = local.computed
			ok = !local.diagnosed && local.owner == fn.ID && p.checkedScalar(arg.Type)
		} else {
			use, ok = b.reference(fn, parsedCallArgumentValueName(e), span)
			if ok {
				_, arg.Type = b.scalarUse(fn, use)
				ok = p.checkedScalar(arg.Type)
			}
		}
		if !ok {
			return nil
		}
		args[i], uses[i] = arg, use
	}
	lhs, rhs := uses[0].Origin, uses[1].Origin
	// RelationalComparison itself has no parser span.
	at := Span{File: lhs.File, Start: lhs.Start, End: rhs.End}
	call := CallExpr{ID: p.nextCallExprID(), Scope: scope, Name: predicate, Origin: Origin{Primary: at}, Arguments: args}
	if !p.recordCallExpr(call, nil, nil) {
		return nil
	}
	p.prepareCallLiterals(call)
	op := &BodyOperation{Origin: at, Call: call.ID, Uses: uses}
	op.recordComparison(cmp)
	return op
}

// A comparison or result sees only the prefix, never its sibling. Clip
// before appending so checking one path cannot overwrite another.
func (c *CheckedConditional) path(ops ...BodyOperation) CheckedBody {
	return CheckedBody{Scope: c.Scope, Operations: append(slices.Clip(c.Prefix), ops...)}
}

func (p IndexedProgram) validGuardPrefix(fn Function, c *CheckedConditional, start int, after uint32) bool {
	// Strictly increasing source spans also rule out cycles in Next.
	if c.Origin.Start <= after {
		return false
	}
	if len(c.Prefix) == start {
		return len(c.aliases) == 0
	}
	integer, ok := p.ResolveTypeName(c.Scope, "Int")
	if !ok || integer != fn.Result {
		return false
	}
	for _, op := range c.Prefix[start:] {
		if (!op.Call.Valid() && (op.Index != nil || op.Choice != nil || len(op.Uses) != 1)) || op.Name == "" || op.Result != integer ||
			op.Definition.Start <= after || op.Definition.End >= op.Origin.Start || op.Origin.End >= c.Origin.Start {
			return false
		}
	}
	b := c.path()
	b.aliases = c.aliases
	return p.validBodySuffix(fn, &b, fn.Origin.Primary, start)
}

func (p *IndexedProgram) conditionalArms(fn Function, n *ast.IfExpression, c *CheckedConditional, tail ast.Expression) bool {
	values := [2]ast.Expression{nil, tail}
	for j, block := range n.Blocks {
		if block == nil || block.Body == nil || len(block.Body.Statements) != 0 {
			return false
		}
		values[j] = block.Body.Expression
	}
	if tail != nil {
		ret, ok := values[0].(*ast.ReturnExpression)
		if !ok || ret == nil {
			return false
		}
		c.GuardReturn = parsedFunctionOriginNode(ret, p.SourceFiles).Primary
		if !c.GuardReturn.Valid() {
			return false
		}
		values[0] = ret.Expression
	}
	for j, arm := range []*BodyOperation{&c.True, &c.False} {
		if j == 1 && c.Next != nil {
			break
		}
		value, _, ok := p.conditionalArm(fn, c, values[j])
		if !ok {
			return false
		}
		*arm = value
	}
	return p.validConditionalArms(fn, c)
}

func (p *IndexedProgram) conditionalArm(fn Function, c *CheckedConditional, expr ast.Expression) (BodyOperation, *Diagnostic, bool) {
	if nilBodyNode(expr) || !signedInteger(expr) && parsedCallArgumentValueName(expr) == "" {
		return BodyOperation{}, nil, false
	}
	b := c.path()
	b.observe(p, fn, expr, 0, true, nil)
	if b.Unsupported.Valid() || b.Result != len(c.Prefix)+1 {
		return BodyOperation{}, nil, false
	}
	if d := b.scalarResultError(fn); d != nil {
		return BodyOperation{}, d, false
	}
	return b.Operations[b.Result-1], nil, true
}

// Pin reads in each guard independently. Definition numbers still refer to
// the cumulative frame, including values from earlier guards.
func (c *CheckedConditional) collectNamedOperands() []bodyOperand {
	b := c.path(c.Condition, c.True, c.False)
	if c.Right != nil {
		b.Operations = append(b.Operations, *c.Right)
	}
	return b.collectNamedOperands()
}

func (c *CheckedConditional) unusedError() *Diagnostic {
	var b CheckedBody
	var consumers []BodyOperation
	for ; c != nil; c = c.Next {
		b.Operations = append(b.Operations, c.Prefix...)
		consumers = append(consumers, c.Condition, c.True, c.False)
		if c.Right != nil {
			consumers = append(consumers, *c.Right)
		}
	}
	return b.unusedError(consumers...)
}

func (c CheckedConditional) effectError(fn Function) *Diagnostic {
	b := c.path(c.Condition)
	if c.Right != nil {
		b.Operations = append(b.Operations, *c.Right)
	}
	return b.effectError(fn.Effect)
}

func (p IndexedProgram) validConditional(fn Function) bool {
	if fn.Generic {
		_, ok := p.integerConditional(fn, nil)
		return ok
	}
	return p.validConditionalPaths(fn, false)
}

func (p IndexedProgram) validConditionalPaths(fn Function, specialized bool) bool {
	var defs []BodyOperation
	after := fn.Origin.Primary.Start
	for node := fn.Conditional; node != nil; node = node.Next {
		if !slices.Equal(node.namedOperands, node.collectNamedOperands()) {
			return false
		}
		if node != fn.Conditional && !node.GuardReturn.Valid() {
			return false
		}
		c := *node
		start := len(defs)
		defs = append(defs, c.Prefix...)
		c.Prefix = defs
		if !c.GuardReturn.Valid() && len(c.Prefix) != 0 || c.Owner != fn.ID || !p.validGuardPrefix(fn, &c, start, after) {
			return false
		}
		after = c.Origin.End
		for _, op := range node.Prefix {
			if op.Call.Valid() && !p.validBodyCall(op) {
				return false
			}
		}
		if c.Right != nil {
			right := *c.Right
			if !p.resolveCondition(fn, &c, &right) || !reflect.DeepEqual(right, *c.Right) {
				return false
			}
		}
		if !p.resolveCondition(fn, &c, &c.Condition) || node.effectError(fn) != nil ||
			!p.validBranchResults(fn, &c, specialized) || c.Truth != node.Truth ||
			!reflect.DeepEqual(c.Condition, node.Condition) {
			return false
		}
	}
	return fn.Conditional.unusedError() == nil
}

// Rebuild the call and truth plans from the structural links alone.
func (p IndexedProgram) resolveCondition(fn Function, c *CheckedConditional, operation *BodyOperation) bool {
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
	// The first operand must be separated from the if keyword.
	if operation.Name != "" || uint64(c.Origin.Start)+3 > uint64(operation.Origin.Start) {
		return false
	}
	// The comparison is not the function result. Each arm independently is.
	if !p.resolveBodyCall(operation) {
		return false
	}
	b := c.path(*operation)
	if !p.validBodySuffix(fn, &b, c.Origin, len(c.Prefix)) {
		return false
	}
	c.Truth, ok = p.comparisonTruth(scope, *operation, nil)
	return ok
}

// A direct condition and a saved comparison use the same resolved call.
// The body validator independently rechecks that plan against lexical lookup.
func (p IndexedProgram) comparisonTruth(scope ScopeID, op BodyOperation, body *CheckedBody) (TruthPlan, bool) {
	call, ok := p.findCall(op.Call)
	if !ok || op.InvertsEquality() && call.Name != "eq?" || len(op.Uses) != 2 || len(call.Arguments) != 2 || len(op.Plan.Arguments) != 2 ||
		op.Uses[0].Name == "" && (op.Name == "" || op.Uses[1].Name == "") || op.Origin.Start != op.Uses[0].Origin.Start || op.Origin.End != op.Uses[1].Origin.End ||
		op.Uses[0].Origin.End >= op.Uses[1].Origin.Start || call.Callee != 0 ||
		(call.Name != "lt?" && call.Name != "gt?" && call.Name != "eq?") || call.Qualifier != "" || len(call.SelectorTypes) != 0 ||
		call.Arguments[0].Name != "" || call.Arguments[1].Name != "" || call.Arguments[0].Ordinal != nil || call.Arguments[1].Ordinal != nil {
		return TruthPlan{}, false
	}
	// Equality needs two bytes between operands, not just one as for < and >.
	if call.Name == "eq?" && uint64(op.Uses[0].Origin.End)+2 > uint64(op.Uses[1].Origin.Start) {
		return TruthPlan{}, false
	}
	target, ok := p.findFunction(op.Plan.Function)
	boolean, visible := p.ResolveTypeName(scope, "Bool")
	if !ok || !visible || op.Result != boolean || p.IntrinsicStorage(boolean) != StorageBOOL ||
		len(target.Parameters) != 2 || !p.checkedScalar(target.Parameters[0].Type) || !p.checkedScalar(target.Parameters[1].Type) {
		return TruthPlan{}, false
	}
	// Equal storage is not enough. Require lexical Int for saved comparisons
	// (including literal adaptation), and for two named operands.
	if op.Name != "" || op.Uses[1].Name != "" {
		integer, visible := p.ResolveTypeName(scope, "Int")
		if !visible || target.Parameters[0].Type != integer || target.Parameters[1].Type != integer {
			return TruthPlan{}, false
		}
	}
	// A named operand may instantiate an untyped template. Match the
	// call's ordered use records to the same definitions as the body.
	templates := call.LocalTemplates
	for i, arg := range op.Plan.Arguments {
		u := op.Uses[i]
		if arg.Adaptation == AdaptExact && u.Name != "" {
			continue
		}
		if arg.Adaptation != AdaptLiteral || arg.Storage != StorageI64 {
			return TruthPlan{}, false
		}
		if u.Name == "" {
			continue
		}
		if body == nil || u.Definition <= 0 || u.Definition > len(body.Operations) || len(templates) == 0 {
			return TruthPlan{}, false
		}
		def, link := body.Operations[u.Definition-1], templates[0]
		if def.Integer == nil || link.Owner != body.Owner || link.Argument != i || link.Name != u.Name ||
			link.Use != u.Origin || link.Definition != def.Definition || link.Initializer != def.Origin {
			return TruthPlan{}, false
		}
		templates = templates[1:]
	}
	if len(templates) != 0 {
		return TruthPlan{}, false
	}
	truth, ok := p.PlanTruthTest(op.Result)
	return truth, ok && truth.Mode == TruthPredicate
}

func (p IndexedProgram) validConditionalArms(fn Function, c *CheckedConditional) bool {
	return p.validBranchResults(fn, c, false)
}

func validGuardReturn(guard, ret Span, end uint32, value BodyOperation) bool {
	// A sign or opening quote can immediately follow the keyword.
	minStart := uint64(ret.Start) + uint64(len("return "))
	if a := value.Integer; value.StringLiteral != nil || a != nil && a.IntegerLiteral != nil && a.IntegerLiteral.Origin.Primary.Start > value.Origin.Start {
		minStart--
	}
	return guard.contains(ret) && end < ret.Start && minStart <= uint64(value.Origin.Start) && ret.End == value.Origin.End && ret.End < guard.End
}

func (p IndexedProgram) validBranchResults(fn Function, c *CheckedConditional, specialized bool) bool {
	end := c.Condition.Origin.End
	if c.Right != nil {
		if (c.Logical != "||" && c.Logical != "&&") || uint64(end)+2 > uint64(c.Right.Origin.Start) {
			return false
		}
		end = c.Right.Origin.End
	} else if c.Logical != "" {
		return false
	}
	owners := [2]Span{c.Origin, c.Origin}
	if ret := c.GuardReturn; ret != (Span{}) {
		integer, ok := p.ResolveTypeName(c.Scope, "Int")
		if !ok || integer != fn.Result || !validGuardReturn(c.Origin, ret, end, c.True) ||
			c.Next == nil && (c.Origin.End >= c.False.Origin.Start || c.False.Origin.End >= fn.Origin.Primary.End) {
			return false
		}
		owners = [2]Span{ret, fn.Origin.Primary}
	} else if c.Next != nil || end >= c.True.Origin.Start || uint64(c.True.Origin.End)+6 > uint64(c.False.Origin.Start) ||
		c.False.Origin.End >= c.Origin.End {
		// Even without trivia the arms are separated by "}else{".
		return false
	}
	for i, arm := range []BodyOperation{c.True, c.False} {
		if i == 1 && c.Next != nil {
			return reflect.DeepEqual(arm, BodyOperation{})
		}
		b := c.path(arm)
		b.Result = len(b.Operations)
		if arm.Choice != nil || !p.validBodySuffix(fn, &b, owners[i], len(c.Prefix)) {
			return false
		}
		if arm.Call != 0 {
			if !specialized || !p.validBodyCall(arm) {
				return false
			}
			continue
		}
		// Terminal branches default before joining. Guard results independently
		// match the lexical Int; the if statement contributes no joined value.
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
