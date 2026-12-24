package compiler

import "github.com/rowland/tuppence/tup/ir"

// The checked chain is homogeneous. Preserve the prefix's one-based
// definitions across blocks, but evaluate each operand only on its path.
func (l *executableLowerer) fallback(fn ir.Function, b *executableBlock, tests []ir.TruthPlan) error {
	ops := fn.StraightLine.Operations
	first := len(ops) - len(tests) - 1
	if fn.ID == l.program.Entry || fn.Generic || fn.Result != b.integer || !b.integer.Valid() || first < 0 || len(tests) == 0 {
		return unsupportedAt(b.source, b.Origin, "expected a checked Int fallback helper")
	}
	var blocks []ir.SSABlock
	switch tests[0].Mode {
	case ir.TruthTrue:
		// Even a statically true operand must run for its effects.
		ops = ops[:first+1]
	case ir.TruthFalse:
		// The ordinary straight-line schedule already returns the last value.
	case ir.TruthPredicate:
		if err := l.fallbackPredicate(b, tests[0], ops[first].Origin); err != nil {
			return err
		}
		if err := l.operations(b, ops[:first], &blocks); err != nil {
			return err
		}
		ops = ops[first:]
		chain := ops[0].Origin
		chain.End = ops[len(ops)-1].Origin.End
		for _, plan := range tests {
			if err := l.operations(b, ops[:1], &blocks); err != nil {
				return err
			}
			at := ops[0].Origin
			value := b.definitions[len(b.definitions)-1]
			ops = ops[1:]
			yes := ir.SSAEdge{Target: b.ID + 1, Origin: at}
			no := ir.SSAEdge{Target: b.ID + 2, Origin: ops[0].Origin}
			b.branch(plan, l.program.Bool, value, at, chain, yes, no)
			b.advance(&blocks, at)
			b.Return = ir.SSAReturn{Value: value, Origin: at}
			b.advance(&blocks, chain)
		}
	default:
		return unsupportedAt(b.source, ops[first].Origin, "unsupported fallback truth test")
	}
	if err := l.operations(b, ops, &blocks); err != nil {
		return err
	}
	b.Return = ir.SSAReturn{Value: b.definitions[len(b.definitions)-1], Origin: ops[len(ops)-1].Origin}
	l.finish(fn, b.source, append(blocks, b.SSABlock))
	return nil
}

// Establish Bool before the predicate's ordinary comparison call is lowered.
// This is not the Bool identity required by comparison-based conditionals.
func (l *executableLowerer) fallbackPredicate(b *executableBlock, plan ir.TruthPlan, at ir.Span) error {
	fn, ok := l.p.Functions.Find(plan.Predicate)
	body := fn.StraightLine
	if !ok || fn.Generic || fn.Cast || fn.Effect != ir.EffectPure || l.active[fn.ID] ||
		len(fn.Parameters) != 1 || fn.Parameters[0].Type != b.integer || fn.Parameters[0].Rest || fn.Parameters[0].Default != 0 ||
		l.p.IntrinsicStorage(fn.Result) != ir.StorageBOOL || l.program.Bool.Valid() && l.program.Bool != fn.Result ||
		body == nil || body.Unsupported.Valid() || body.FallbackTests() != nil || body.Result <= 0 ||
		body.Result != len(body.Operations) || !body.Operations[body.Result-1].Call.Valid() {
		return unsupportedAt(b.source, at, "expected a checked Int truth predicate")
	}
	if l.done[fn.ID] {
		return nil
	}
	node := l.declaration(fn)
	if node == nil || node.Type == nil || node.Type.InferredReturn {
		return unsupportedAt(b.source, at, "expected a checked Int truth predicate")
	}
	l.program.Bool = fn.Result
	return l.function(fn, node)
}
