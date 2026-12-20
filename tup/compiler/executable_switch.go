package compiler

import "github.com/rowland/tuppence/tup/ir"

// Match alternatives in source order. All successful alternatives of one
// case enter the same body. A miss skips that body, including nested joins.
func (l *executableLowerer) selection(b *executableBlock, blocks *[]ir.SSABlock, sw *ir.CheckedSwitch) (ir.SSAValueID, error) {
	if sw.Else == nil || sw.Result != b.integer {
		return 0, unsupportedAt(b.source, sw.Origin, "expected an exhaustive Int switch")
	}
	subject, err := l.region(b, blocks, sw.Subject)
	if err != nil {
		return 0, err
	}
	eq, ok := l.p.Functions.Find(sw.Equal)
	if !ok || eq.Generic || eq.Effect != ir.EffectPure || len(eq.Parameters) != 2 || !b.integerParameters(eq) || !eq.Result.Valid() || l.program.Bool.Valid() && l.program.Bool != eq.Result {
		return 0, unsupportedAt(b.source, sw.Origin, "incompatible switch comparison")
	}
	l.program.Bool = eq.Result
	if err := l.ensureCallee(b, eq, sw.Origin); err != nil {
		return 0, err
	}
	if err := l.ensureTruth(b, sw.Truth, sw.Origin); err != nil {
		return 0, err
	}
	join := valueJoin{owner: b.Origin, at: sw.Origin, typ: sw.Result}
	arm := func(r ir.CheckedRegion) error {
		id, err := l.region(b, blocks, r)
		if err != nil {
			return err
		}
		join.yield(b, id, r.Origin)
		return nil
	}
	for _, item := range sw.Cases {
		var hits []*ir.SSAEdge
		var miss *ir.SSAEdge
		for _, key := range item.Keys {
			if miss != nil {
				b.advance(blocks, sw.Origin)
				miss.Target = b.ID
			}
			value, err := l.region(b, blocks, key)
			if err != nil {
				return 0, err
			}
			cmp := b.value(eq.Result, key.Origin)
			b.Instructions = append(b.Instructions, ir.SSAInstruction{Op: ir.SSACall, Callee: eq.ID, Args: []ir.SSAValueID{subject, value}, Result: cmp, Origin: key.Origin})
			b.branch(sw.Truth, eq.Result, cmp.ID, key.Origin, sw.Origin, ir.SSAEdge{Origin: item.Body.Origin}, ir.SSAEdge{Origin: sw.Origin})
			hits = append(hits, &b.Branch.True)
			miss = &b.Branch.False
		}
		if miss == nil {
			return 0, unsupportedAt(b.source, sw.Origin, "missing switch pattern")
		}
		b.advance(blocks, item.Body.Origin)
		for _, hit := range hits {
			hit.Target = b.ID
		}
		if err := arm(item.Body); err != nil {
			return 0, err
		}
		b.advance(blocks, sw.Origin)
		miss.Target = b.ID
	}
	if err := arm(*sw.Else); err != nil {
		return 0, err
	}
	return join.close(b, blocks), nil
}
