package ir

import (
	"slices"
	"strings"
)

type resultEdge struct {
	target   Type
	marker   int
	exits    []terminalExit
	admitted []TypeID
}

func (e resultEdge) producer() TypeID { return e.exits[0].typ }

// Group mutually dependent terminal exits. The queue waits on only the
// first operand; all independently reachable returns matter for recursion.
// Tarjan's stack excludes incoming relays and already completed groups.
func resultComponents(bodies []parsedCallBody, functions FunctionTable, links map[TypeID]resultEdge) [][]TypeID {
	var groups [][]TypeID
	var stack []TypeID
	rank := make(map[TypeID]int, len(links))
	low := make(map[TypeID]int, len(links))
	active := make(map[TypeID]bool, len(links))
	var visit func(TypeID)
	visit = func(id TypeID) {
		rank[id] = len(rank) + 1
		low[id] = rank[id]
		active[id] = true
		stack = append(stack, id)
		recursive := false
		for _, exit := range links[id].exits {
			next := exit.typ
			if _, ok := links[next]; !ok {
				continue
			}
			recursive = recursive || next == id
			if rank[next] == 0 {
				visit(next)
				low[id] = min(low[id], low[next])
			} else if active[next] {
				low[id] = min(low[id], rank[next])
			}
		}
		if low[id] != rank[id] {
			return
		}
		start := len(stack) - 1
		for stack[start] != id {
			start--
		}
		group := stack[start:]
		for _, v := range group {
			delete(active, v)
		}
		if recursive || len(group) > 1 {
			groups = append(groups, slices.Clone(group))
		}
		stack = stack[:start]
	}
	for _, b := range bodies {
		id := functions[b.index].Result
		if _, ok := links[id]; ok && rank[id] == 0 {
			visit(id)
		}
	}
	return groups
}

func (p IndexedProgram) resultCycles(published IndexedProgram, bodies []parsedCallBody, links map[TypeID]resultEdge) ([]Type, map[TypeID][]Diagnostic) {
	if len(links) == 0 {
		return nil, nil
	}
	order := make(map[TypeID]int, len(links))
	for i, b := range bodies {
		order[p.Functions[b.index].Result] = i
	}
	var results []Type
	reports := make(map[TypeID][]Diagnostic)
	for _, cycle := range resultComponents(bodies, p.Functions, links) {
		if group := p.solveReturns(published, cycle, links, reports); len(group) > 0 {
			results = append(results, group...)
			continue
		}
		// Only a pure forwarding ring proves an indeterminate signature.
		if slices.ContainsFunc(cycle, func(v TypeID) bool {
			e := links[v]
			return len(e.admitted) > 0 || len(e.exits) != 1 || len(e.exits[0].rest) != 0
		}) {
			continue
		}
		first := cycle[0]
		for _, v := range cycle {
			if order[v] < order[first] {
				first = v
			}
		}
		var names []string
		for v := first; ; v = links[v].producer() {
			fn := p.Functions[bodies[order[v]].index]
			decl, _ := p.findDeclaration(fn.Declaration)
			names = append(names, decl.Name)
			if links[v].producer() == first {
				break
			}
		}
		chain := strings.Join(append(names, names[0]), " -> ")
		reports[first] = []Diagnostic{{Severity: SeverityError, Code: "RESULT_INFERENCE_CYCLE", Origin: Origin{Primary: links[first].exits[0].at.Primary}, Message: "cannot infer errors from recursive returns (" + chain + "); write an explicit result type on " + names[0]}}
	}
	return results, reports
}

// Only established exits seed a result. An absent result is not a
// singleton and cannot make a fallback reachable. Grow private alternatives
// monotonically; never feed provisional types to lookup or specialization.
func (p IndexedProgram) solveReturns(published IndexedProgram, cycle []TypeID, links map[TypeID]resultEdge, reports map[TypeID][]Diagnostic) []Type {
	known := make(map[TypeID]Type, len(cycle))
	for _, id := range cycle {
		known[id] = Type{}
	}
	failed := false
	for changed := true; changed; {
		changed = false
		// Reverse order follows the direction of error propagation.
		for i := len(cycle) - 1; i >= 0; i-- {
			id := cycle[i]
			e := links[id]
			// Keep independent seeds growing even after rejection. Only the
			// final pass owns the diagnostics for each written exit.
			values, diagnostics, ok := p.recursiveExits(e, known)
			reports[id] = diagnostics
			failed = failed || !ok
			if len(values) == 0 {
				continue
			}
			result := p.closedErrorResult(e.target, e.marker, values...)
			if !published.publishableResult(result) {
				return nil
			}
			// Only additions are possible: the written alternatives are fixed,
			// and new members can enable, but never disable, a fallback.
			if len(result.Elements) > len(known[id].Elements) {
				known[id] = result
				changed = true
			}
		}
	}
	if failed {
		return nil
	}
	group := make([]Type, 0, len(cycle))
	for _, id := range cycle {
		if !known[id].Valid() {
			return nil
		}
		group = append(group, known[id])
	}
	return group
}

// Check a bound operand once per known alternative, not once per source
// invocation. A fallback is reached if any tested alternative permits it.
func (p IndexedProgram) recursiveExits(e resultEdge, known map[TypeID]Type) ([]TypeID, []Diagnostic, bool) {
	values := slices.Clone(e.admitted)
	var diagnostics []Diagnostic
	valid := true
exits:
	for _, exit := range e.exits {
		private := false
		for {
			members := []TypeID{exit.typ}
			if draft, ok := known[exit.typ]; ok {
				private = true
				members = draft.Elements
			}
			more := false
			for _, member := range members {
				operand := exit
				operand.typ = member
				got, next, d := p.checkExitOperand(e.target.ID, operand, nil)
				if d != nil || (!next && len(got) == 0) {
					// Ordinary checking stops at the first open operand. Only
					// report failures that needed it or its reachable fallback.
					if private && d != nil {
						diagnostics = append(diagnostics, *d)
					}
					valid = false
					continue exits
				}
				values = append(values, got...)
				more = more || next
			}
			if !more {
				break
			}
			exit = exit.next()
		}
	}
	return values, diagnostics, valid
}
