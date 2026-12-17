package ir

import "slices"

// ArrayBuild describes how to populate one unpublished destination. Operands
// and their evaluation order stay on the owner's initializer. Placement, byte
// sizes, and the choice between copying and sharing data are separate decisions.
type ArrayBuild uint8

const (
	ArrayEmpty ArrayBuild = iota + 1
	ArrayReserve
	ArrayBulkScalar
	ArrayLiteralBytes
	ArrayStores
	ArrayRepeat
	ArrayGenerate
)

// ArrayStoragePlan is derived from a checked snapshot, not attached to a type.
// Dynamic reservations evaluate Capacity once. Only generators with a body
// use that clamped count as the number of elements to initialize.
type ArrayStoragePlan struct {
	Owner            FunctionID
	Site             Span // Evaluation site, not the template definition.
	Local            bool // Site.Start selects an ArrayLocal instead of BodyArray.
	Array, Element   TypeID
	Build            ArrayBuild
	Count            uint64 // Static slot count; never the requested capacity.
	EvaluateCapacity bool
	DropPrefix       bool // Conservative until layout proves destruction unnecessary.
}

// PlanArrayReturn covers the direct construction on the normal return path.
// Aliases, call results and guard exits must not replay a producer here.
func (p IndexedProgram) PlanArrayReturn(owner FunctionID) (ArrayStoragePlan, bool) {
	fn, ok := p.Functions.Find(owner)
	if !ok || fn.BodyArray == nil {
		return ArrayStoragePlan{}, false
	}
	d, ok := p.Declarations.Find(fn.Declaration)
	if !ok || !p.validArrayReturn(fn, d.Scope) {
		return ArrayStoragePlan{}, false
	}
	return p.planArrayInit(owner, fn.arrayTailType(), fn.BodyArray, fn.BodyArray.Origin.Primary, false)
}

// PlanArrayLocals lists constructions in source order for a straight-line
// body. Existing calls produce their own values. Transfers and aliases refer
// to the original site; they never add an evaluation. Decline guarded bodies
// until construction can be scheduled separately on each path.
func (p IndexedProgram) PlanArrayLocals(owner FunctionID) ([]ArrayStoragePlan, bool) {
	fn, ok := p.Functions.Find(owner)
	if !ok || len(fn.ArrayGuards) != 0 {
		return nil, false
	}
	d, ok := p.Declarations.Find(fn.Declaration)
	if !ok || !p.validArrayLocals(fn, d.Scope) {
		return nil, false
	}
	var plans []ArrayStoragePlan
	for i := range fn.ArrayLocals {
		local := &fn.ArrayLocals[i]
		if local.Producer.Valid() {
			continue
		}
		plan, ok := p.planArrayInit(owner, local.Type, &local.Init, local.site(), true)
		if !ok {
			return nil, false
		}
		plans = append(plans, plan)
	}
	return plans, true
}

func (p IndexedProgram) planArrayInit(owner FunctionID, id TypeID, a *ArrayInit, site Span, local bool) (ArrayStoragePlan, bool) {
	t, ok := p.Types.Find(id)
	if !ok || t.Kind != TypeArray {
		return ArrayStoragePlan{}, false
	}
	elem, ok := p.Types.Find(t.Element)
	if !ok || !elem.Valid() {
		return ArrayStoragePlan{}, false
	}
	plan := ArrayStoragePlan{Owner: owner, Site: site, Local: local, Array: t.ID, Element: t.Element, Count: a.Length}
	// Only known scalar storage is proven trivial. In particular, a byte
	// sequence wrapper is not a byte, nor is a union a scalar payload.
	plain := elem.Kind == TypeNominal && elem.Representation.Valid() && elem.Representation != StorageBytes && elem.Representation != StoragePTR
	switch {
	case a.Generator != nil:
		plan.EvaluateCapacity = len(a.Generator.Capacity) > 0
		plan.Build = ArrayGenerate
		if len(a.Generator.Body) == 0 {
			plan.Build = ArrayReserve
		}
	case a.Length == 0:
		plan.Build = ArrayEmpty
	case a.Fill:
		plan.Build = ArrayRepeat
	default:
		plan.Build = ArrayStores
		if plain {
			plan.Build = ArrayBulkScalar
		} else if p.IntrinsicStorage(t.Element) == StorageBytes {
			plan.Build = ArrayLiteralBytes
		}
		for _, e := range a.Elements {
			// Never bypass a computed value or a user-defined constructor.
			if e.Type != t.Element || e.Literal == 0 {
				plan.Build = ArrayStores
				break
			}
			if plan.Build == ArrayLiteralBytes && (e.Literal != LiteralString || e.Constructor.Valid()) {
				plan.Build = ArrayStores
				break
			}
			if plan.Build == ArrayBulkScalar {
				ctor, ok := p.Functions.Find(e.Constructor)
				if !ok || ctor.Storage != elem.Representation {
					plan.Build = ArrayStores
					break
				}
			}
		}
	}
	plan.DropPrefix = !plain && plan.Build != ArrayEmpty && plan.Build != ArrayReserve && (plan.Count != 0 || plan.EvaluateCapacity)
	return plan, true
}

// ValidFor re-derives the plan against the source rather than trusting a
// detached plan's element identity, copy mode, or cleanup policy.
func (a ArrayStoragePlan) ValidFor(p IndexedProgram) bool {
	if a.Local {
		plans, ok := p.PlanArrayLocals(a.Owner)
		return ok && slices.Contains(plans, a)
	}
	want, ok := p.PlanArrayReturn(a.Owner)
	return ok && a == want
}

// ArrayBuildBounds counts logical slots, not allocated bytes. Evaluations
// counts runtime element expressions, excluding the capacity expression.
type ArrayBuildBounds struct {
	capacity, slots, evaluations uint64
	bound                        bool
	dropPrefix                   bool
}

func (b ArrayBuildBounds) Capacity() uint64    { return b.capacity }
func (b ArrayBuildBounds) Slots() uint64       { return b.slots }
func (b ArrayBuildBounds) Evaluations() uint64 { return b.evaluations }

// Bind takes the once-evaluated request (zero if absent). The target limit
// only clamps dynamic requests, never a fixed shape or a literal's length.
func (a ArrayStoragePlan) Bind(p IndexedProgram, request int64, limit uint64) (ArrayBuildBounds, bool) {
	if !a.ValidFor(p) || !a.EvaluateCapacity && request != 0 {
		return ArrayBuildBounds{}, false
	}
	b := ArrayBuildBounds{bound: true, capacity: a.Count, slots: a.Count, dropPrefix: a.DropPrefix}
	if a.EvaluateCapacity {
		b.capacity = min(uint64(max(request, 0)), limit)
		if a.Build == ArrayGenerate {
			b.slots = b.capacity
		}
	}
	switch a.Build {
	case ArrayRepeat:
		b.evaluations = 1
	case ArrayStores, ArrayGenerate:
		b.evaluations = b.slots
	}
	return b, true
}

// ArrayBuildExit transfers a complete destination or abandons it. Drop
// counts only fully initialized elements, not the failing slot or spare space.
type ArrayBuildExit struct {
	Publish, Discard bool
	Drop             uint64
}

func (b ArrayBuildBounds) Exit(completed uint64, success bool) (ArrayBuildExit, bool) {
	if !b.bound || completed > b.slots || success && completed != b.slots {
		return ArrayBuildExit{}, false
	}
	e := ArrayBuildExit{Publish: success, Discard: !success}
	if !success && b.dropPrefix {
		e.Drop = completed
	}
	return e, true
}
