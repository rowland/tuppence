package ir

import "slices"

// A later inferred producer has no result type yet when its first consumer
// is walked. Probe pending bodies without publishing calls, diagnostics,
// constructors or locals. The ordinary walk still owns all such evidence.
func (p *IndexedProgram) inferForwardArrayResults(bodies []parsedCallBody) {
	var work []parsedCallBody
	for _, b := range bodies {
		if fn := p.Functions[b.index]; fn.ResultPending && !fn.Generic {
			work = append(work, b)
		}
	}
	for len(work) > 0 {
		remaining := work[:0]
		for _, b := range work {
			trial := p.arrayProbe()
			trial.Functions = slices.Clone(p.Functions)
			trial.Functions[b.index].ArrayTransfers = slices.Clip(trial.Functions[b.index].ArrayTransfers)
			trial.Types = slices.Clip(p.Types)
			trial.Diagnostics = nil
			trial.Intrinsics = slices.Clip(p.Intrinsics)
			trial.Calls = slices.Clip(p.Calls)
			trial.collectBodyCalls(b, nil)
			fn := trial.Functions[b.index]
			if fn.ResultPending || len(trial.Diagnostics) != 0 || fn.ArrayReturn == nil && fn.ReturnedArray == 0 {
				remaining = append(remaining, b)
				continue
			}
			// Newly inferred arrays may depend on anonymous element types. Import
			// only the structural dependency closure, never unrelated trial types.
			extra := trial.Types[len(p.Types):]
			needed := map[TypeID]bool{fn.Result: true}
			for i := len(extra) - 1; i >= 0; i-- {
				t := extra[i]
				if !needed[t.ID] {
					continue
				}
				needed[t.Element] = true
				for _, id := range t.Elements {
					needed[id] = true
				}
			}
			for _, t := range extra {
				if needed[t.ID] {
					p.Types = append(p.Types, t)
				}
			}
			p.Functions[b.index].Result = fn.Result
			p.Functions[b.index].ResultPending = false
		}
		if len(remaining) == len(work) {
			return
		}
		work = remaining
	}
}
