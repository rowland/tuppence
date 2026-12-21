package ir

import (
	"cmp"
	"reflect"
	"slices"

	"github.com/rowland/tuppence/tup/ast"
)

// CheckedRegion contains either a nested selection or one ordinary expression.
// Definitions are one-based and local to Operations. The final operation is
// the result. A literal result retains its selected constructor for validation.
type CheckedRegion struct {
	Origin      Span
	Operations  []BodyOperation
	Switch      *CheckedSwitch
	constructor FunctionID
	// Bare array steps may read another slot of the same type.
	carryName string
	carrySite Span
}

// orderedUses visits operation operands in order, including a choice's
// condition followed by both arms, regardless of which arm executes.
func (r CheckedRegion) orderedUses(yield func(BodyUse) bool) {
	visit := func(uses []BodyUse) bool {
		for _, u := range uses {
			if !yield(u) {
				return false
			}
		}
		return true
	}
	for _, op := range r.Operations {
		if !visit(op.Uses) {
			return
		}
		if c := op.Choice; c != nil && (!visit(c.True.Uses) || !visit(c.False.Uses)) {
			return
		}
	}
}

// collectResult lowers a terminal expression for a function or region. The
// observed node may instead be the enclosing return in a non-entry function.
func (r bodyReads) collectResult(expr ast.Expression, observed ast.Node, direct bool, visit func(parsedCallSite)) (ast.Expression, bool) {
	if expr != nil && r.prefix != nil {
		original := expr
		expr = (runtimeOperators{r.p, r.fn, r.env, r.scope}).expression(expr)
		if observed == original {
			observed = expr
		}
	}
	var recorded ExprID
	invalid := r.walk(expr, func(site parsedCallSite) {
		site.result = site.expr == expr
		site.direct = direct && site.result
		if site.expr == observed {
			site.recorded = &recorded
		}
		visit(site)
	}, nil)
	r.p.diagnoseFold(expr, r.env)
	if r.prefix != nil && !r.prefix.BareReturn {
		r.prefix.observeExpression(r.p, *r.fn, observed, recorded, true, r.env, r.operands)
	}
	return expr, invalid
}

// Gate diagnostics during the ordinary operand walk. In particular, it and
// block arguments need bindings these regions do not provide.
func (r bodyReads) regionOperand(expr ast.Expression) bool {
	switch n := expr.(type) {
	case *ast.IfExpression:
		return r.comparisons != nil && choiceCondition(n) != nil && n.HasElse && len(n.Blocks) == 2
	case *ast.TypeConstructorCall:
		if n == nil || expr != r.bindingRHS {
			return false
		}
		head, args, ok := r.p.concreteCallHead(r.scope, n)
		return ok && args != nil && !args.PartialApplication && r.p.callConstructorType(head) == r.fn.Result
	case *ast.IntegerLiteral, *ast.AddSubExpression, *ast.MulDivExpression, *ast.UnaryExpression:
		return true
	case *ast.StringLiteral:
		return !r.fn.Generic && r.p.checkedString(r.scope, r.fn.Result)
	case *ast.Identifier, *ast.FunctionIdentifier:
		name := parsedBareName(expr)
		slot := namedParameterIndex(r.fn.Parameters, name) + 1
		// A bare comparison alias retains the producer's Bool for diagnostics;
		// it is not an Int result and cannot introduce a new comparison slot.
		if _, saved := r.comparisons[slot]; saved && expr == r.bindingRHS {
			return false
		}
		return name != "it" && (r.moduleNames[name] == 0 || slot > 0)
	case *ast.FunctionCall:
		qualifier, name, ok := parsedCallExpressionHead(n.Function)
		// A lexical blocker matters only after home lookup, once argument
		// types are known. The ordinary call collector checks that fallback.
		child, _ := callResultHead(n)
		if _, receiver := r.p.receiverSource(r.scope, r.fn.ID, r.fn, r.env, qualifier); child != nil || receiver {
			return n.FunctionBlock == nil && n.Arguments != nil && !n.Arguments.PartialApplication
		}
		_, local := r.env[name]
		if !ok || qualifier == "" && local || r.prefix.shadowsHead(*r.fn, 0, qualifier, name) || n.FunctionBlock != nil || n.Arguments == nil || n.Arguments.PartialApplication {
			return false
		}
		if qualifier == "" && name == "sizeof" && r.p.builtinVisible(*r.fn, r.scope, name) {
			_, ok = r.layoutQuery(n)
			return ok
		}
		return true
	}
	return false
}

// Each region has a fresh definition space; no arm's results are visible in
// a sibling. Resolve calls now so the entire tree can succeed or fail together.
func (r bodyReads) region(expr ast.Expression) (CheckedRegion, bool) {
	return r.checkRegion(expr, nil, r.fn.Result, nil)
}

// A consumer with a fixed shape can diagnose a known result mismatch.
// Unsupported intermediate operations are not evidence of a mismatched result.
func (r bodyReads) checkRegion(expr ast.Expression, mismatch func(TypeID) *Diagnostic, expected TypeID, exitMatch *bool) (CheckedRegion, bool) {
	if nilBodyNode(expr) {
		return CheckedRegion{}, false
	}
	p, fn := r.p, *r.fn
	region := CheckedRegion{Origin: parsedFunctionOriginNode(expr, p.SourceFiles).Primary}
	if n, ok := expr.(*ast.SwitchExpression); ok {
		region.Switch = r.selection(n)
		return region, region.Switch != nil
	}
	b := CheckedBody{Owner: fn.ID, Scope: r.scope}
	r.prefix = &b
	supported := true
	if r.complete {
		r.regionOK = &supported
		r.computed = make(map[ExprID]bool)
	}
	first, before := len(p.Calls), len(p.Diagnostics)
	var root ExprID
	binding := r.binding
	if expr != r.bindingRHS {
		binding = nil
	}
	// With a function-wide resolution phase the operand walk already
	// establishes diagnostic order, including nested blocked selectors.
	if r.complete && r.resolution == nil {
		defer p.orderOperandDiagnostics(before)
	}
	_, invalid := r.collectResult(expr, expr, false, func(site parsedCallSite) {
		if call, ok := site.expr.(*ast.FunctionCall); ok {
			if op, ok := r.layoutQuery(call); ok {
				r.operands[call] = op
				return
			}
		}
		site.operands = r.operands
		site.frame = &fn
		if site.expr == r.bindingRHS {
			site.integerBinder = r.integerBinder
		}
		if binding != nil && site.expr == expr {
			_, original := immutableBinding(binding.write.bind)
			site.comparison, _ = original.(*ast.RelationalComparison)
		}
		start := len(p.Calls)
		p.recordParsedCallSiteExpression(r.scope, site, fn.Origin, fn.ID, fn.Generic)
		// All recorded integer operands here are known, even a plain
		// parameter. Block consumers of failed calls during the walk.
		if r.complete && len(p.Calls) > start {
			r.computed[p.Calls[start].ID] = true
			if site.result && expr == r.bindingRHS && len(p.Calls) == start+1 {
				root = p.Calls[start].ID
			}
		}
	})
	if r.complete {
		// As in ordinary bodies, immediate operand errors precede a denied
		// write, while deferred call-resolution errors follow it.
		if binding != nil && !binding.write.allowed() {
			p.reportRejectedWrite(binding.write)
			binding.reported = true
		}
		immediate := len(p.Diagnostics)
		selectedCalls := p.diagnoseCallSuffix(fn, first, r.computed)
		// A projected loop exit is checked against the declaration, never the
		// synthetic operand frame. Keep effects and mismatch in resolution order.
		if exitMatch != nil && immediate == before && !invalid {
			match, d := p.checkNominalReturn(expected, r.returnOperand(expr, root), selectedCalls)
			*exitMatch = match
			if d != nil {
				p.Diagnostics = append(p.Diagnostics, *d)
			}
		}
		if r.resolution != nil && len(p.Diagnostics) > immediate {
			*r.resolution = append(*r.resolution, p.Diagnostics[immediate:]...)
			p.Diagnostics = p.Diagnostics[:immediate]
			return region, false
		}
		if binding != nil && root.Valid() && len(p.Diagnostics) == before {
			selected := selectedCalls[root]
			if call := selected.Call; call.completeResultCall() && call.Indirect == nil {
				// Keep the selected type for recovery even without an executable slot.
				result, _ := p.selectedCallResult(call, selected, true)
				if p.ordinaryResult(r.scope, result) {
					binding.result = result
				} else if target, ok := p.checkedTarget(selected); ok {
					binding.result = target.Result
				}
			}
		}
		// Only a complete walk sets regionOK. Resolve independent children
		// before rejecting the probe, which publishes only diagnostics.
		if !supported {
			return region, false
		}
		if mismatch != nil && len(p.Diagnostics) == before && b.Result > 0 {
			if target, known := p.checkedTarget(selectedCalls[b.Operations[b.Result-1].Call]); known && target.Result.Valid() {
				if d := mismatch(target.Result); d != nil {
					p.Diagnostics = append(p.Diagnostics, *d)
					return region, true
				}
			}
		}
		if binding != nil && r.comparisons != nil && root.Valid() {
			if cmp, ok := binding.write.bind.Right.(*ast.RelationalComparison); ok && len(b.Operations) == 1 && b.Operations[0].Call == root {
				b.Operations[0].recordComparison(cmp)
				fn.Result = binding.result // validated by comparisonTruth before binding
			}
		}
		for _, selected := range selectedCalls {
			target, ok := p.checkedTarget(selected)
			if !ok || target.Result != fn.Result {
				return region, false
			}
		}
	}
	// Check range before constructor selection can reject the literal.
	// Loop operands are not returns from the synthetic integer frame. A
	// non-integer read can prove a shape error without being executable.
	if d, actual := b.scalarValueError(fn, expected); d != nil {
		p.Diagnostics = append(p.Diagnostics, *d)
	} else if actual.Valid() && len(p.Diagnostics) == before {
		if binding != nil {
			binding.result = actual
		}
		if mismatch != nil {
			if d := mismatch(actual); d != nil {
				r.p.Diagnostics = append(r.p.Diagnostics, *d)
			}
		}
		return region, false
	}
	// A diagnosed operand is not an unsupported switch shape. Keep visiting
	// siblings; checkSwitchBody discards the entire plan on any diagnostic.
	if r.complete && len(p.Diagnostics) > before {
		ds := p.Diagnostics[before:]
		for _, d := range ds {
			if d.Code == "PARSED_CALL_ARGS_UNSUPPORTED" || d.Code == "OVERLOAD_CALL_ARGS_UNSUPPORTED" {
				return region, false
			}
		}
		// Merge read, fold and call errors in child-first source order.
		if r.resolution != nil {
			return region, true
		}
		slices.SortStableFunc(ds, func(a, b Diagnostic) int {
			return cmp.Compare(a.Origin.Primary.End, b.Origin.Primary.End)
		})
		return region, true
	}
	if invalid {
		return region, false
	}
	if b.Unsupported.Valid() || b.Result == 0 {
		return region, false
	}
	for i := range b.Operations {
		op := &b.Operations[i]
		if op.Call.Valid() {
			if first >= len(p.Calls) || p.Calls[first].ID != op.Call || !p.resolveBodyCall(op) {
				return region, false
			}
			op.Plan.detachBodySources()
			first++
		}
		if op.Integer != nil {
			var ok bool
			region.constructor, _, ok = p.literalConstructor(r.scope, fn.Result, *op.Integer)
			if !ok {
				return region, false
			}
		}
	}
	region.Operations = b.Operations
	return region, first == len(p.Calls) && b.effectError(fn.Effect) == nil
}

func (p IndexedProgram) builtinVisible(fn Function, scope ScopeID, name string) bool {
	if namedParameterIndex(fn.Parameters, name) >= 0 {
		return false
	}
	for s := range p.lexicalScopes(scope) {
		if count, _, _ := p.lexicalNameBindings(s, name); count != 0 {
			return false
		}
		if !s.Parent.Valid() {
			return true
		}
	}
	return false
}

// Checked sizeof produces lexical Int and currently measures only I64
// operands. A generic switch's single binder specializes to that same Int.
func (p IndexedProgram) sizeofEligible(fn Function, scope ScopeID, slot int) bool {
	if slot < 1 || slot > len(fn.Parameters) || !p.builtinVisible(fn, scope, "sizeof") {
		return false
	}
	integer, ok := p.ResolveTypeName(scope, "Int")
	if !ok || fn.Result != integer || !p.checkedScalar(integer) {
		return false
	}
	return fn.Parameters[slot-1].Type == integer || fn.Generic && p.switchSignature(fn)
}

// sizeof is an unevaluated formal, not a call with a generic argument.
func (r bodyReads) layoutQuery(call *ast.FunctionCall) (BodyOperation, bool) {
	args := call.Arguments
	if parsedBareName(call.Function) != "sizeof" || call.ParameterTypes != nil || call.FunctionBlock != nil || args == nil || args.PartialApplication || args.LabeledArgs != nil || args.Args == nil || len(args.Args.Args) != 1 {
		return BodyOperation{}, false
	}
	arg := args.Args.Args[0]
	if arg == nil || arg.Spread || nilBodyNode(arg.Expr) {
		return BodyOperation{}, false
	}
	name := parsedBareName(arg.Expr)
	slot := namedParameterIndex(r.fn.Parameters, name) + 1
	if name == "" || !r.p.sizeofEligible(*r.fn, r.scope, slot) {
		return BodyOperation{}, false
	}
	use := BodyUse{Name: name, Parameter: slot, Origin: parsedFunctionOriginNode(arg.Expr, r.p.SourceFiles).Primary}
	return BodyOperation{Origin: parsedFunctionOriginNode(call, r.p.SourceFiles).Primary, Sizeof: slot, Uses: []BodyUse{use}, Result: r.fn.Result, Effect: EffectPure}, true
}

func (p IndexedProgram) validSizeof(fn Function, scope ScopeID, op BodyOperation) bool {
	if !p.sizeofEligible(fn, scope, op.Sizeof) || op.Name != "" || op.Integer != nil || op.Call != 0 || op.Choice != nil || !reflect.DeepEqual(op.Plan, ResolvedCallPlan{}) || len(op.Uses) != 1 || op.Result != fn.Result || op.Effect != EffectPure {
		return false
	}
	u := op.Uses[0]
	return u.Name != "" && u.Parameter == op.Sizeof && namedParameterIndex(fn.Parameters, u.Name)+1 == u.Parameter && u.Definition == 0 && op.Origin.contains(u.Origin) && u.Origin.End-u.Origin.Start == uint32(len(u.Name)) && u.Origin.Start-op.Origin.Start >= uint32(len("sizeof(")) && u.Origin.End < op.Origin.End
}

func (p IndexedProgram) validRegion(fn Function, scope ScopeID, r CheckedRegion) bool {
	return p.validRegionWithComparisons(fn, scope, r, nil)
}

func (p IndexedProgram) validRegionWithComparisons(fn Function, scope ScopeID, r CheckedRegion, slots loopComparisons) bool {
	b := CheckedBody{Owner: fn.ID, Scope: scope, Operations: r.Operations, Result: len(r.Operations)}
	if b.Result == 0 || b.Operations[b.Result-1].Origin != r.Origin || !p.validOperationSequence(fn, &b, r.Origin, 0, true, slots) {
		return false
	}
	for _, op := range b.Operations {
		if op.Name != "" || op.Effect != EffectPure || op.Result != fn.Result {
			return false
		}
		if op.Call.Valid() {
			if !p.validBodyCall(op) || op.Plan.Rest != nil {
				return false
			}
		}
	}
	if a := b.Operations[b.Result-1].Integer; a != nil {
		id, _, ok := p.literalConstructor(scope, fn.Result, *a)
		return ok && id == r.constructor && len(a.IntegerLiteral.Origin.DerivedFrom) == 0
	}
	return r.constructor == 0
}

func (r CheckedRegion) clone() CheckedRegion {
	r.Switch = r.Switch.clone()
	r.Operations = slices.Clone(r.Operations)
	for i := range r.Operations {
		op := &r.Operations[i]
		op.Uses = slices.Clone(op.Uses)
		if op.Choice != nil {
			c := *op.Choice
			for _, arm := range []*BodyOperation{&c.True, &c.False} {
				arm.Uses = slices.Clone(arm.Uses)
				if arm.Integer != nil {
					a := arm.Integer.cloneBodySource()
					arm.Integer = &a
				}
			}
			op.Choice = &c
		}
		if op.Reserve != nil {
			a := *op.Reserve
			op.Reserve = &a
		}
		if op.Shift != nil {
			s := *op.Shift
			op.Shift = &s
		}
		if op.StringLiteral != nil {
			s := *op.StringLiteral
			op.StringLiteral = &s
		}
		if op.Index != nil {
			x := *op.Index
			if x.Fallback.Integer != nil {
				a := x.Fallback.Integer.cloneBodySource()
				x.Fallback.Integer = &a
			}
			if x.Fallback.StringLiteral != nil {
				s := *x.Fallback.StringLiteral
				x.Fallback.StringLiteral = &s
			}
			op.Index = &x
		}
		op.Plan.Arguments = slices.Clone(op.Plan.Arguments)
		op.Plan.Defaults = slices.Clone(op.Plan.Defaults)
		op.Plan.detachBodySources()
		if op.Integer != nil {
			a := op.Integer.cloneBodySource()
			op.Integer = &a
		}
	}
	return r
}
