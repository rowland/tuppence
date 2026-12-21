package ir

import (
	"strconv"

	"github.com/rowland/tuppence/tup/ast"
)

// An open frame read has no concrete call, result or selected provider yet.
// Keep the source signature identities even when two []a terms look alike.
type genericArrayRelay struct {
	shift            *ArrayShift
	labels           [2]relayLabel
	declaration      DeclID
	scope            ScopeID
	definition, site Span
	name, binder     string
	result           TypeID
}

// Frame reads and labels stay in written order. Slot identifies the second
// read's owner parameter, so the other parameter is always 1-Slot.
type relayLabel struct {
	name    string
	ordinal int
	numeric bool
}

func (l relayLabel) String() string {
	if l.numeric {
		return strconv.Itoa(l.ordinal)
	}
	if l.name == "" {
		return "-"
	}
	return l.name
}

func (r *genericArrayRelay) call(input, element TypeID) CallExpr {
	return r.shift.relayCall(r.site, r.labels, input, element)
}

func (s *ArrayShift) relayCall(site Span, labels [2]relayLabel, input, element TypeID) CallExpr {
	if s.Slot == 0 {
		input, element = element, input
	}
	return s.labeledFrameCall(site, labels, input, element)
}

func (s *ArrayShift) labeledFrameCall(site Span, labels [2]relayLabel, first, second TypeID) CallExpr {
	call := s.frameCall(Origin{Primary: site}, first, second)
	for i, l := range labels {
		call.Arguments[i].Name = l.name
		if l.numeric {
			call.Arguments[i].Ordinal = &l.ordinal
		}
	}
	return call
}

// Keep the parsed call on its owner, independently of the replaceable edge.
// Equal-width declarations can have identical IDs and outer spans.
type arrayRelaySource struct {
	site, left, right   Span
	head, first, second string
	labels              [2]relayLabel
	slot                int
	written, receiver   bool
}

func (p *IndexedProgram) captureArrayRelay(body parsedCallBody) bool {
	fn := p.Functions[body.index]
	if body.top.declaration == nil || body.top.ownerType != "" || !fn.Generic || !p.arrayInsertionSignature(fn) {
		return false
	}
	node, _, _ := statementFreeBodyExpression(body.declaration)
	expr, ok := node.(ast.Expression)
	if !ok || nilBodyNode(expr) {
		return false
	}
	n, ok := arrayFrameSyntax(expr)
	if !ok || nilBodyNode(n.left) || nilBodyNode(n.right) {
		return false
	}
	frame := CheckedBody{}
	left, _ := frame.reference(fn, parsedBareName(n.left), parsedFunctionOriginNode(n.left, p.SourceFiles).Primary)
	right, _ := frame.reference(fn, parsedBareName(n.right), parsedFunctionOriginNode(n.right, p.SourceFiles).Primary)
	b := arrayBuilder{p: p, owner: fn, scope: body.callScope}
	if left.Parameter == 0 || right.Parameter == 0 || left.Parameter == right.Parameter ||
		b.shiftHeadBlocked(n.name, arrayNames{module: body.moduleNames}) || !functionDeclarationMatches(body.top) {
		return false
	}
	site := parsedFunctionOriginNode(expr, p.SourceFiles).Primary
	shift := b.frameShift(expr, n, site, left, right, 0)
	if shift == nil {
		return false
	}
	decl, ok := p.findDeclaration(fn.Declaration)
	_, written := expr.(*ast.FunctionCall)
	src := n.source(site, left, right, written)
	fn.relaySource = &src
	fn.arrayRelay = &genericArrayRelay{
		shift: shift, labels: n.labels, declaration: fn.Declaration, scope: body.declScope,
		definition: parsedFunctionOriginNode(body.declaration, p.SourceFiles).Primary, site: site,
		name: body.declaration.LHS.Name.Name, binder: fn.GenericParameters[0], result: fn.Result,
	}
	if !ok || !p.validArrayRelay(fn, decl) {
		return false
	}
	// Leave unsupported heads to ordinary checking. Do not rank the visible
	// overloads or publish a candidate until the element is concrete.
	call := fn.arrayRelay.call(fn.Parameters[0].Type, fn.Parameters[1].Type)
	for pos := range p.visibleFunctions(call) {
		provider := p.functionAt(pos)
		if p.arrayInsertionSignature(provider) && mapCallArgumentSlots(call, provider.Parameters, func(arg CallArgument, slot int) bool {
			return arg.Type == fn.Parameters[slot].Type
		}) {
			p.Functions[body.index] = fn
			return true
		}
	}
	return false
}

func (p IndexedProgram) validArrayRelay(fn Function, decl Declaration) bool {
	r := fn.arrayRelay
	if r == nil || r.shift == nil || !fn.Valid() || !p.arrayInsertionSignature(fn) || decl.OwnerType != 0 ||
		decl.Origin.Primary != r.definition || decl.Kind != DeclFunction || fn.Declaration != r.declaration ||
		decl.ID != r.declaration || decl.Name != r.name || decl.Scope != r.scope || fn.Origin.Primary != r.definition ||
		!r.definition.contains(r.site) || fn.GenericParameters[0] != r.binder || fn.Result != r.result {
		return false
	}
	s := r.shift
	scope, ok := p.findScope(r.scope)
	if !ok || !scope.Initial || scope.Kind != ScopeModule {
		return false
	}
	if id, found := p.functionBodyScope(fn.ID); found {
		inner, ok := p.findScope(id)
		if !ok || s.Scope != id || inner.Parent != r.scope || inner.Module != scope.Module {
			return false
		}
	} else if s.Scope != r.scope {
		return false
	}
	src := fn.relaySource
	return src.site == r.site && src.left == s.Left && src.right == s.Right &&
		src.head == s.Operator && src.first == s.leftName && src.second == s.Parameter && src.labels == r.labels && src.slot == s.Slot &&
		s.Owner == fn.ID && s.validSpans(r.site) && s.written == src.written && s.receiver == src.receiver &&
		s.Callee == 0 && s.Result == 0 && s.Source == (ArrayOperand{}) && s.relayParameters(fn) &&
		p.onlyForwardCall(fn, 0)
}

func (s *ArrayShift) relayParameters(fn Function) bool {
	return len(fn.Parameters) == 2 && (s.Slot == 0 || s.Slot == 1) &&
		fn.Parameters[1-s.Slot] == (FunctionParameter{Name: s.leftName, Type: s.Input}) &&
		fn.Parameters[s.Slot] == (FunctionParameter{Name: s.Parameter, Type: s.Element})
}

// ArrayForwardAt resolves one checked relay for a concrete array. Ordinary
// calls retain their recorded selection; open calls bind at the definition.
func (p IndexedProgram) ArrayForwardAt(id FunctionID, input TypeID) (FunctionID, bool) {
	fn, ok := p.findFunction(id)
	if !ok {
		return 0, false
	}
	if !fn.Generic {
		if fn.ArrayReturn == nil || !p.sameArrayShape(input, fn.Result) {
			return 0, false
		}
		return p.concreteArrayForward(fn, input)
	}
	if fn.arrayRelay == nil {
		return 0, false
	}
	decl, ok := p.forwardDeclaration(fn)
	array, found := p.findType(input)
	if !ok || !found || !array.Valid() || array.Kind != TypeArray || array.FixedLength || !p.validArrayRelay(fn, decl) {
		return 0, false
	}
	callee, found := p.resolveRelayEdge(fn.arrayRelay, array)
	if !found {
		return 0, false
	}
	return p.forwardProvider(fn, input, array.Element, callee)
}

func (p IndexedProgram) resolveRelayEdge(r *genericArrayRelay, array Type) (FunctionID, bool) {
	callee, _ := p.resolveRelayFrame(r.shift, r.site, r.labels, array)
	return callee, callee.Valid()
}

func (p IndexedProgram) resolveRelayFrame(s *ArrayShift, site Span, labels [2]relayLabel, array Type) (FunctionID, TypeID) {
	call := s.relayCall(site, labels, array.ID, array.Element)
	plan, result, _ := p.resolveArrayShiftAt(call, array, 1-s.Slot)
	if !plan.Function.Valid() || !p.sameArrayShape(array.ID, result) {
		return 0, 0
	}
	return plan.Function, result
}

// A literal in the element slot can keep adaptation deferred even though
// the array already supplies a concrete binding. Use the formal slot, not
// written order, and leave partial applications to the completed call.
func (p IndexedProgram) selectedRelayMismatch(call CallExpr, id FunctionID) bool {
	if call.Curry || len(call.Arguments) != 2 {
		return false
	}
	fn, ok := p.findFunction(id)
	if !ok || fn.arrayRelay == nil {
		return false
	}
	var input TypeID
	mapped := mapCallArgumentSlots(call, fn.Parameters, func(arg CallArgument, slot int) bool {
		if slot == 0 {
			input = arg.Type
		}
		return true
	})
	return mapped && p.relayMismatch(id, input)
}

// A signature alone cannot prove that an open body accepts this element.
// Follow only generic edges: concrete bodies are checked independently.
// Revisiting the same specialization is legal recursion, not an inlining proof.
func (p IndexedProgram) relayMismatch(id FunctionID, input TypeID) bool {
	fn, ok := p.findFunction(id)
	if !ok || fn.arrayRelay == nil {
		return false
	}
	array, ok := p.findType(input)
	if !ok || array.Kind != TypeArray || !p.concreteProjectionType(input, make(map[TypeID]bool)) {
		return false
	}
	seen := make(map[FunctionID]bool)
	for fn.arrayRelay != nil && !seen[fn.ID] {
		seen[fn.ID] = true
		next, applicable := p.resolveRelayEdge(fn.arrayRelay, array)
		if !applicable {
			return true
		}
		fn, ok = p.findFunction(next)
		if !ok {
			return true
		}
	}
	return false
}
