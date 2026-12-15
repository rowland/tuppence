package ir

import "slices"

// Each row is one viable overload at the best visibility distance. Retain
// argument correlations: (Pair,List) and (List,Pair) do not permit (List,List).
// Never retain trial constructors or type constraints on reusable templates.
type arrayChoices struct {
	site  Span
	rows  []arrayShapes
	cause int // Latest use contributing to the retained alternatives.
}

func (c *arrayChoices) add(call CallExpr) {
	row := arrayShapes{}
	for _, arg := range call.Arguments {
		if a := arg.Array; a != nil && a.Local != 0 {
			row[a.Local] = arg.Type
		}
	}
	c.rows = append(c.rows, row)
}

func (p IndexedProgram) compatibleRows(a, b arrayShapes) bool {
	for key, x := range a {
		if y, shared := b[key]; shared && !p.sameArrayShape(x, y) {
			return false
		}
	}
	return true
}

// Group only calls that share a binding. An inconsistent group must not
// suppress diagnostics or prevent inference in an independent group.
func (p IndexedProgram) intersectArrayUses(uses []arrayChoices, ctx arrayContexts) {
	byKey := map[uint32][]int{}
	for i, u := range uses {
		uses[i].cause = i
		for key := range u.rows[0] {
			byKey[key] = append(byKey[key], i)
		}
	}
	seen := make([]bool, len(uses))
	for i := range uses {
		if seen[i] {
			continue
		}
		group := []int{i}
		seen[i] = true
		for j := 0; j < len(group); j++ {
			for key := range uses[group[j]].rows[0] {
				for _, other := range byKey[key] {
					if !seen[other] {
						seen[other] = true
						group = append(group, other)
					}
				}
				delete(byKey, key)
			}
		}
		if len(group) < 2 {
			continue
		}
		slices.Sort(group)
		if conflict := p.narrowArrayRows(uses, group); conflict >= 0 {
			for _, index := range group {
				ctx.conflicts[uses[index].site] = index == conflict
			}
			continue
		}
		for _, index := range group {
			rows := uses[index].rows
			for key, id := range rows[0] {
				if !slices.ContainsFunc(rows[1:], func(row arrayShapes) bool { return !p.sameArrayShape(id, row[key]) }) {
					ctx.shapes[key] = id
				}
			}
		}
	}
}

// Discard candidates lacking a compatible row at another use. Every repeat
// removes a row. Stop at a fixed point; never guess among remaining shapes.
func (p IndexedProgram) narrowArrayRows(uses []arrayChoices, group []int) int {
	for {
		changed := false
		for _, i := range group {
			u := &uses[i]
			for _, j := range group {
				if i == j {
					continue
				}
				before := len(u.rows)
				u.rows = slices.DeleteFunc(u.rows, func(row arrayShapes) bool {
					return !slices.ContainsFunc(uses[j].rows, func(other arrayShapes) bool { return p.compatibleRows(row, other) })
				})
				if len(u.rows) < before {
					changed = true
					u.cause = max(u.cause, uses[j].cause)
					if len(u.rows) == 0 {
						return u.cause
					}
				}
			}
		}
		if !changed {
			return -1
		}
	}
}
