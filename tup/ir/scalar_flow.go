package ir

import "github.com/rowland/tuppence/tup/ast"

// A guard tests Value once. Return belongs to this specialization, never
// the enclosing caller. Its branch-local it refers to the tested value.
type ScalarStatement struct {
	Mutable       bool
	Name          string
	Site          Origin
	Value, Return []ArrayStep
}

func scalarStatements(stmts []ast.Statement) bool {
	for _, stmt := range stmts {
		if bind, _ := singleAssignment(stmt); bind != nil && !bind.Mut {
			continue
		}
		path, ret := arrayGuardReturn(stmt)
		if ret == nil || len(path) != 1 || len(path[0].Blocks[0].Body.Statements) != 0 {
			return false
		}
	}
	return true
}

func (g scalarChecker) taken(t TypeID) (scalarChecker, bool) {
	plan, ok := g.p.PlanTruthTest(t)
	if !ok || plan.Mode == TruthRuntime {
		return g, false
	}
	g.branch = t
	return g, true
}

func (g scalarChecker) result(expr ast.Expression, target TypeID, at Origin, out *[]ArrayStep) bool {
	if expr == nil {
		return false
	}
	if _, _, lit := arrayScalar(expr); lit {
		value, ok := g.element(expr, target, at)
		if !ok || value.Type != target {
			return false
		}
		*out = []ArrayStep{{Type: value.Type, Literal: &value}}
		return true
	}
	return g.compile(expr, at, out) == target
}

func (g scalarChecker) validFlow(e *ScalarSpecialization, result TypeID, before uint32) bool {
	g.locals = map[string]scalarSlot{}
	if !g.restoreCaptures(e, before) {
		return false
	}
	end := e.Site.Primary.Start
	for _, item := range e.Flow {
		if item.Mutable || !item.Site.Valid() || !e.Site.Primary.contains(item.Site.Primary) || item.Site.Primary.Start < end {
			return false
		}
		end = item.Site.Primary.End
		if item.Name != "" {
			if len(item.Return) != 0 || !g.bindLocal(item, g.validate(item.Value, e.Site)) {
				return false
			}
			continue
		}
		branch, ok := g.taken(g.validate(item.Value, item.Site))
		if !ok || branch.validate(item.Return, item.Site) != result {
			return false
		}
	}
	return g.validate(e.Body, e.Site) == result
}
