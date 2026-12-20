package ir

import (
	"fmt"
	"maps"
	"slices"
	"strings"

	"github.com/rowland/tuppence/tup/ast"
)

// CheckedLoop starts with Initial, tests before each step and yields the
// zero-based Result slot on a false test. All step operands see the old state.
// One-based slots: formals, prefix bindings, carried state, then step locals.
// Initial sees only formals and the prefix. Shadowing never renumbers slots.
type CheckedLoop struct {
	Origin              Span
	Prefix              []CheckedLoopLocal
	Initial             []CheckedRegion
	Condition           CheckedRegion
	Truth               TruthPlan
	Locals              []CheckedLoopLocal
	Step                []CheckedRegion
	Outputs             []LoopOutput // logical slot order; nil for a terminal loop
	Result              int
	Integer, ReturnType TypeID
	Construction        *LoopConstruction
	owner               FunctionID
	scope               ScopeID
	names               []string
	outputs             []LoopOutput // independent source evidence
	parameters          []BodyUse    // source-selected reads, independent of mutable operations
}

func (l *CheckedLoop) parameterReads() []BodyUse {
	var reads []BodyUse
	collect := func(r CheckedRegion) {
		for _, op := range r.Operations {
			for _, u := range op.Uses {
				if u.Parameter != 0 {
					reads = append(reads, u)
				}
			}
		}
	}
	for _, v := range l.Prefix {
		collect(v.Value)
	}
	for _, r := range l.Initial {
		collect(r)
	}
	collect(l.Condition)
	for _, v := range l.Locals {
		collect(v.Value)
	}
	for _, r := range l.Step {
		collect(r)
	}
	return reads
}

type CheckedLoopLocal struct {
	Name       string
	Definition Span
	Value      CheckedRegion
	// Independent spelling and location of the literal source or guarded exit.
	literal     string
	literalSite Span
}

func (op BodyOperation) loopLiteral() (string, Span) {
	if op.Index != nil {
		op = op.Index.Fallback
	}
	if s := op.StringLiteral; s != nil {
		return s.Text, op.Origin
	}
	return "", Span{}
}

// LoopBody returns a detached checked loop for the lexical Int identity.
func (p IndexedProgram) LoopBody(id FunctionID, integer TypeID) (*CheckedLoop, bool) {
	fn, ok := p.findFunction(id)
	if !ok || fn.loop == nil || integer != fn.loop.Integer || !p.validLoopBody(fn) {
		return nil, false
	}
	out := *fn.loop
	if out.Construction != nil {
		c := *out.Construction
		out.Construction = &c
	}
	out.names = slices.Clone(out.names)
	out.Outputs = slices.Clone(out.Outputs)
	out.outputs = slices.Clone(out.outputs)
	out.parameters = slices.Clone(out.parameters)
	out.Condition = out.Condition.clone()
	out.Prefix = cloneLoopLocals(out.Prefix)
	out.Locals = cloneLoopLocals(out.Locals)
	out.Initial = slices.Clone(out.Initial)
	out.Step = slices.Clone(out.Step)
	for i := range out.Initial {
		out.Initial[i] = out.Initial[i].clone()
		out.Step[i] = out.Step[i].clone()
	}
	return &out, true
}

func cloneLoopLocals(locals []CheckedLoopLocal) []CheckedLoopLocal {
	out := slices.Clone(locals)
	for i := range out {
		out[i].Value = out[i].Value.clone()
	}
	return out
}

// Extend only the region's view, never the callable signature. Initializers
// have already been checked, so a carried binding can shadow an outer formal.
func (l *CheckedLoop) frame(fn Function) (Function, bool) {
	base := len(fn.Parameters)
	fn.Parameters = slices.Clone(fn.Parameters)
	for i, name := range l.names {
		if !bindLoopName(&fn, base, name, l.slotType(i, fn.Result)) {
			return Function{}, false
		}
	}
	return fn, true
}

// Hide outer spellings without changing the slot of any earlier read.
func bindLoopName(frame *Function, base int, name string, typ TypeID) bool {
	if name == "" || name == "_" || name == "it" || invalidTupleElementName([]string{name}) >= 0 {
		return false
	}
	if i := namedParameterIndex(frame.Parameters, name); i >= 0 {
		if i >= base {
			return false
		}
		frame.Parameters[i].Name = ""
	}
	frame.Parameters = append(frame.Parameters, FunctionParameter{Name: name, Type: typ})
	return true
}

func (p IndexedProgram) validLoopBody(fn Function) bool {
	return p.validateLoop(fn, nil)
}

// Selection and snapshot validation share the concrete regions. Selection
// additionally checks the caller's evidence against the open terms.
func (p IndexedProgram) validateLoop(fn Function, evidence []GenericOperationEvidence) bool {
	// A corrupt call can resolve back to a loop already under validation.
	// The stack travels with this value copy, so siblings are unaffected.
	if slices.Contains(p.loopStack, fn.ID) {
		return false
	}
	p.loopStack = append(slices.Clip(p.loopStack), fn.ID)
	l := fn.loop
	d, ok := p.findDeclaration(fn.Declaration)
	if !ok || d.OwnerType.Valid() || l == nil || !fn.Valid() || !fn.Origin.Primary.contains(l.Origin) {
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
	integer, hasText, ok := p.loopInteger(fn, scope)
	if !ok || integer != l.Integer || l.ReturnType != fn.Result || l.scope != scope || !p.validLoopProjection(fn, l) {
		return false
	}
	fn.Result = integer // scalar regions, not the enclosing return

	allowIndex := !fn.Generic && len(fn.Parameters) > 0 && p.indexResult(fn)
	if fn.Generic {
		if !p.validLoopTerms(fn, evidence) {
			return false
		}
		fn = loopFrame(fn)
	}
	for _, in := range p.Intrinsics {
		if in.Owner == fn.ID {
			return false
		}
	}
	owner := fn.Origin.Primary
	prev := owner.Start
	// The guarded read must supply exactly one conversion or array shift.
	var sourceSlot, payloadSlot, consumers int
	var collection, payload TypeID
	// Only original formals can supply a nonliteral collection. Resolve the
	// saved slot before extending the frame; validIndexRead checks the use
	// again after prefix, carried and local bindings have shadowed names.
	formals := fn.Parameters
	if hasText && l.indexSource() < 0 {
		x := l.indexRead()
		if x == nil || x.parameters[0] < 1 || x.parameters[0] > len(formals) {
			return false
		}
		sourceSlot = x.parameters[0]
		collection = formals[sourceSlot-1].Type
	}
	step := false
	ordered := func(f Function, r CheckedRegion) bool {
		if r.Switch != nil || !owner.contains(r.Origin) || r.Origin.Start <= prev || !p.validRegion(f, scope, r) {
			return false
		}
		prev = r.Origin.End
		if sourceSlot == 0 && !hasText {
			return true
		}
		for _, op := range r.Operations {
			for _, u := range op.Uses {
				if u.Parameter == 0 {
					continue
				}
				if u.Parameter == sourceSlot || hasText && u.Parameter > 0 && u.Parameter <= len(formals) && formals[u.Parameter-1].Type != integer {
					return false
				}
				if u.Parameter == payloadSlot {
					callee, ok := p.findFunction(op.Plan.Function)
					if !step || !ok || !indexConsumerPlan(callee, op.Plan, payload) || len(op.Uses) != 1 {
						return false
					}
					consumers++
				}
			}
		}
		return true
	}
	bindings := func(frame *Function, locals []CheckedLoopLocal, prefix bool) bool {
		base := len(frame.Parameters)
		for i, local := range locals {
			d := local.Definition
			if !owner.contains(d) || d.Start <= prev || d.End <= d.Start || d.End-d.Start != uint32(len(local.Name)) {
				return false
			}
			prev = d.End
			// A bare literal or folded template is not a fixed Int binding.
			r := local.Value
			if r.constructor.Valid() || len(r.Operations) == 0 {
				return false
			}
			op := r.Operations[0]
			if text, site := op.loopLiteral(); text != local.literal || site != local.literalSite {
				return false
			}
			typ := fn.Result
			if op.StringLiteral != nil || op.Index != nil {
				if !allowIndex || len(r.Operations) != 1 || r.Switch != nil || !owner.contains(r.Origin) ||
					r.Origin.Start <= prev || r.Origin.End <= r.Origin.Start || op.Origin != r.Origin ||
					!op.indexValueOnly() || namedParameterIndex(frame.Parameters, local.Name) >= 0 {
					return false
				}
				typ = op.Result
				if prefix {
					if sourceSlot != 0 || !p.validIndexSource(scope, op) {
						return false
					}
					sourceSlot, collection = base+i+1, typ
				} else {
					b := CheckedBody{Owner: fn.ID, Scope: scope}
					if sourceSlot == 0 || payloadSlot != 0 || i == 0 {
						return false
					}
					key := locals[i-1].Value.Operations
					if !key[len(key)-1].Call.Valid() || !p.validIndexRead(*frame, &b, 0, op, collection, l.ReturnType) ||
						op.Uses[0].Parameter != sourceSlot || op.Uses[1].Parameter != len(frame.Parameters) {
						return false
					}
					payloadSlot, payload = len(frame.Parameters)+1, typ
				}
				prev = r.Origin.End
			} else if !ordered(*frame, r) {
				return false
			}
			if !bindLoopName(frame, base, local.Name, typ) {
				return false
			}
		}
		return true
	}
	fn.Parameters = slices.Clone(fn.Parameters)
	if !bindings(&fn, l.Prefix, true) || prev >= l.Origin.Start {
		return false
	}
	owner, prev = l.Origin, l.Origin.Start
	for i, r := range l.Initial {
		if l.slotType(i, 0) != fn.Result {
			if fn.Generic || !owner.contains(r.Origin) || r.Origin.Start <= prev || !p.validReservation(fn, scope, r) {
				return false
			}
			prev = r.Origin.End
		} else if !ordered(fn, r) {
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
	if !bindings(&frame, l.Locals, false) {
		return false
	}
	step = true
	for i, r := range l.Step {
		if typ := l.slotType(i, 0); typ != fn.Result {
			if !owner.contains(r.Origin) || r.Origin.Start <= prev || len(r.Operations) != 1 {
				return false
			}
			if r.Operations[0].Shift != nil {
				if !p.validLoopShift(frame, scope, r, typ, payloadSlot, payload) {
					return false
				}
				consumers++
			} else if !validArrayCarry(frame, r, typ) {
				return false
			}
			prev = r.Origin.End
		} else if !ordered(frame, r) {
			return false
		}
	}
	return prev < l.Origin.End && (sourceSlot == 0 || consumers == 1) && slices.Equal(l.parameters, l.parameterReads())
}

// A terminal loop returns a scalar. An ordinal assignment may instead
// discard all but the selected result, which is read by the final expression.
func loopExpression(decl *ast.FunctionDeclaration) (*ast.ForExpression, *ast.OrdinalAssignmentLHS) {
	if decl == nil || decl.Body == nil || decl.Body.Body == nil {
		return nil, nil
	}
	block := decl.Body.Body
	if n, ok := block.Expression.(*ast.ForExpression); ok {
		return n, nil
	}
	if len(block.Statements) == 0 {
		return nil, nil
	}
	bind, ok := block.Statements[len(block.Statements)-1].(*ast.Assignment)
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
	return p.tryLoopBody(body, nil)
}

// Only independent proofs survive the indexed probe. Replay them at the
// original expressions, not after sibling or deferred call diagnostics.
type loopReplay struct {
	checkedExit bool
	badShifts   map[*ast.MulDivExpression]bool
}

func (p *IndexedProgram) tryLoopBody(body parsedCallBody, replay *loopReplay) bool {
	n, projection := loopExpression(body.declaration)
	if n == nil || n.Block == nil {
		return false
	}
	h, ok := n.Header.(*ast.ForHeader)
	if !ok || h == nil || h.Initializer == nil || h.Initializer.Assignment == nil || nilBodyNode(h.Condition) {
		return false
	}
	step := n.Block.Expression
	if h.StepExpr != nil {
		if step != nil || len(n.Block.Statements) != 0 {
			return false
		}
		step = h.StepExpr.Expression
	}
	if nilBodyNode(step) {
		return false
	}
	fn := p.Functions[body.index]
	parent, _ := p.findScope(body.declScope)
	integer, hasText, visible := p.loopInteger(fn, body.callScope)
	if !parent.Initial || !visible || fn.Generic || fn.Cast || fn.Any || fn.Effect != EffectPure {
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
	l := &CheckedLoop{owner: fn.ID, scope: body.callScope, Integer: integer, ReturnType: fn.Result, Origin: parsedFunctionOriginNode(n, p.SourceFiles).Primary}
	if n.Source == nil {
		return false
	}
	before := len(p.Diagnostics)
	trial := p.guardProbe()
	block := body.declaration.Body.Body
	prefix := block.Statements
	if projection != nil {
		prefix = prefix[:len(prefix)-1]
	}
	var tail, resolution, terminalResolution []Diagnostic
	var indexCandidate bool
	reject := func() bool {
		// The source and payload types are speculative until the entire loop
		// validates. Discard their diagnostics too: only the ordinary traversal
		// can recover the original call sites and diagnostic order.
		if indexCandidate {
			// Recovery cannot lower a projected argument without the loop frame.
			// Preserve the exit proof independently of diagnostic timing: call
			// resolution is deferred and shift operands may fail only on replay.
			replay.checkedExit = l.Construction != nil && trial.validLoopProjection(fn, l)
			return p.tryLoopBody(body, replay)
		}
		p.Diagnostics = append(trial.Diagnostics, tail...)
		p.Diagnostics = append(p.Diagnostics, resolution...)
		p.Diagnostics = append(p.Diagnostics, terminalResolution...)
		// A proven exit belongs to this replay even without a prefix or diagnostics.
		return len(prefix) != 0 || len(p.Diagnostics) != before || (replay != nil && replay.checkedExit)
	}
	shapeError := func(at ast.Node) bool {
		origin := parsedFunctionOriginNode(at, p.SourceFiles)
		if !origin.Valid() || origin.Primary.Start >= origin.Primary.End {
			origin = Origin{Primary: l.Origin}
		}
		trial.Diagnostics = append(trial.Diagnostics, parsedCallDiagnostic(origin, "BODY_LOOP_SHAPE", "loop bindings, initializer, step and projection must agree in shape"))
		return reject()
	}
	outer := fn
	outer.Result = integer
	allowIndex := replay == nil && len(fn.Parameters) > 0 && p.indexResult(outer) && loopIndexSourceMatches(body.declaration, hasText)
	outer.Parameters = slices.Clone(fn.Parameters)
	trial.ensureStorageConstructor(integer)
	reads := bodyReads{p: &trial, fn: &outer, scope: l.scope, env: templateEnvironment{}, operands: operandResults{}, complete: true, moduleNames: body.moduleNames, resolution: &resolution}
	declared := localBindings{}
	reads.integerBinder = body.integerBinder
	l.Prefix, ok = reads.loopBindings(prefix, before, declared, nil, allowIndex)
	indexCandidate = allowIndex && (hasText || l.indexSource() >= 0)
	if indexCandidate {
		replay = &loopReplay{badShifts: make(map[*ast.MulDivExpression]bool)}
	}
	reads.integerBinder = ""

	// Check an unsupported terminal expression in the outer frame, before
	// carried names and step locals enter scope. Only its diagnostics survive,
	// and they follow those of the loop in source order.
	if projection != nil {
		if integer != fn.Result && indexCandidate {
			trial.loopConstruction(fn, l, projection, block.Expression)
		} else {
			trial.checkLoopProjection(fn, l, projection, block.Expression)
		}
		bind := block.Statements[len(prefix)].(*ast.Assignment)
		terminal := reads
		terminal.env = maps.Clone(reads.env)
		// Assignment permission comes from the preceding declaration, not
		// from whether the final expression selects a single result slot.
		for _, id := range projection.Identifiers {
			if id == nil || id.Name == "_" {
				continue
			}
			old, seen := declared[id.Name]
			if seen {
				ok = false
				if !canReassign(old.mutable, bind) {
					at := parsedFunctionOriginNode(id, p.SourceFiles)
					tail = append(tail, parsedCallDiagnostic(at, "BODY_DUPLICATE_BINDING", "duplicate local binding "+id.Name))
					continue
				}
			}
			declared[id.Name] = localBinding{}
			terminal.env[id.Name] = localTemplate{owner: fn.ID}
		}
		if replay != nil && replay.checkedExit {
			ok = false // diagnostic replay only
		} else if l.Result < 0 || len(projection.Identifiers) < 2 {
			probe := trial.guardProbe()
			terminal.p, terminal.operands = &probe, operandResults{}
			terminal.resolution = &terminalResolution
			terminal.loopBindingRegion(block.Expression)
			tail = append(tail, probe.Diagnostics[len(trial.Diagnostics):]...)
			ok = false
		}
	}
	if len(initial) != len(lhs.Identifiers) {
		return shapeError(lhs)
	}
	for _, id := range lhs.Identifiers {
		l.names = append(l.names, id.Name)
	}
	if projection == nil {
		if len(initial) != 1 {
			return reject()
		}
	} else {
		// One binding may hold an entire tuple. Only compare arities
		// when both sides explicitly destructure the carried value.
		if len(projection.Identifiers) < 2 || len(initial) < 2 {
			ok = false
		} else if len(projection.Identifiers) != len(initial) {
			return shapeError(projection)
		}
	}
	// Eligibility controls publication, not diagnostic traversal. Keep
	// checking independent operands in the same disposable lexical frame.
	executable := ok

	l.Initial, ok = reads.loopSlots(initial, 0, body.declaration, nil, nil)
	executable = executable && ok
	frame, ok := l.frame(outer)
	if !ok {
		return reject()
	}
	reads.fn = &frame
	for i, name := range l.names {
		reads.env[name] = localTemplate{owner: fn.ID, computed: frame.Parameters[len(outer.Parameters)+i].Type, diagnosed: !l.slotType(i, 0).Valid()}
	}
	l.Condition, l.Truth, ok = reads.loopCondition(h.Condition)
	executable = executable && ok
	l.Locals, ok = reads.loopBindings(n.Block.Statements, before, localBindings{}, l, indexCandidate)
	executable = executable && ok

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
		l.Step, ok = reads.loopSlots(next, 1, nil, l, replay)
	} else if len(initial) > 1 {
		// A single expression may return a tuple. Probe without demanding
		// Int; only a successfully checked scalar proves a shape error.
		prior := len(trial.Diagnostics)
		if _, scalar := reads.loopRegions([]ast.Expression{step}, len(initial)); scalar && len(trial.Diagnostics) == prior {
			return shapeError(step)
		}
	}
	if !executable || !ok || len(trial.Diagnostics) != before || len(resolution) != 0 {
		return reject()
	}
	l.parameters = l.parameterReads()
	fn.loop = l
	if !trial.validLoopBody(fn) {
		return reject()
	}
	trial.Functions[body.index] = fn
	p.publishProbe(trial)
	return true
}

// Keep the source assignment paired with its lowered RHS. A rejected
// write still checks that RHS, but cannot change the preceding binding.
type bindingProbe struct {
	write    localWrite
	result   TypeID
	reported bool
}

func (r bodyReads) checkLoopWrite(write localWrite) (CheckedRegion, bool, bool, TypeID) {
	rhs := write.bind.Right
	if _, comparison := rhs.(*ast.RelationalComparison); comparison {
		rhs = (runtimeOperators{r.p, r.fn, r.env}).initializer(write.bind)
	}
	r.binding = &bindingProbe{write: write, result: r.env[parsedBareName(rhs)].computed}
	value, supported, failed := r.loopBindingRegion(rhs)

	if !write.allowed() && !r.binding.reported {
		r.p.reportRejectedWrite(write)
	}
	return value, supported, failed, r.binding.result
}

// All loop bindings, including denied writes, check the same operand forms.
// Keep constructor recognition local to the root of this one RHS.
func (r bodyReads) loopBindingRegion(rhs ast.Expression) (value CheckedRegion, supported, failed bool) {
	start := len(r.p.Diagnostics)
	deferred := len(*r.resolution)
	r.failedRead = &failed
	r.bindingRHS = rhs
	values, ok := r.loopRegions([]ast.Expression{rhs}, 0)
	if ok {
		value = values[0]
	}
	return value, ok, failed || len(r.p.Diagnostics) != start || len(*r.resolution) != deferred
}

// Probe all tuple members before installing any names. A bad member does
// not poison a sibling whose position is known independently.
func (r bodyReads) loopBreakout(bind *ast.Assignment, write localWrite, declared localBindings) bool {
	lhs, _ := bind.Left.(*ast.OrdinalAssignmentLHS)
	tuple, _ := bind.Right.(*ast.TupleLiteral)
	var failed []bool
	if lhs != nil && lhs.RestOperator == nil && tuple != nil && !tuple.Labeled && len(lhs.Identifiers) == len(tuple.Members) {
		failed = make([]bool, len(tuple.Members))
		for i, member := range tuple.Members {
			if member != nil {
				_, _, failed[i] = r.loopBindingRegion(member.Value)
			}
		}
	} else {
		_, _, bad := r.loopBindingRegion(bind.Right)
		if lhs != nil && bad {
			for range lhs.Identifiers {
				failed = append(failed, true)
			}
		}
	}
	if slices.Contains(failed, true) {
		// No templates can be installed. Do not fold the same members
		// again or overwrite a previous binding with a failed write.
		for i, id := range lhs.Identifiers {
			if id == nil || id.Name == "_" {
				continue
			}
			if _, seen := declared[id.Name]; !seen {
				r.env[id.Name] = localTemplate{owner: r.fn.ID, diagnosed: failed[i]}
				declared[id.Name] = localBinding{mutable: bind.Mut}
			}
		}
		return true
	}
	declared.maskBreakout(bind)
	return r.env.after(r.p, bind, *r.fn, write) != nil
}

// Extend only the private region frame. Each RHS sees the preceding bindings.
func (r bodyReads) loopBindings(stmts []ast.Statement, before int, declared localBindings, loop *CheckedLoop, allowIndex bool) ([]CheckedLoopLocal, bool) {
	var locals []CheckedLoopLocal

	base := len(r.fn.Parameters)
	complete := true
	for _, stmt := range stmts {
		write := declared.planWrite(stmt, Function{})
		if !write.allowed() {
			r.checkLoopWrite(write)
			continue
		}
		if write.name == "" {
			complete = false
			switch node := stmt.(type) {
			case *ast.Assignment:
				if !r.loopBreakout(node, write, declared) {
					return locals, false
				}
			case ast.Expression:
				r.loopBindingRegion(node)
			}
			continue
		}
		rhs := write.bind.Right

		_, nested := rhs.(*ast.SwitchExpression)
		// Keep checking later bindings against the original frame even when
		// an unsupported local prevents execution. A template need not fit Int.
		_, folded := r.p.foldInteger(write.bind.Right, r.env)
		var value CheckedRegion
		var supported, failed bool
		var result TypeID
		literal := folded || signedInteger(rhs)
		typ := r.fn.Result
		var op BodyOperation
		var indexed bool
		if allowIndex && !write.seen {
			op, indexed = r.loopIndexValue(stmt, loop, base)
		}
		if indexed {
			typ = op.Result
			value, supported = CheckedRegion{Origin: op.Origin, Operations: []BodyOperation{op}}, true
		} else if !literal {
			value, supported, failed, result = r.checkLoopWrite(write)
		}
		declared[write.name] = localBinding{mutable: write.bind.Mut || write.old.mutable}
		if failed {
			if !write.seen {
				r.env[write.name] = localTemplate{owner: r.fn.ID, diagnosed: true}
			}
			complete = complete && len(r.p.Diagnostics) > before
			continue
		}
		id, _ := immutableBinding(stmt)
		if id == nil || write.seen || nested || literal {
			complete = false
			r.env = r.env.after(r.p, stmt, *r.fn, write)
			continue
		}
		// A resolved result can inform later diagnostics without becoming
		// an executable Int slot. Preserve that fact through local aliases.
		if !supported || !bindLoopName(r.fn, base, id.Name, typ) {
			complete = false
			r.env[id.Name] = localTemplate{owner: r.fn.ID, computed: result}
			continue
		}
		r.env[id.Name] = localTemplate{owner: r.fn.ID, computed: typ}
		text, site := op.loopLiteral()
		locals = append(locals, CheckedLoopLocal{Name: id.Name, Definition: parsedFunctionOriginNode(id, r.p.SourceFiles).Primary, Value: value, literal: text, literalSite: site})
	}
	return locals, complete
}

func (l *CheckedLoop) indexSource() int {
	return slices.IndexFunc(l.Prefix, func(local CheckedLoopLocal) bool {
		return len(local.Value.Operations) == 1 && local.Value.Operations[0].StringLiteral != nil
	})
}

func (l *CheckedLoop) indexRead() *CheckedIndex {
	for _, local := range l.Locals {
		if ops := local.Value.Operations; len(ops) == 1 && ops[0].Index != nil {
			return ops[0].Index
		}
	}
	return nil
}

// A nil loop denotes the prefix. Without a literal prefix, resolve the
// collection by name. The preceding loop local still supplies the key.
func (r bodyReads) loopIndexValue(stmt ast.Statement, loop *CheckedLoop, base int) (BodyOperation, bool) {
	_, rhs := immutableBinding(stmt)
	var slot int
	if loop == nil {
		if _, ok := rhs.(*ast.StringLiteral); !ok || r.fn.Generic {
			return BodyOperation{}, false
		}
	} else {
		if _, ok := rhs.(*ast.LogicalOrExpression); !ok || len(r.fn.Parameters) <= base {
			return BodyOperation{}, false
		}
		if i := loop.indexSource(); i >= 0 {
			slot = base - len(loop.names) - len(loop.Prefix) + i + 1
		}
	}
	r.prefix = &CheckedBody{Owner: r.fn.ID, Scope: r.scope}
	result := r.fn.Result
	if loop != nil {
		result = loop.ReturnType
	}
	if !r.appendIndexBinding(stmt, slot, len(r.fn.Parameters), result) {
		return BodyOperation{}, false
	}
	op := r.prefix.Operations[0]
	// CheckedLoopLocal owns the definition; the region contains only its RHS.
	op.Name, op.Definition = "", Span{}
	return op, true
}

func (r bodyReads) loopCondition(expr ast.Expression) (CheckedRegion, TruthPlan, bool) {
	if cmp, ok := expr.(*ast.RelationalComparison); ok && cmp != nil {
		invalid := false
		for _, e := range []ast.Expression{cmp.Left, cmp.Right} {
			switch {
			case nilBodyNode(e), r.invalid(e, nil):
				invalid = true
			case parsedBareName(e) == "" && !signedInteger(e):
				// Computed operands are not executable here yet. Walk them
				// for independent errors, even if the other operand failed.
				r.loopRegions([]ast.Expression{e}, 0)
				invalid = true
			}
		}
		if invalid {
			return CheckedRegion{}, TruthPlan{}, false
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
	return r.loopSlots(values, width, nil, nil, nil)
}

// Initializers see the outer frame. All steps see the same old slots;
// only the projected slot must agree with the enclosing result.
func (r bodyReads) loopSlots(values []ast.Expression, width int, initial *ast.FunctionDeclaration, step *CheckedLoop, replay *loopReplay) ([]CheckedRegion, bool) {
	regions := make([]CheckedRegion, len(values))
	complete := true
	var builder *arrayBuilder
	for i, v := range values {
		if _, nested := v.(*ast.SwitchExpression); nested {
			return nil, false
		}
		if nilBodyNode(v) {
			return nil, false
		}
		if call, array := v.(*ast.ArrayFunctionCall); initial != nil && array {
			if builder == nil {
				if !indexBlockMatches(initial) {
					return nil, false
				}
				builder = &arrayBuilder{p: r.p, scope: r.scope, owner: *r.fn, cache: arrayConstructors{}, add: r.p.callBodyAllocator()}
			}
			var ok bool
			regions[i], ok = builder.loopReservation(call)
			complete = complete && ok
			continue
		}
		var mismatch func(TypeID) *Diagnostic
		want := r.fn.Result
		if step != nil {
			want = step.slotType(i, want)
		}
		if width > 0 {
			at := parsedFunctionOriginNode(v, r.p.SourceFiles)
			mismatch = func(result TypeID) *Diagnostic {
				if width == 1 && result == want {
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
			if step != nil {
				if n, ok := v.(*ast.MulDivExpression); ok && replay != nil && n.Operator == ast.OpShiftLeft {
					if replay.badShifts[n] {
						r.p.Diagnostics = append(r.p.Diagnostics, arrayShiftMismatch(at))
						continue
					}
					if want != r.fn.Result && step.indexRead() != nil {
						regions[i], ok = r.loopShift(n, at, want, replay)
						complete = complete && ok
						continue
					}
				}
				b := CheckedBody{}
				u, bound := b.reference(*r.fn, parsedBareName(v), at.Primary)
				if bound && u.Name != "" {
					actual := r.fn.Parameters[u.Parameter-1].Type
					if d := mismatch(actual); d != nil {
						r.p.Diagnostics = append(r.p.Diagnostics, *d)
						continue
					}
					if actual != r.fn.Result {
						op := BodyOperation{Origin: at.Primary, Result: actual, Effect: EffectPure, Uses: []BodyUse{u}}
						regions[i] = CheckedRegion{Origin: op.Origin, Operations: []BodyOperation{op},
							carryName: u.Name, carrySite: at.Primary}
						continue
					}
				}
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
			complete = false
			continue
		}
		region, ok := r.checkRegion(v, mismatch)
		if !ok {
			complete = false
			continue
		}
		if step != nil && len(region.Operations) > 0 {
			if d := mismatch(region.Operations[len(region.Operations)-1].Result); d != nil {
				r.p.Diagnostics = append(r.p.Diagnostics, *d)
				continue
			}
		}
		regions[i] = region
	}
	return regions, complete
}

func (l *CheckedLoop) dump(out *strings.Builder) {
	fmt.Fprintf(out, "  loop owner=%d scope=%d at=%v names=%v result=%d truth=%d predicate=%d\n", l.owner, l.scope, l.Origin, l.names, l.Result, l.Truth.Mode, l.Truth.Predicate)
	for i, o := range l.Outputs {
		fmt.Fprintf(out, "    output slot=%d name=%s definition=%v use=%v\n", i, o.Name, o.Definition, o.Use)
	}
	if c := l.Construction; c != nil {
		fmt.Fprintf(out, "    construct integer=%d return=%d constructor=%d type=%s at=%v projection=%s definition=%v use=%v\n", l.Integer, l.ReturnType, c.Function, c.TypeName, c.Origin, c.Name, c.Definition, c.Use)
	}
	region := func(role string, r CheckedRegion) {
		fmt.Fprintf(out, "    %s at=%v constructor=%d\n", role, r.Origin, r.constructor)
		dumpBodyOperations(out, r.Operations)
	}
	for _, local := range l.Prefix {
		region(fmt.Sprintf("prefix %s definition=%v", local.Name, local.Definition), local.Value)
	}
	for _, r := range l.Initial {
		region("initial", r)
	}
	region("condition", l.Condition)
	for _, local := range l.Locals {
		region(fmt.Sprintf("local %s definition=%v", local.Name, local.Definition), local.Value)
	}
	for _, r := range l.Step {
		region("step", r)
	}
	out.WriteString("  end loop\n")
}
