package ir

import (
	"cmp"
	"slices"

	"github.com/rowland/tuppence/tup/ast"
)

type scalarSlot struct {
	start uint32
	typ   TypeID
	input bool // Direct alias of the complete single input.
}

func bindingSite(a *ast.Assignment, files SourceFileTable) Origin {
	return parsedFunctionOriginNode(a.Left.(*ast.OrdinalAssignmentLHS).Identifiers[0], files)
}

func (g scalarChecker) bindLocal(item ScalarStatement, t TypeID) bool {
	if item.Name == "" || item.Name == "_" || item.Name == "it" || !item.Site.Valid() || !t.Valid() {
		return false
	}
	if slot, ok := g.locals[item.Name]; ok && slot.start >= g.fn.Origin.Primary.Start {
		return false
	}
	alias := false
	if len(item.Value) == 1 && item.Value[0].InputMember == 0 && len(g.inputs) == 1 {
		name := item.Value[0].Parameter
		alias = name == "it" || g.inputAlias(name)
	}
	g.locals[item.Name] = scalarSlot{item.Site.Primary.Start, t, alias}
	return true
}

func (g scalarChecker) outerChecker(e *ScalarSpecialization) scalarChecker {
	owner, _ := g.p.Functions.Find(e.Owner)
	// Use scalar provider checks, but don't expose the block's inputs or it.
	return scalarChecker{
		arrayBuilder: arrayBuilder{p: g.p, scope: g.scope, owner: owner, cache: g.cache},
		fn:           owner, inputs: []FunctionParameter{}, locals: map[string]scalarSlot{},
	}
}

// Resolve only referenced bindings, at the closure's formation point.
// Each initializer sees the preceding prefix, not the caller's block formals.
func (g scalarChecker) captureSource(e *ScalarSpecialization, prefix []ast.Statement, before uint32) func(string) (scalarSlot, bool) {
	outer := g.outerChecker(e)
	// The same name can have several versions. Memoize by defining site,
	// not by the spelling used at the point of capture.
	byName := map[string][]*ast.Assignment{}
	for _, stmt := range prefix {
		if a, n := singleAssignment(stmt); a != nil {
			byName[n] = append(byName[n], a)
		}
	}
	known := map[uint32]scalarSlot{}
	var resolve func(string, uint32) (scalarSlot, bool)
	resolve = func(name string, limit uint32) (scalarSlot, bool) {
		var source *ast.Assignment
		var item ScalarStatement
		for _, a := range byName[name] {
			site := bindingSite(a, g.p.SourceFiles)
			if !site.Valid() {
				return scalarSlot{}, true
			}
			if site.Primary.Start >= limit {
				break
			}
			// Rejected writes do not create capture versions.
			if source != nil && !canReassign(item.Mutable, a) {
				continue
			}
			source = a
			item = ScalarStatement{Name: name, Site: site, Mutable: a.Mut || item.Mutable}
		}
		if source == nil {
			return scalarSlot{}, false
		}
		start := item.Site.Primary.Start
		if slot, ok := known[start]; ok {
			return slot, true
		}
		c := outer
		c.capture = func(n string) (scalarSlot, bool) { return resolve(n, start) }
		previous, hasPrevious := c.capture(name)
		typ := c.compile(source.Right, outer.fn.Origin, &item.Value)
		if !typ.Valid() || hasPrevious && previous.typ != typ {
			// A failed definition still shadows outer names. Cache it too:
			// rebindings and both operands can revisit the same prefix.
			known[start] = scalarSlot{}
			return scalarSlot{}, true
		}
		known[start] = scalarSlot{start: start, typ: typ}
		e.Captures = append(e.Captures, item)
		return known[start], true
	}
	return func(name string) (scalarSlot, bool) {
		if g.formal(name) {
			return scalarSlot{}, false
		}
		return resolve(name, before)
	}
}

func (e *ScalarSpecialization) orderCaptures() {
	slices.SortFunc(e.Captures, func(a, b ScalarStatement) int { return cmp.Compare(a.Site.Primary.Start, b.Site.Primary.Start) })
	for _, item := range e.Captures {
		e.CaptureSites = append(e.CaptureSites, item.Site.Primary)
	}
}

func (g scalarChecker) formal(name string) bool {
	if namedParameterIndex(g.inputs, name) >= 0 {
		return true
	}
	return slices.Contains(g.fields, name)
}

func (g scalarChecker) restoreCaptures(e *ScalarSpecialization, before uint32) bool {
	if len(e.Captures) != len(e.CaptureSites) {
		return false
	}
	if len(e.Captures) == 0 {
		return true
	}
	if e.Definition.Valid() {
		return false
	}
	outer := g.outerChecker(e)
	end := outer.fn.Origin.Primary.Start
	mutable := map[string]bool{}
	for i, item := range e.Captures {
		site := item.Site.Primary
		if site != e.CaptureSites[i] {
			return false
		}
		if len(item.Return) != 0 || !outer.fn.Origin.Primary.contains(site) || site.Start < end || site.End > before || item.Name == "" || item.Name == "_" || item.Name == "it" {
			return false
		}
		typ := outer.validate(item.Value, outer.fn.Origin)
		if !typ.Valid() {
			return false
		}
		if prev, seen := outer.locals[item.Name]; seen && (!mutable[item.Name] || !item.Mutable || prev.typ != typ) {
			return false
		}
		outer.locals[item.Name] = scalarSlot{start: site.Start, typ: typ}
		mutable[item.Name] = item.Mutable
		end = site.End
		if !g.formal(item.Name) {
			g.locals[item.Name] = outer.locals[item.Name]
		}
	}
	return true
}
