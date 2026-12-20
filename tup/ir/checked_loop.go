package ir

import (
	"fmt"
	"slices"
	"strings"

	"github.com/rowland/tuppence/tup/ast"
)

// CheckedLoop starts with Initial, tests before each step and yields the
// zero-based Result slot on a false test. All step operands see the old state.
// One-based parameter uses in Condition and Step follow the function formals
// with the carried slots. Initial can only see the original formals.
type CheckedLoop struct {
	Origin    Span
	Initial   []CheckedRegion
	Condition CheckedRegion
	Truth     TruthPlan
	Step      []CheckedRegion
	Result    int
	owner     FunctionID
	scope     ScopeID
	names     []string
}

// LoopBody returns a detached checked loop for the lexical Int identity.
func (p IndexedProgram) LoopBody(id FunctionID, integer TypeID) (*CheckedLoop, bool) {
	fn, ok := p.findFunction(id)
	if !ok || fn.loop == nil || integer != fn.Result || !p.validLoopBody(fn) {
		return nil, false
	}
	out := *fn.loop
	out.names = slices.Clone(out.names)
	out.Condition = out.Condition.clone()
	out.Initial = slices.Clone(out.Initial)
	out.Step = slices.Clone(out.Step)
	for i := range out.Initial {
		out.Initial[i] = out.Initial[i].clone()
		out.Step[i] = out.Step[i].clone()
	}
	return &out, true
}

// Extend only the region's view, never the callable signature. Initializers
// have already been checked, so a carried binding can shadow an outer formal.
func (l *CheckedLoop) frame(fn Function) (Function, bool) {
	if invalidTupleElementName(l.names) >= 0 {
		return Function{}, false
	}
	fn.Parameters = slices.Clone(fn.Parameters)
	for _, name := range l.names {
		if name == "" || name == "_" || name == "it" {
			return Function{}, false
		}
		if i := namedParameterIndex(fn.Parameters, name); i >= 0 {
			fn.Parameters[i].Name = ""
		}
		fn.Parameters = append(fn.Parameters, FunctionParameter{Name: name, Type: fn.Result})
	}
	return fn, true
}

func (p IndexedProgram) validLoopBody(fn Function) bool {
	l := fn.loop
	d, ok := p.findDeclaration(fn.Declaration)
	if !ok || d.OwnerType.Valid() || l == nil || !p.switchSignature(fn) || !fn.Origin.Primary.contains(l.Origin) {
		return false
	}
	parent, ok := p.findScope(d.Scope)
	if !ok || !parent.Initial {
		return false
	}
	scope, found := p.functionBodyScope(fn.ID)
	if !found {
		scope = d.Scope
	}
	integer, ok := p.ResolveTypeName(scope, "Int")
	if !ok || integer != fn.Result || l.scope != scope {
		return false
	}
	for _, in := range p.Intrinsics {
		if in.Owner == fn.ID {
			return false
		}
	}
	prev := l.Origin.Start
	ordered := func(f Function, r CheckedRegion) bool {
		if r.Switch != nil || !l.Origin.contains(r.Origin) || r.Origin.Start <= prev || !p.validRegion(f, scope, r) {
			return false
		}
		prev = r.Origin.End
		return true
	}
	for _, r := range l.Initial {
		if !ordered(fn, r) {
			return false
		}
	}
	frame, ok := l.frame(fn)
	if !ok || len(l.Condition.Operations) != 1 {
		return false
	}
	op := l.Condition.Operations[0]
	predicate := frame
	predicate.Result = op.Result
	if !ordered(predicate, l.Condition) {
		return false
	}
	truth, ok := p.comparisonTruth(scope, op, nil)
	if !ok || truth != l.Truth {
		return false
	}
	for _, r := range l.Step {
		if !ordered(frame, r) {
			return false
		}
	}
	return prev < l.Origin.End
}

// A terminal loop returns a scalar. An ordinal assignment may instead
// discard all but the selected result, which is read by the final expression.
func loopExpression(decl *ast.FunctionDeclaration) (*ast.ForExpression, *ast.OrdinalAssignmentLHS) {
	if decl == nil || decl.Body == nil || decl.Body.Body == nil {
		return nil, nil
	}
	block := decl.Body.Body
	if len(block.Statements) == 0 {
		n, _ := block.Expression.(*ast.ForExpression)
		return n, nil
	}
	if len(block.Statements) != 1 {
		return nil, nil
	}
	bind, ok := block.Statements[0].(*ast.Assignment)
	if !ok || bind == nil || bind.Mut {
		return nil, nil
	}
	projection, _ := bind.Left.(*ast.OrdinalAssignmentLHS)
	if projection == nil || projection.RestOperator != nil {
		return nil, nil
	}
	n, _ := bind.Right.(*ast.ForExpression)
	return n, projection
}

func loopProjection(fn Function, lhs *ast.OrdinalAssignmentLHS, expr ast.Expression) int {
	if nilBodyNode(expr) {
		return -1
	}
	name := parsedBareName(expr)
	if name == "" || name == "_" || namedParameterIndex(fn.Parameters, name) >= 0 {
		return -1
	}
	slot := -1
	for i, id := range lhs.Identifiers {
		if id == nil {
			return -1
		}
		if id.Name == "_" {
			continue
		}
		if name != id.Name || slot >= 0 {
			return -1
		}
		slot = i
	}
	return slot
}

// A failed probe may contribute diagnostics, never calls or constructors.
// Return true when this pass owns the body so the flat collector cannot
// publish an unrelated prefix or diagnose the projection a second time.
func (p *IndexedProgram) checkLoopBody(body parsedCallBody) bool {
	n, projection := loopExpression(body.declaration)
	if n == nil || n.Block == nil || len(n.Block.Statements) != 0 {
		return false
	}
	h, ok := n.Header.(*ast.ForHeader)
	if !ok || h == nil || h.Initializer == nil || h.Initializer.Assignment == nil || nilBodyNode(h.Condition) {
		return false
	}
	step := n.Block.Expression
	if h.StepExpr != nil {
		if step != nil {
			return false
		}
		step = h.StepExpr.Expression
	}
	if nilBodyNode(step) {
		return false
	}
	fn := p.Functions[body.index]
	parent, _ := p.findScope(body.declScope)
	integer, visible := p.ResolveTypeName(body.callScope, "Int")
	if !parent.Initial || !visible || integer != fn.Result || fn.Generic || fn.Cast || fn.Any || fn.Effect != EffectPure || !p.switchSignature(fn) {
		return false
	}
	a := h.Initializer.Assignment
	lhs, _ := a.Left.(*ast.OrdinalAssignmentLHS)
	if lhs == nil || len(lhs.Identifiers) == 0 {
		return false
	}
	initial, ok := templateValues(a, lhs)
	if !ok {
		return false
	}
	l := &CheckedLoop{owner: fn.ID, scope: body.callScope, Origin: parsedFunctionOriginNode(n, p.SourceFiles).Primary}
	if n.Source == nil {
		return false
	}
	before := len(p.Diagnostics)
	trial := p.guardProbe()
	shapeError := func(at ast.Node) bool {
		origin := parsedFunctionOriginNode(at, p.SourceFiles)
		if !origin.Valid() || origin.Primary.Start >= origin.Primary.End {
			origin = Origin{Primary: l.Origin}
		}
		p.Diagnostics = append(trial.Diagnostics, parsedCallDiagnostic(origin, "BODY_LOOP_SHAPE", "loop bindings, initializer, step and projection must agree in shape"))
		return true
	}
	if len(initial) != len(lhs.Identifiers) {
		return shapeError(lhs)
	}
	for _, id := range lhs.Identifiers {
		l.names = append(l.names, id.Name)
	}
	if projection == nil {
		if len(initial) != 1 {
			return false
		}
	} else {
		// One binding may hold an entire tuple. Only compare arities
		// when both sides explicitly destructure the carried value.
		if len(projection.Identifiers) < 2 || len(initial) < 2 {
			return false
		}
		if len(projection.Identifiers) != len(initial) {
			return shapeError(projection)
		}
		l.Result = loopProjection(fn, projection, body.declaration.Body.Body.Expression)
		if l.Result < 0 {
			return false
		}
	}
	frame, ok := l.frame(fn)
	if !ok {
		return false
	}
	trial.ensureStorageConstructor(integer)
	reads := bodyReads{p: &trial, fn: &fn, scope: l.scope, env: templateEnvironment{}, operands: operandResults{}, complete: true, moduleNames: body.moduleNames}
	l.Initial, ok = reads.loopRegions(initial, 0)
	if !ok {
		return false
	}
	reads.fn = &frame
	for _, name := range l.names {
		reads.env[name] = localTemplate{owner: fn.ID, computed: integer}
	}
	l.Condition, l.Truth, ok = reads.loopCondition(h.Condition)
	// A rejected condition doesn't prevent checking independent step operands.
	if !ok && len(trial.Diagnostics) == before {
		return false
	}
	if t, isTuple := step.(*ast.TupleLiteral); isTuple && t != nil && !t.Labeled && (len(initial) == 1 || len(t.Members) != len(initial)) {
		// Check the children before rejecting their parent. There is no
		// matching set of slots against which to check member types.
		for _, member := range t.Members {
			if member != nil {
				reads.loopRegions([]ast.Expression{member.Value}, 0)
			}
		}
		return shapeError(step)
	}
	next, ok := templateValues(&ast.Assignment{Right: step}, lhs)
	if ok {
		l.Step, ok = reads.loopRegions(next, 1)
	} else if len(initial) > 1 {
		// A single expression may return a tuple. Probe without demanding
		// Int; only a successfully checked scalar proves a shape error.
		prior := len(trial.Diagnostics)
		if _, scalar := reads.loopRegions([]ast.Expression{step}, len(initial)); scalar && len(trial.Diagnostics) == prior {
			return shapeError(step)
		}
	}
	if len(trial.Diagnostics) != before {
		p.Diagnostics = trial.Diagnostics
		return true
	}
	if !ok {
		return false
	}
	fn.loop = l
	if !trial.validLoopBody(fn) {
		return false
	}
	trial.Functions[body.index] = fn
	p.publishProbe(trial)
	return true
}

func (r bodyReads) loopCondition(expr ast.Expression) (CheckedRegion, TruthPlan, bool) {
	if cmp, ok := expr.(*ast.RelationalComparison); ok && cmp != nil {
		for _, e := range []ast.Expression{cmp.Left, cmp.Right} {
			if !nilBodyNode(e) {
				r.invalid(e, nil)
			}
		}
	}
	first := len(r.p.Calls)
	op := r.p.comparison(*r.fn, &CheckedConditional{Scope: r.scope}, expr, nil)
	r.p.diagnoseCallSuffix(*r.fn, first, nil)
	if op == nil || !r.p.resolveBodyCall(op) {
		return CheckedRegion{}, TruthPlan{}, false
	}
	op.Plan.detachBodySources()
	truth, ok := r.p.comparisonTruth(r.scope, *op, nil)
	return CheckedRegion{Origin: op.Origin, Operations: []BodyOperation{*op}}, truth, ok
}

// Width is the number of carried slots expected from each expression.
// Zero checks the expression without imposing a step shape.
func (r bodyReads) loopRegions(values []ast.Expression, width int) ([]CheckedRegion, bool) {
	regions := make([]CheckedRegion, len(values))
	for i, v := range values {
		if _, nested := v.(*ast.SwitchExpression); nested {
			return nil, false
		}
		if nilBodyNode(v) {
			return nil, false
		}
		var mismatch func(TypeID) *Diagnostic
		if width > 0 {
			at := parsedFunctionOriginNode(v, r.p.SourceFiles)
			mismatch = func(result TypeID) *Diagnostic {
				if width == 1 && result == r.fn.Result {
					return nil
				}
				if width > 1 {
					t, known := r.p.findType(result)
					if !known || t.Kind == TypeUnion || t.Kind == TypeTuple && len(t.Elements) == width {
						return nil
					}
				}
				d := parsedCallDiagnostic(at, "BODY_LOOP_SHAPE", "loop step must match the initializer type")
				return &d
			}
		}
		if _, comparison := v.(*ast.RelationalComparison); comparison {
			before := len(r.p.Diagnostics)
			region, _, resolved := r.loopCondition(v)
			if resolved && mismatch != nil && len(r.p.Diagnostics) == before {
				if d := mismatch(region.Operations[0].Result); d != nil {
					r.p.Diagnostics = append(r.p.Diagnostics, *d)
				}
			}
			if len(r.p.Diagnostics) > before {
				continue
			}
			return nil, false
		}
		region, ok := r.checkRegion(v, mismatch)
		if !ok {
			return nil, false
		}
		regions[i] = region
	}
	return regions, true
}

func (l *CheckedLoop) dump(out *strings.Builder) {
	fmt.Fprintf(out, "  loop owner=%d scope=%d at=%v names=%v result=%d truth=%d predicate=%d\n", l.owner, l.scope, l.Origin, l.names, l.Result, l.Truth.Mode, l.Truth.Predicate)
	region := func(role string, r CheckedRegion) {
		fmt.Fprintf(out, "    %s at=%v constructor=%d\n", role, r.Origin, r.constructor)
		dumpBodyOperations(out, r.Operations)
	}
	for _, r := range l.Initial {
		region("initial", r)
	}
	region("condition", l.Condition)
	for _, r := range l.Step {
		region("step", r)
	}
	out.WriteString("  end loop\n")
}
