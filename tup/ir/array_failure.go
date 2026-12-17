package ir

// ArrayFailurePlan describes abandonment before publication, with no
// escaping array. First drop the initialized prefix and discard the current
// destination, then end the listed local lifetimes in order. Release is not
// a backing-store free: distinct values may still share storage.
type ArrayFailurePlan struct {
	Owner   FunctionID
	Site    Span
	Partial ArrayBuildExit
	Release []Span
}

// PlanFailure takes the same once-evaluated capacity and target limit as
// Bind. Completed counts successful stores, excluding the interrupted slot.
func (a ArrayStoragePlan) PlanFailure(p IndexedProgram, request int64, limit, completed uint64) (ArrayFailurePlan, bool) {
	bounds, ok := a.Bind(p, request, limit)
	if !ok {
		return ArrayFailurePlan{}, false
	}
	partial, ok := bounds.Exit(completed, false)
	if !ok {
		return ArrayFailurePlan{}, false
	}
	release, ok := a.failureLocals(p)
	if !ok {
		return ArrayFailurePlan{}, false
	}
	return ArrayFailurePlan{Owner: a.Owner, Site: a.Site, Partial: partial, Release: release}, true
}

// The checked build site fixes the live prefix without requiring outcomes
// of tests that have not run. Earlier guards have already fallen through;
// only the current guard's enclosing blocks can contribute branch locals.
func (a ArrayStoragePlan) failureLocals(p IndexedProgram) ([]Span, bool) {
	fn, ok := p.Functions.Find(a.Owner)
	if !ok {
		return nil, false
	}
	d, ok := p.Declarations.Find(fn.Declaration)
	if !ok || !p.validArrayLocals(fn, d.Scope) || !p.validArrayGuards(fn, d.Scope) {
		return nil, false
	}
	var release []Span
	for i := len(fn.ArrayLocals) - 1; i >= 0; i-- {
		site := fn.ArrayLocals[i].site()
		// A normal tail can materialize a literal template defined before
		// later locals. Its evaluation still follows every top-level binding.
		if (a.Local || a.Guard.Valid()) && site.End > a.Site.Start {
			continue
		}
		if fn.inGuard(site) && !a.Guard.contains(site) {
			continue
		}
		release = append(release, site)
	}
	return release, true
}
