package ir

import (
	"reflect"

	"github.com/rowland/tuppence/tup/ast"
)

// CheckedReservation retains the lexical element spelling and the selected
// literal constructor. A named capacity keeps its type and site here and
// its binding in the operation's single use, evaluated in the outer frame.
type CheckedReservation struct {
	Element              string
	Site                 Span
	Capacity             ArrayElement
	element, literal     string
	call, site, capacity Span
}

// Argument exposes only a literal capacity. Named inputs use BodyOperation.Uses.
func (a CheckedReservation) Argument() (CallArgument, bool) {
	e := a.Capacity
	if e.Literal != LiteralInteger || e.Text != a.literal || e.Origin.Primary != a.capacity || len(e.Origin.DerivedFrom) != 0 {
		return CallArgument{}, false
	}
	return integerArgumentAt(e.Text, e.Origin)
}

// A failed initializer can leave a hole during diagnostic recovery only.
func (l *CheckedLoop) slotType(i int, fallback TypeID) TypeID {
	if i >= 0 && i < len(l.Initial) {
		if ops := l.Initial[i].Operations; len(ops) > 0 {
			return ops[len(ops)-1].Result
		}
	}
	return fallback
}

func (b arrayBuilder) loopReservation(call *ast.ArrayFunctionCall, env templateEnvironment) (CheckedRegion, bool) {
	if call == nil || call.Initializer != nil {
		return CheckedRegion{}, false
	}
	size, _ := call.SizeArg.(ast.Expression)
	name, _ := call.TypeArg.(*ast.TypeIdentifier)
	if nilBodyNode(size) || name == nil {
		return CheckedRegion{}, false
	}
	if _, literal := size.(*ast.IntegerLiteral); !literal && parsedBareName(size) == "" {
		return CheckedRegion{}, false
	}
	// An unavailable projection cannot establish a capacity mismatch.
	// Still check the element type independently in this private trial.
	if env[parsedBareName(size)].diagnosed {
		withoutSize := *call
		withoutSize.SizeArg = nil
		call = &withoutSize
	}
	id, init, d := b.generator(call, 0)
	if d != nil {
		b.p.Diagnostics = append(b.p.Diagnostics, *d)
		return CheckedRegion{}, false
	}
	if len(init.Generator.Capacity) != 1 {
		return CheckedRegion{}, false
	}
	step := init.Generator.Capacity[0]
	op := BodyOperation{Origin: init.Origin.Primary, Result: id, Effect: EffectPure}
	var capacity ArrayElement
	if step.Literal != nil {
		capacity = *step.Literal
	} else {
		capacity = ArrayElement{Type: step.Type, Origin: parsedFunctionOriginNode(size, b.p.SourceFiles)}
		body := CheckedBody{}
		u, ok := body.reference(b.owner, step.Parameter, capacity.Origin.Primary)
		if !ok {
			return CheckedRegion{}, false
		}
		op.Uses = []BodyUse{u}
	}
	site := parsedFunctionOriginNode(name, b.p.SourceFiles).Primary
	op.Reserve = &CheckedReservation{Element: name.Name, Site: site, Capacity: capacity,
		element: name.Name, literal: capacity.Text, call: init.Origin.Primary, site: site, capacity: capacity.Origin.Primary}

	return CheckedRegion{Origin: op.Origin, Operations: []BodyOperation{op}}, true
}

func (p IndexedProgram) validReservation(fn Function, scope ScopeID, r CheckedRegion) bool {
	if len(r.Operations) != 1 || r.Switch != nil || r.constructor != 0 {
		return false
	}
	op := r.Operations[0]
	a := op.Reserve
	if a == nil || !reflect.DeepEqual(op, BodyOperation{Origin: r.Origin, Result: op.Result, Effect: EffectPure, Reserve: a, Uses: op.Uses}) {
		return false
	}
	t, ok := p.findType(op.Result)
	elem, visible := p.ResolveTypeName(scope, a.Element)
	if !ok || !visible || t.Kind != TypeArray || t.FixedLength || t.Element != elem || !p.concreteProjectionType(elem, make(map[TypeID]bool)) {
		return false
	}
	e := a.Capacity
	c := e.Origin.Primary
	if r.Origin != a.call || a.Element != a.element || a.Site != a.site || e.Text != a.literal || c != a.capacity ||
		!r.Origin.contains(a.Site) || !r.Origin.contains(c) || r.Origin.Start >= a.Site.Start ||
		a.Site.End-a.Site.Start != uint32(len(a.Element)) || a.Site.End >= c.Start || c.End >= r.Origin.End || e.Type != fn.Result {
		return false
	}
	if a.literal == "" {
		if len(op.Uses) != 1 || !reflect.DeepEqual(e, ArrayElement{Type: fn.Result, Origin: Origin{Primary: c}}) {
			return false
		}
		u := op.Uses[0]
		body := CheckedBody{}
		return u.Origin == c && u.Name != "" && c.End-c.Start == uint32(len(u.Name)) &&
			body.validBodyReference(fn, 0, u, CallArgument{Type: fn.Result})
	}
	return op.Uses == nil && c.End-c.Start == uint32(len(e.Text)) && len(e.Origin.DerivedFrom) == 0 &&
		e.Literal == LiteralInteger && e.Fields == nil && e.Computation == nil &&
		e.Nested == nil && e.Label == "" && p.validArrayElement(fn, e, fn.Result, scope, arrayConstructors{})
}

func validArrayCarry(frame Function, r CheckedRegion, typ TypeID) bool {
	if len(r.Operations) != 1 || r.Switch != nil || r.constructor != 0 {
		return false
	}
	op := r.Operations[0]
	if len(op.Uses) != 1 || !reflect.DeepEqual(op, BodyOperation{Origin: r.Origin, Result: typ, Effect: EffectPure, Uses: op.Uses}) {
		return false
	}
	u := op.Uses[0]
	if u.Name != r.carryName || u.Origin != r.carrySite {
		return false
	}
	b := CheckedBody{}
	return u.Origin == r.Origin && u.Name != "" && u.Origin.End-u.Origin.Start == uint32(len(u.Name)) &&
		b.validBodyReference(frame, 0, u, CallArgument{Type: typ})
}

// The reservation path replays the enclosing block before checking its
// updates. Only loop updates can consume an earlier anonymous shift.
type shiftSyntax struct {
	name        string
	left, right ast.Expression
	receiver    bool
	labels      [2]relayLabel
}

func (n shiftSyntax) source(site Span, left, right BodyUse, written bool) arrayRelaySource {
	return arrayRelaySource{site: site, left: left.Origin, right: right.Origin,
		head: n.name, first: left.Name, second: right.Name, labels: n.labels, slot: right.Parameter - 1,
		written: written, receiver: n.receiver}
}

// Relays and loop updates retain both reads and labels in written order.
func arrayFrameSyntax(expr ast.Expression) (shiftSyntax, bool) {
	return frameSyntax(expr, false)
}

func frameSyntax(expr ast.Expression, nested bool) (shiftSyntax, bool) {
	switch n := expr.(type) {
	case *ast.MulDivExpression:
		name := shiftName(n.Operator)
		return shiftSyntax{name: name, left: n.Left, right: n.Right}, name != ""
	case *ast.FunctionCall:
		q, name, ok := parsedCallExpressionHead(n.Function)
		if n.ParameterTypes != nil || n.FunctionBlock != nil || n.Arguments == nil {
			return shiftSyntax{}, false
		}
		args := n.Arguments
		receiver := q != ""
		if !ok {
			child, head := callResultHead(n)
			if !nested || child == nil {
				return shiftSyntax{}, false
			}
			name, receiver, args = head, true, receiverArguments(n)
		} else if receiver {
			member, ok := n.Function.(*ast.MemberAccess)
			if !ok {
				return shiftSyntax{}, false
			}
			if _, ok := member.Object.(ast.Expression); !ok || parsedBareName(member.Object) != q {
				return shiftSyntax{}, false
			}
			args = receiverArguments(n)
		}

		var reads [2]ast.Expression
		i := 0
		actuals, curry, ok := lowerArguments(args, func(e ast.Expression) (CallArgument, bool) {
			if i == len(reads) || nilBodyNode(e) || !nested && parsedBareName(e) == "" {
				return CallArgument{}, false
			}
			reads[i] = e
			i++
			return CallArgument{}, true
		})
		if !ok || curry || len(actuals) != 2 {
			return shiftSyntax{}, false
		}
		return shiftSyntax{name, reads[0], reads[1], receiver, relayLabels(actuals)}, true
	}
	return shiftSyntax{}, false
}

func relayLabels(args []CallArgument) (labels [2]relayLabel) {
	for i, a := range args {
		labels[i].name = a.Name
		if a.Ordinal != nil {
			labels[i].ordinal, labels[i].numeric = *a.Ordinal, true
		}
	}
	return labels
}

type loopShiftNode struct {
	expr ast.Expression
	shiftSyntax
}

// Peel a single nested operand. Both leaves and every other operand
// must be frame reads; branching expressions stay with ordinary checking.
func loopShiftChain(expr ast.Expression) []loopShiftNode {
	var chain []loopShiftNode
	for !nilBodyNode(expr) {
		n, ok := frameSyntax(expr, true)
		if !ok || nilBodyNode(n.left) || nilBodyNode(n.right) {
			return nil
		}
		chain = append(chain, loopShiftNode{expr, n})
		switch {
		case parsedBareName(n.left) == "":
			if parsedBareName(n.right) == "" {
				return nil
			}
			expr = n.left
		case parsedBareName(n.right) == "":
			expr = n.right
		default:
			return chain
		}
	}
	return nil
}

func (r bodyReads) replayLoopShift(expr ast.Expression, replay *loopReplay) bool {
	bad, checked := replay.shiftMismatch[expr]
	if bad != nil {
		r.p.Diagnostics = append(r.p.Diagnostics, arrayShiftMismatch(parsedFunctionOriginNode(bad, r.p.SourceFiles)))
	}
	return checked
}

// Only an update result (possibly aliased) can cross the loop boundary by
// array shape. Operand aliases retain their exact type during recovery.
type loopUpdateType struct {
	typ     TypeID
	updated bool
}

func (replay *loopReplay) updateSlot(locals []CheckedLoopLocal, size, slot int, actual TypeID) bool {
	i := slot - 1 - (size - len(locals))
	return replay != nil && i >= 0 && i < len(locals) && replay.updateTypes[locals[i].Definition] == (loopUpdateType{typ: actual, updated: true})
}

func arrayCarry(u BodyUse, typ TypeID) CheckedRegion {
	op := BodyOperation{Origin: u.Origin, Result: typ, Effect: EffectPure, Uses: []BodyUse{u}}
	return CheckedRegion{Origin: u.Origin, Operations: []BodyOperation{op}, carryName: u.Name, carrySite: u.Origin}
}

// Rebuild provenance in lexical order, independently during checking and
// validation. Only the guarded read, reservations and actual shifts create
// origins. An alias copies one origin but retains its immediate written use.
type loopSlotOrigin struct {
	payload bool
	carried int
	shift   int
}

type loopOrigins map[int]loopSlotOrigin

// The preceding computed key may be separated from its read by aliases
// of carried arrays. Skip only those proven aliases, never another computation.
func (o loopOrigins) keySlot(base, end int) int {
	for end > base && o[end].carried != 0 {
		end--
	}
	return end
}

func (l *CheckedLoop) operandOrigins(base int) loopOrigins {
	o := loopOrigins{}
	for i, initial := range l.Initial {
		if i < len(l.names) && len(initial.Operations) == 1 && initial.Operations[0].Reserve != nil {
			slot := base - len(l.names) + i + 1
			o[slot] = loopSlotOrigin{carried: slot}
		}
	}
	return o
}

func (o loopOrigins) bind(slot, shifted int, source BodyUse) {
	if source.Parameter != 0 {
		o[slot] = o[source.Parameter]
	} else {
		o[slot] = loopSlotOrigin{shift: shifted}
	}
}

func (r bodyReads) loopUpdateAlias(rhs ast.Expression, origins loopOrigins) (CheckedRegion, bool) {
	name := parsedBareName(rhs)
	if name == "" || r.failedName(name) {
		return CheckedRegion{}, false
	}
	b := CheckedBody{}
	u, ok := b.reference(*r.fn, name, parsedFunctionOriginNode(rhs, r.p.SourceFiles).Primary)
	if !ok || u.Parameter == 0 {
		return CheckedRegion{}, false
	}
	typ := r.fn.Parameters[u.Parameter-1].Type
	if _, known := origins[u.Parameter]; !known || r.env[name].computed != typ {
		return CheckedRegion{}, false
	}
	return arrayCarry(u, typ), true
}

// A local has no contextual result slot. Infer its array input from the
// carried frame and the exact guarded payload, before binding the local.
func (r bodyReads) localLoopShift(chain []loopShiftNode, stage *CheckedLoop, replay *loopReplay) (CheckedRegion, bool) {
	if len(chain) == 0 {
		return CheckedRegion{}, false
	}
	slot := func(e ast.Expression) int { return namedParameterIndex(r.fn.Parameters, parsedBareName(e)) + 1 }
	for _, outer := range chain[:len(chain)-1] {
		if !replay.origins[slot(outer.left)].payload && !replay.origins[slot(outer.right)].payload {
			return CheckedRegion{}, false
		}
	}
	n := chain[len(chain)-1]
	left, right := slot(n.left), slot(n.right)
	if replay.origins[left].payload {
		left, right = right, left
	}
	if input, ok := replay.origins[left]; !ok || input.payload || !replay.origins[right].payload {
		return CheckedRegion{}, false
	}
	want := r.fn.Parameters[left-1].Type
	if t, _ := r.p.findType(want); t.Kind != TypeArray {
		return CheckedRegion{}, false
	}
	return r.loopShift(chain, want, replay, stage)
}

// Use the same lexical selection and token provenance as ordinary array
// shifts. Publish source proofs only after the entire expression succeeds.
func (r bodyReads) loopShift(chain []loopShiftNode, want TypeID, replay *loopReplay, step *CheckedLoop) (CheckedRegion, bool) {
	var region CheckedRegion
	proofs := step.shifts
	for i := len(chain) - 1; i >= 0; i-- {
		n := chain[i]
		value, ok := r.loopShiftOperation(chain[0].expr, n, region, want, replay)
		if !ok {
			return CheckedRegion{}, false
		}
		region.Origin = value.Origin
		region.Operations = append(region.Operations, value)
		proofs = append(proofs, n.source(value.Origin, value.Uses[0], value.Uses[1], value.Shift.written))
	}
	step.shifts = proofs
	return region, true
}

func (r bodyReads) loopShiftOperation(root ast.Expression, node loopShiftNode, prior CheckedRegion, want TypeID, replay *loopReplay) (BodyOperation, bool) {
	expr, n := node.expr, node.shiftSyntax
	at := parsedFunctionOriginNode(expr, r.p.SourceFiles)
	var previous TypeID
	read := func(e ast.Expression) (BodyUse, bool) {
		name := parsedBareName(e)
		if i := len(prior.Operations); name == "" && i > 0 {
			previous = prior.Operations[i-1].Result
			return BodyUse{Origin: prior.Origin, Definition: i}, true
		}
		b := CheckedBody{}
		return b.reference(*r.fn, name, parsedFunctionOriginNode(e, r.p.SourceFiles).Primary)
	}
	left, lok := read(n.left)
	right, rok := read(n.right)
	op := n.name
	if !lok || !rok {
		return BodyOperation{}, false
	}
	builder := arrayBuilder{p: r.p, owner: *r.fn, scope: r.scope}
	s := builder.frameShift(expr, n, at.Primary, left, right, previous)
	if s == nil {
		return BodyOperation{}, false
	}
	// A failed or unsupported local can hide a frame parameter without
	// installing a replacement slot. Its old type proves nothing.
	current := func(u BodyUse, typ TypeID) bool {
		if u.Definition != 0 {
			return true
		}
		local, bound := r.env[u.Name]
		return !bound || !local.diagnosed && local.computed == typ
	}
	if !current(left, s.Input) || !current(right, s.Element) {
		return BodyOperation{}, false
	}
	// Input and Element describe provider roles. Spans, Uses, the second
	// read's frame slot and call arguments always describe written order.
	call := s.labeledFrameCall(at.Primary, n.labels, s.Input, s.Element)
	arrayIndex := 0
	if n.labels != ([2]relayLabel{}) && r.p.sameArrayShape(s.Element, want) && !r.p.sameArrayShape(s.Input, want) {
		arrayIndex = 1
		s.Input, s.Element = s.Element, s.Input
	}
	// Array types have no home module, so even receiver calls fall back
	// to lexical lookup. Only concrete array operands prove a mismatch.
	if builder.shiftHeadBlocked(op, arrayNames{outer: r.env, module: r.moduleNames}) {
		if r.p.concreteShiftOperands(s.Input, s.Element) {
			replay.shiftMismatch[root] = nil
			if !r.failedName(op) {
				replay.shiftMismatch[root] = expr
			}
		}
		return BodyOperation{}, false
	}
	array, _ := r.p.findType(s.Input)
	plan, result, mismatch := r.p.resolveArrayShiftAt(call, array, arrayIndex)
	s.Callee, s.Result = plan.Function, result
	if mismatch || r.p.relayMismatch(s.Callee, s.Input) {
		replay.shiftMismatch[root] = expr
		return BodyOperation{}, false
	}
	// The reservation and the selected signature can own distinct array
	// IDs. Compare shapes at the loop boundary, retaining the exact result.
	if !r.p.sameArrayShape(s.Result, want) {
		return BodyOperation{}, false
	}
	value := BodyOperation{Origin: at.Primary, Result: s.Result, Effect: EffectPure, Shift: s, Uses: []BodyUse{left, right}, Plan: plan}
	return value, true
}

func (p IndexedProgram) validLoopShift(frame Function, scope ScopeID, r CheckedRegion, typ TypeID, origins loopOrigins, payload TypeID, sources []arrayRelaySource) bool {
	if origins == nil || r.Switch != nil || r.constructor != 0 || r.carryName != "" || r.carrySite != (Span{}) {
		return false
	}
	var previous BodyUse
	for i, op := range r.Operations {
		if !p.validLoopShiftOperation(frame, scope, op, typ, origins, payload, sources[i], previous) {
			return false
		}
		typ = op.Result
		previous = BodyUse{Origin: op.Origin, Definition: i + 1}
	}
	return previous.Origin == r.Origin
}

func (p IndexedProgram) validLoopShiftOperation(frame Function, scope ScopeID, op BodyOperation, typ TypeID, origins loopOrigins, payload TypeID, src arrayRelaySource, previous BodyUse) bool {
	s := op.Shift
	if s == nil || len(op.Uses) != 2 ||
		src.site != op.Origin || src.left != s.Left || src.right != s.Right || src.head != s.Operator ||
		src.first != s.leftName || src.second != s.Parameter || src.slot != s.Slot || src.written != s.written || src.receiver != s.receiver {
		return false
	}
	a, ok := p.findType(typ)
	if !ok || a.Element != payload || s.Input != typ || !p.sameArrayShape(s.Result, typ) || s.Element != payload || s.Source != (ArrayOperand{}) ||
		s.Owner != frame.ID || s.Scope != scope || !s.validSpans(op.Origin) || namedParameterIndex(frame.Parameters, s.Operator) >= 0 || p.parameterShadowsHead(scope, frame.ID, s.Operator) {
		return false
	}
	left, right := op.Uses[0], op.Uses[1]
	b := CheckedBody{}
	if left.Name != s.leftName || left.Origin != s.Left || left.Definition == 0 && s.Left.End-s.Left.Start != uint32(len(left.Name)) ||
		right.Name != s.Parameter || right.Origin != s.Right || s.Slot != right.Parameter-1 {
		return false
	}
	arrayIndex := 0
	first, second := typ, payload
	if origins[left.Parameter].payload {
		arrayIndex = 1
		first, second = payload, typ
	}
	input, item := op.Uses[arrayIndex], op.Uses[1-arrayIndex]
	if !origins[item.Parameter].payload || !b.validBodyReference(frame, 0, item, CallArgument{Type: payload}) {
		return false
	}
	if previous.Definition != 0 {
		if input != previous {
			return false
		}
	} else if !b.validBodyReference(frame, 0, input, CallArgument{Type: typ}) {
		return false
	}
	call := s.labeledFrameCall(op.Origin, src.labels, first, second)
	plan, result, _ := p.resolveArrayShiftAt(call, a, arrayIndex)
	return plan.Function == s.Callee && result == s.Result && !p.relayMismatch(s.Callee, typ) &&
		reflect.DeepEqual(op, BodyOperation{Origin: src.site, Result: s.Result, Effect: EffectPure, Shift: s, Uses: op.Uses, Plan: plan})
}
