package ir

import (
	"slices"

	"github.com/rowland/tuppence/tup/ast"
)

// An alias has no runtime operation. Keep the immediate lexical link, not
// just the slot it eventually reads. The owner witnesses the replaceable edge.
type relayAlias struct {
	name string
	at   Span
	rhs  BodyUse
}

type relayBindings struct {
	aliases []relayAlias
	reads   [2]BodyUse
	source  arrayRelaySource
}

func (a *relayBindings) clone() *relayBindings {
	if a == nil {
		return nil
	}
	b := *a
	b.aliases = slices.Clone(a.aliases)
	return &b
}

// Each formal has one live end. Extending only that end and consuming both
// ends rules out unused statements and forks. Resolve RHS before binding LHS.
func (a *relayBindings) resolve(fn Function, head string, site Span) ([2]BodyUse, bool) {
	var roots [2]BodyUse
	if len(fn.Parameters) != 2 {
		return roots, false
	}
	names := map[string]int{}
	var ends [2]int
	for i, param := range fn.Parameters {
		names[param.Name] = i
	}
	read := func(u *BodyUse) (int, bool) {
		slot, ok := names[u.Name]
		if !ok || slot < 0 || u.Name == "" || int(u.Origin.End-u.Origin.Start) != len(u.Name) {
			return 0, false
		}
		u.Definition = ends[slot]
		u.Parameter = 0
		if u.Definition == 0 {
			u.Parameter = slot + 1
		}
		return slot, true
	}
	prev := fn.Origin.Primary.Start
	for i := range a.aliases {
		v := &a.aliases[i]
		slot, ok := read(&v.rhs)
		_, bound := names[v.name]
		if !ok || bound || v.name == head || !fn.Origin.Primary.contains(v.at) || !fn.Origin.Primary.contains(v.rhs.Origin) ||
			v.at.Start < prev || int(v.at.End-v.at.Start) != len(v.name) || v.at.End >= v.rhs.Origin.Start || v.rhs.Origin.End > site.Start {
			return roots, false
		}
		names[v.rhs.Name] = -1
		names[v.name] = slot
		ends[slot] = i + 1
		prev = v.rhs.Origin.End
	}
	for i := range a.reads {
		u := &a.reads[i]
		slot, ok := read(u)
		if !ok {
			return roots, false
		}
		roots[i] = BodyUse{Name: u.Name, Origin: u.Origin, Parameter: slot + 1}
	}
	return roots, roots[0].Parameter != roots[1].Parameter
}

func (p *IndexedProgram) relayFrame(body parsedCallBody, fn Function) (*ArrayShift, arrayRelaySource) {
	var empty arrayRelaySource
	d := body.declaration
	if d == nil || d.Body == nil || d.Body.Source != d.Source || d.Body.Body == nil {
		return nil, empty
	}
	block := d.Body.Body
	expr := block.Expression
	if ret, ok := expr.(*ast.ReturnExpression); ok && ret != nil {
		expr = ret.Expression
	}
	if nilBodyNode(expr) {
		return nil, empty
	}
	n, ok := arrayFrameSyntax(expr)
	b := arrayBuilder{p: p, owner: fn, scope: body.callScope}
	if !ok || nilBodyNode(n.left) || nilBodyNode(n.right) || b.shiftHeadBlocked(n.name, arrayNames{module: body.moduleNames}) {
		return nil, empty
	}
	span := func(n ast.Node) Span { return parsedFunctionOriginNode(n, p.SourceFiles).Primary }
	use := func(e ast.Expression) BodyUse { return BodyUse{Name: parsedBareName(e), Origin: span(e)} }
	a := relayBindings{reads: [2]BodyUse{use(n.left), use(n.right)}}
	for _, stmt := range block.Statements {
		id, rhs := immutableBinding(stmt)
		if id == nil || nilBodyNode(rhs) || parsedBareName(rhs) == "" {
			return nil, empty
		}
		a.aliases = append(a.aliases, relayAlias{id.Name, span(id), use(rhs)})
	}
	site := span(expr)
	roots, ok := a.resolve(fn, n.name, site)
	if !ok || !functionDeclarationMatches(body.top) {
		return nil, empty
	}
	shift := b.frameShift(expr, n, site, roots[0], roots[1], 0)
	if shift == nil {
		return nil, empty
	}
	a.source = n.source(site, roots[0], roots[1], shift.written)
	if len(a.aliases) > 0 {
		shift.aliases = &a
	}
	return shift, a.source
}

func (s *ArrayShift) validRelayAliases(fn Function) bool {
	a := s.aliases
	owner := fn.relayAliases
	if a == nil || owner == nil || len(a.aliases) == 0 || a.source != owner.source || a.reads != owner.reads || !slices.Equal(a.aliases, owner.aliases) {
		return false
	}
	src := a.source
	replay := a.clone()
	roots, ok := replay.resolve(fn, s.Operator, src.site)
	return ok && replay.reads == a.reads && slices.Equal(replay.aliases, a.aliases) &&
		src.head == s.Operator && src.receiver == s.receiver && src.written == s.written && src.slot == s.Slot &&
		roots[0] == (BodyUse{Name: s.leftName, Origin: s.Left, Parameter: 2 - s.Slot}) &&
		roots[1] == (BodyUse{Name: s.Parameter, Origin: s.Right, Parameter: s.Slot + 1}) &&
		fn.Parameters[1-s.Slot].Type == s.Input && fn.Parameters[s.Slot].Type == s.Element
}

// Only claim a concrete body after proving the complete exact call. All
// other cases still go through ordinary statement and diagnostic traversal.
func (p *IndexedProgram) recordAliasedRelay(body parsedCallBody) bool {
	fn := p.Functions[body.index]
	d := body.declaration
	if fn.Generic || body.top.declaration == nil || body.top.ownerType != "" || d == nil || d.Body == nil ||
		d.Body.Body == nil || len(d.Body.Body.Statements) == 0 || !p.arrayInsertionSignature(fn) {
		return false
	}
	s, src := p.relayFrame(body, fn)
	if s == nil {
		return false
	}
	array, _ := p.findType(fn.Parameters[0].Type)
	s.Callee, s.Result = p.resolveRelayFrame(s, src.site, src.labels, array)
	provider, found := p.findFunction(s.Callee)
	if !found || !p.arrayInsertionSignature(provider) {
		return false
	}
	call := s.relayCall(src.site, src.labels, array.ID, array.Element)
	call.ID, call.arrayShift = p.nextCallExprID(), s
	if s.receiver {
		call.receiverSpan = s.Left
		call.receiverToken = &receiverToken{name: s.leftName, span: s.Left}
	}
	if !call.Valid() {
		return false
	}
	if p.selectedRelayMismatch(call, s.Callee) {
		// Preserve resolution order without publishing a failed specialization.
		diagnostic := relayMismatchDiagnostic(call.Origin)
		diagnostic.resolutionSlot = len(p.Calls) + 1
		p.Diagnostics = append(p.Diagnostics, diagnostic)
		return true
	}
	p.appendCall(call)
	p.checkArrayReturnCall(pendingArrayReturn{owner: fn.ID, index: len(p.Calls) - 1})
	p.Functions[body.index].relayAliases = s.aliases.clone()
	return true
}
