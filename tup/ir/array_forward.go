package ir

import (
	"slices"

	"github.com/rowland/tuppence/tup/ast"
)

// A later inferred producer has no result type yet when its first consumer
// is walked. Probe pending bodies without publishing calls, diagnostics,
// constructors or locals. The ordinary walk still owns all such evidence.
func (p *IndexedProgram) inferForwardArrayResults(bodies []parsedCallBody) {
	var work []parsedCallBody
	// A literal/local tail may already be typed by the declaration pass. Hide
	// it from consumers until every guarded alternative has been considered.
	tails := map[int]TypeID{}
	for _, b := range bodies {
		fn := &p.Functions[b.index]
		if fn.Generic {
			continue
		}
		if tail, guarded := p.inferredGuardTail(*fn, b); guarded {
			tails[b.index] = tail
			fn.Result = 0
			fn.ResultPending = true
		}
		if fn.ResultPending {
			work = append(work, b)
		}
	}
	for len(work) > 0 {
		remaining := work[:0]
		learned := false
		for _, b := range work {
			tail, guarded := tails[b.index]
			trial := p.arrayProbe()
			trial.Functions = slices.Clone(p.Functions)
			trial.Functions[b.index].ArrayTransfers = slices.Clip(trial.Functions[b.index].ArrayTransfers)
			trial.Types = slices.Clip(p.Types)
			trial.Diagnostics = nil
			trial.Intrinsics = slices.Clip(p.Intrinsics)
			trial.Calls = slices.Clip(p.Calls)
			if tail.Valid() {
				trial.Functions[b.index].Result = tail
				trial.Functions[b.index].ResultPending = false
			}
			trial.collectBodyCalls(b, nil, nil, nil, nil, nil)
			fn := trial.Functions[b.index]
			hasTail := fn.ArrayReturn != nil || fn.ReturnedArray != 0 || fn.BodyArray != nil || fn.ArrayTailParameter != ""
			if fn.ResultPending || len(trial.Diagnostics) != 0 || !hasTail {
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
			if guarded && !tail.Valid() {
				// The first probe established a call-produced tail. Probe again with
				// its concrete type, without making it visible as the whole result.
				tails[b.index] = fn.Result
				remaining = append(remaining, b)
				learned = true
				continue
			}
			p.Functions[b.index].ArrayTail = fn.ArrayTail
			p.Functions[b.index].Result = fn.Result
			p.Functions[b.index].ResultPending = false
		}
		if !learned && len(remaining) == len(work) {
			break
		}
		work = remaining
	}
	// Preserve the normal exit for diagnostics when a guard itself failed.
	for i, tail := range tails {
		if tail.Valid() && p.Functions[i].ResultPending {
			p.Functions[i].Result = tail
			p.Functions[i].ResultPending = false
		}
	}
}
func (p IndexedProgram) inferredGuardTail(fn Function, b parsedCallBody) (TypeID, bool) {
	if !b.declaration.Type.InferredReturn {
		return 0, false
	}
	for _, stmt := range b.declaration.Body.Body.Statements {
		if _, ret := arrayGuardReturn(stmt); ret == nil {
			continue
		}
		if !fn.ResultPending {
			t, ok := p.Types.Find(fn.Result)
			return fn.Result, ok && t.Kind == TypeArray
		}
		tail := b.declaration.Body.Body.Expression
		if ret, ok := tail.(*ast.ReturnExpression); ok {
			tail = ret.Expression
		}
		name := parsedBareName(tail)
		if i := namedParameterIndex(fn.Parameters, name); name != "" && i >= 0 {
			t, ok := p.Types.Find(fn.Parameters[i].Type)
			return t.ID, ok && t.Kind == TypeArray
		}
		return 0, true // A call or local may need another pass.
	}
	return 0, false
}
