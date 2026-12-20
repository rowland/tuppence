package ir

import (
	"reflect"

	"github.com/rowland/tuppence/tup/ast"
)

// CheckedReservation retains the lexical element spelling and the selected
// capacity constructor. It creates an empty array, not a repeated element.
type CheckedReservation struct {
	Element              string
	Site                 Span
	Capacity             ArrayElement
	element, literal     string
	call, site, capacity Span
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

func (b arrayBuilder) loopReservation(call *ast.ArrayFunctionCall) (CheckedRegion, bool) {
	if call == nil || call.Initializer != nil {
		return CheckedRegion{}, false
	}
	size, _ := call.SizeArg.(*ast.IntegerLiteral)
	name, _ := call.TypeArg.(*ast.TypeIdentifier)
	if size == nil || name == nil {
		return CheckedRegion{}, false
	}
	id, init, d := b.generator(call, 0)
	if d != nil {
		b.p.Diagnostics = append(b.p.Diagnostics, *d)
		return CheckedRegion{}, false
	}
	capacity := *init.Generator.Capacity[0].Literal
	site := parsedFunctionOriginNode(name, b.p.SourceFiles).Primary
	a := &CheckedReservation{Element: name.Name, Site: site, Capacity: capacity,
		element: name.Name, literal: capacity.Text, call: init.Origin.Primary, site: site, capacity: capacity.Origin.Primary}
	op := BodyOperation{Origin: init.Origin.Primary, Result: id, Effect: EffectPure, Reserve: a}
	return CheckedRegion{Origin: op.Origin, Operations: []BodyOperation{op}}, true
}

func (p IndexedProgram) validReservation(fn Function, scope ScopeID, r CheckedRegion) bool {
	if len(r.Operations) != 1 || r.Switch != nil || r.constructor != 0 {
		return false
	}
	op := r.Operations[0]
	a := op.Reserve
	if a == nil || !reflect.DeepEqual(op, BodyOperation{Origin: r.Origin, Result: op.Result, Effect: EffectPure, Reserve: a}) {
		return false
	}
	t, ok := p.findType(op.Result)
	elem, visible := p.ResolveTypeName(scope, a.Element)
	if !ok || !visible || t.Kind != TypeArray || t.FixedLength || t.Element != elem || !p.concreteProjectionType(elem, make(map[TypeID]bool)) {
		return false
	}
	e := a.Capacity
	c := e.Origin.Primary
	return r.Origin == a.call && a.Element == a.element && a.Site == a.site && e.Text == a.literal && c == a.capacity &&
		r.Origin.contains(a.Site) && r.Origin.contains(c) && r.Origin.Start < a.Site.Start &&
		a.Site.End-a.Site.Start == uint32(len(a.Element)) && a.Site.End < c.Start &&
		c.End-c.Start == uint32(len(e.Text)) && c.End < r.Origin.End && len(e.Origin.DerivedFrom) == 0 &&
		e.Literal == LiteralInteger && e.Type == fn.Result && e.Fields == nil && e.Computation == nil &&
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
