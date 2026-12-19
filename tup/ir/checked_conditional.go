package ir

import (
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
	// Prefix runs once before a guard. Definition links in all paths
	// are one-based positions in this ordered list of immutable calls.
	Prefix      []BodyOperation
	Condition   BodyOperation
	Logical     string
	Right       *BodyOperation
	Truth       TruthPlan
	True, False BodyOperation
	// For a guard, Origin covers only the if. True supplies the explicit
	// return; False is the function's normal result outside that if.
	GuardReturn Span
}

func (p *IndexedProgram) checkConditional(fn Function, pending *CheckedBody, n *ast.IfExpression, tail ast.Expression) *CheckedConditional {
	if n == nil || len(n.Conditions) != 1 || !p.checkedScalar(fn.Result) {
		return nil
	}
	if tail != nil {
		if n.HasElse || len(n.Blocks) != 1 {
			return nil
		}
	} else if !n.HasElse || len(n.Blocks) != 2 {
		return nil
	}
	if nilBodyNode(n.Conditions[0]) {
		return nil
	}
	scope := pending.Scope
	c := &CheckedConditional{Owner: fn.ID, Scope: scope, Origin: parsedFunctionOriginNode(n, p.SourceFiles).Primary}
	var operands []ast.Expression
	switch v := n.Conditions[0].(type) {
	case *ast.LogicalOrExpression:
		c.Logical, operands = "||", v.Operands
	case *ast.LogicalAndExpression:
		c.Logical, operands = "&&", v.Operands
	case *ast.RelationalComparison:
		operands = []ast.Expression{v}
	default:
		return nil
	}
	if c.Logical != "" && len(operands) != 2 {
		return nil
	}
	fn.Conditional = c
	for _, op := range pending.Operations {
		if !p.resolveBodyCall(&op) {
			return nil
		}
		op.Plan.detachBodySources()
		c.Prefix = append(c.Prefix, op)
	}
	if !p.validGuardPrefix(fn, c) {
		return nil
	}
	trial := p.constructorProbe()
	valid := true
	for i, expr := range operands {
		op := trial.comparison(fn, c, expr)
		if op == nil || !trial.resolveCondition(fn, c, op) {
			valid = false
			continue
		}
		// A sibling or arm that fails to lower must not hide a known effect.
		b := CheckedBody{Operations: []BodyOperation{*op}}
		if d := b.effectError(fn.Effect); d != nil {
			p.Diagnostics = append(p.Diagnostics, *d)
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
	// On failure, the normal checked-body pass still diagnoses selected
	// prefix effects. Nothing from the comparison probe is published.
	if !valid || c.effectError(fn) != nil || !trial.conditionalArms(fn, n, c, tail) {
		return nil
	}
	if d := c.unusedError(); d != nil {
		p.Diagnostics = append(p.Diagnostics, *d)
		return nil
	}
	p.publishProbe(trial)
	return c
}

func (p *IndexedProgram) comparison(fn Function, c *CheckedConditional, expr ast.Expression) *BodyOperation {
	scope := c.Scope
	cmp, ok := expr.(*ast.RelationalComparison)
	if !ok || cmp == nil || nilBodyNode(cmp.Left) || nilBodyNode(cmp.Right) {
		return nil
	}
	predicate := map[ast.RelOp]string{ast.OpLt: "lt?", ast.OpGt: "gt?", ast.OpEq: "eq?"}[cmp.Operator]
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
	return &BodyOperation{Origin: at, Call: call.ID, Uses: uses}
}

// A comparison or result sees only the prefix, never its sibling. Clip
// before appending so checking one path cannot overwrite another.
func (c *CheckedConditional) path(ops ...BodyOperation) CheckedBody {
	return CheckedBody{Scope: c.Scope, Operations: append(slices.Clip(c.Prefix), ops...)}
}

func (p IndexedProgram) validGuardPrefix(fn Function, c *CheckedConditional) bool {
	if len(c.Prefix) == 0 {
		return true
	}
	integer, ok := p.ResolveTypeName(c.Scope, "Int")
	if !ok || integer != fn.Result {
		return false
	}
	for _, op := range c.Prefix {
		if !op.Call.Valid() || op.Name == "" || op.Result != integer ||
			op.Definition.Start <= fn.Origin.Primary.Start || op.Definition.End >= op.Origin.Start || op.Origin.End >= c.Origin.Start {
			return false
		}
	}
	b := c.path()
	return p.validBodyOperations(fn, &b, fn.Origin.Primary)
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
		expr := values[j]
		if nilBodyNode(expr) || !signedInteger(expr) && parsedCallArgumentValueName(expr) == "" {
			return false
		}
		b := c.path()
		b.observe(p, fn, expr, 0, true, nil)
		if b.Unsupported.Valid() || b.Result != len(c.Prefix)+1 || b.scalarResultError(fn) != nil {
			return false
		}
		*arm = b.Operations[b.Result-1]
	}
	return p.validConditionalArms(fn, c)
}

func (c CheckedConditional) unusedError() *Diagnostic {
	if len(c.Prefix) == 0 {
		return nil
	}
	b := c.path()
	consumers := []BodyOperation{c.Condition, c.True, c.False}
	if c.Right != nil {
		consumers = append(consumers, *c.Right)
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
	c := *fn.Conditional
	if !p.validGuardPrefix(fn, &c) {
		return false
	}
	for _, op := range c.Prefix {
		if !p.validBodyCall(op) {
			return false
		}
	}
	if c.Right != nil {
		right := *c.Right
		if !p.resolveCondition(fn, &c, &right) || !reflect.DeepEqual(right, *c.Right) {
			return false
		}
	}
	return p.resolveCondition(fn, &c, &c.Condition) && c.effectError(fn) == nil && p.validConditionalArms(fn, &c) && c.unusedError() == nil &&
		c.Truth == fn.Conditional.Truth && reflect.DeepEqual(c.Condition, fn.Conditional.Condition)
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
	op := *operation
	if op.Name != "" || len(op.Uses) != 2 || op.Uses[0].Name == "" ||
		op.Origin.Start != op.Uses[0].Origin.Start || op.Origin.End != op.Uses[1].Origin.End ||
		// The first operand must be separated from the if keyword.
		uint64(c.Origin.Start)+3 > uint64(op.Origin.Start) || op.Uses[0].Origin.End >= op.Uses[1].Origin.Start {
		return false
	}
	// The comparison is not the function result. Each arm independently is.
	b := c.path(op)
	if !p.validBodySuffix(fn, &b, c.Origin, len(c.Prefix)) {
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
	if !ok || plan.Arguments[0].Adaptation != AdaptExact {
		return false
	}
	right := plan.Arguments[1]
	if op.Uses[1].Name != "" {
		// Equal storage does not make a distinct nominal type an Int.
		integer, visible := p.ResolveTypeName(scope, "Int")
		if !visible || call.Arguments[0].Type != integer || call.Arguments[1].Type != integer || right.Adaptation != AdaptExact {
			return false
		}
	} else if right.Adaptation != AdaptLiteral || right.Storage != StorageI64 {
		return false
	}
	operation.Plan, operation.Result, operation.Effect = plan, target.Result, target.Effect
	c.Truth, ok = p.PlanTruthTest(target.Result)
	return ok && c.Truth.Mode == TruthPredicate
}

func (p IndexedProgram) validConditionalArms(fn Function, c *CheckedConditional) bool {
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
		// Only a unary sign can immediately follow the keyword (return-1).
		minStart := uint64(ret.Start) + uint64(len("return "))
		if a := c.True.Integer; a != nil && a.IntegerLiteral != nil && a.IntegerLiteral.Origin.Primary.Start > c.True.Origin.Start {
			minStart--
		}
		if !ok || integer != fn.Result || !c.Origin.contains(ret) || end >= ret.Start ||
			minStart > uint64(c.True.Origin.Start) || ret.End != c.True.Origin.End ||
			ret.End >= c.Origin.End || c.Origin.End >= c.False.Origin.Start || c.False.Origin.End >= fn.Origin.Primary.End {
			return false
		}
		owners = [2]Span{ret, fn.Origin.Primary}
	} else if len(c.Prefix) != 0 || end >= c.True.Origin.Start || uint64(c.True.Origin.End)+6 > uint64(c.False.Origin.Start) ||
		c.False.Origin.End >= c.Origin.End {
		// Even without trivia the arms are separated by "}else{".
		return false
	}
	for i, arm := range []BodyOperation{c.True, c.False} {
		b := c.path(arm)
		b.Result = len(b.Operations)
		if arm.Call != 0 || !p.validBodySuffix(fn, &b, owners[i], len(c.Prefix)) {
			return false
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
