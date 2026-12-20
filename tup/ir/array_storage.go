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
	Guard, Block     Span // Enclosing exit and exact taken stage; zero outside guards.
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
// to the original site; they never add an evaluation. Guarded bodies
// require path-specific scheduling; see PlanArrayGuard for branch locals.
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

// PlanArrayGuard lists only local constructions reached in one guard.
// entered counts successive taken blocks, not boolean operands within a
// condition. An outer initializer runs even if the next condition fails.
// The caller visits sibling guards separately, stopping at a taken return.
// Return expressions, call results and aliases are not new local builds.
func (p IndexedProgram) PlanArrayGuard(owner FunctionID, guard Span, entered int) ([]ArrayStoragePlan, bool) {
	fn, ok := p.Functions.Find(owner)
	if !ok || entered < 0 {
		return nil, false
	}
	d, ok := p.Declarations.Find(fn.Declaration)
	if !ok || !p.validArrayLocals(fn, d.Scope) || !p.validArrayGuards(fn, d.Scope) {
		return nil, false
	}
	for _, g := range fn.ArrayGuards {
		if g.Site != guard {
			continue
		}
		if entered > len(g.Blocks) {
			return nil, false
		}
		stages := g.producerStages()
		var plans []ArrayStoragePlan
		for i := range fn.ArrayLocals {
			l := &fn.ArrayLocals[i]
			site := l.site()
			if !guard.contains(site) || l.Producer.Valid() {
				continue
			}
			stage, found := stages[site]
			if !found {
				return nil, false
			}
			if stage >= entered {
				continue
			}
			plan, ok := p.planArrayInit(owner, l.Type, &l.Init, site, true)
			if !ok {
				return nil, false
			}
			plan.Guard, plan.Block = guard, g.Blocks[stage].Site
			plans = append(plans, plan)
		}
		return plans, true
	}
	return nil, false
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
	case a.Shift != nil:
		return ArrayStoragePlan{}, false // Not an empty initializer; execution is pending.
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
	if a.Guard != (Span{}) {
		fn, ok := p.Functions.Find(a.Owner)
		if !ok {
			return false
		}
		for _, g := range fn.ArrayGuards {
			if g.Site == a.Guard {
				if !a.Local {
					d, ok := p.Declarations.Find(fn.Declaration)
					if !ok || !p.validArrayGuards(fn, d.Scope) {
						return false
					}
					want, ok := p.guardReturnPlan(a.Owner, g)
					return ok && want == a
				}
				plans, ok := p.PlanArrayGuard(a.Owner, g.Site, len(g.Blocks))
				return ok && slices.Contains(plans, a)
			}
		}
		return false
	}
	if a.Local {
		fn, ok := p.Functions.Find(a.Owner)
		if !ok || fn.inGuard(a.Site) {
			return false
		}
		d, ok := p.Declarations.Find(fn.Declaration)
		if !ok || !p.validArrayLocals(fn, d.Scope) {
			return false
		}
		l := fn.arrayLocal(a.Site.Start)
		if l == nil || l.Producer.Valid() {
			return false
		}
		want, ok := p.planArrayInit(fn.ID, l.Type, &l.Init, l.site(), true)
		return ok && want == a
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
	if !a.ValidFor(p) {
		return ArrayBuildBounds{}, false
	}
	return a.bindCounts(request, limit)
}

// Nested plans are derived inside a validated root and cannot be bound
// independently by a caller.
func (a ArrayStoragePlan) bindCounts(request int64, limit uint64) (ArrayBuildBounds, bool) {
	if !a.EvaluateCapacity && request != 0 {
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

func (g ArrayGuard) producerStages() map[Span]int {
	// Use the defining RHS, not containment: nested sites are also
	// inside every enclosing block, and aliases name earlier sources.
	stages := make(map[Span]int)
	for j, block := range g.Blocks {
		for _, binding := range block.Bindings {
			if binding.RHS == binding.Source {
				stages[binding.RHS] = j
			}
		}
	}
	return stages
}
