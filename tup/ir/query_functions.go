package ir

import (
	"iter"
	"slices"
)

// A route identifies a table position, not a selected overload. Keep outer
// routes until applicability has run, even when an inner bucket is nonempty.
type functionRoute struct{ position, distance int }

type functionNames struct {
	direct map[scopedFunctionName][]int
}

func (x *functionNames) buildFunctions(p IndexedProgram) {
	x.direct = make(map[scopedFunctionName][]int)
	for i, f := range p.Functions {
		d, ok := p.findDeclaration(f.Declaration)
		if !ok || d.OwnerType.Valid() {
			continue
		}
		k := scopedFunctionName{d.Scope, d.Name}
		x.direct[k] = append(x.direct[k], i)
	}
}

// visibleFunctions yields positions and lexical distances in table order.
func (p IndexedProgram) visibleFunctions(c CallExpr) iter.Seq2[int, int] {
	return func(yield func(int, int) bool) {
		if p.index == nil || c.Qualifier != "" || c.Constructed.Valid() || len(p.ImportAliases) != 0 {
			p.scanVisible(c, yield)
			return
		}
		if owner := p.callConstructorType(c); owner.Valid() {
			p.scanVisible(c, yield)
			return
		}
		for _, r := range p.lexicalRoutes(c) {
			if !yield(r.position, r.distance) {
				return
			}
		}
	}
}

func (p IndexedProgram) scanVisible(c CallExpr, yield func(int, int) bool) {
	scan := p.callScan(c)
	for i, fn := range p.Functions {
		d, ok := p.findDeclaration(fn.Declaration)
		if !ok || !scan.possible(d) {
			continue
		}
		if distance, visible := p.callVisibilityForOwner(c, d, scan.owner); visible && !yield(i, distance) {
			return
		}
	}
}

func (p IndexedProgram) lexicalRoutes(c CallExpr) []functionRoute {
	var routes []functionRoute
	current, ok := p.findScope(c.Scope)
	if !ok {
		current.ID = c.Scope
	} // partial snapshots allow a direct match
	module := current.Module
	visited := make(map[ScopeID]bool)
	for depth := 0; ; depth++ {
		if visited[current.ID] {
			break
		}
		visited[current.ID] = true
		if current.Module == module {
			for _, i := range p.index.direct[scopedFunctionName{current.ID, c.Name}] {
				routes = append(routes, functionRoute{i, depth})
			}
		}
		if !current.Parent.Valid() {
			break
		}
		if current.Function.Valid() && p.index.typeBlockers[parameterSpelling{current.Function, c.Name}] {
			if _, found := p.bodyScopeFunction(current); found {
				break
			}
		}
		current, ok = p.findScope(current.Parent)
		if !ok {
			break
		}
	}
	slices.SortFunc(routes, func(a, b functionRoute) int { return a.position - b.position })
	return routes
}
