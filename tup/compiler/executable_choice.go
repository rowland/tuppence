package compiler

import "github.com/rowland/tuppence/tup/ir"

// A truth plan selects a declaration, not an implementation. Only a checked
// direct return of the Bool formal is executable here.
func (l *executableLowerer) ensureTruth(b *executableBlock, plan ir.TruthPlan, at ir.Span) error {
	boolean := l.program.Bool
	truth, _ := l.p.Functions.Find(plan.Predicate)
	body := truth.StraightLine
	node := l.declaration(truth)
	if node == nil || truth.Result != boolean || truth.Cast || len(truth.Parameters) != 1 ||
		truth.Parameters[0].Type != boolean || truth.Parameters[0].Default != 0 || truth.Parameters[0].Rest ||
		body == nil || body.Result != 1 || len(body.Operations) != 1 || body.Operations[0].Call != 0 ||
		len(body.Operations[0].Uses) != 1 || body.Operations[0].Uses[0].Parameter != 1 {
		return unsupportedAt(b.source, at, "expected a checked Bool identity predicate")
	}
	if !l.done[truth.ID] {
		return l.function(truth, node)
	}
	return nil
}

func (b *executableBlock) branch(plan ir.TruthPlan, boolean ir.TypeID, value ir.SSAValueID, at, origin ir.Span, yes, no ir.SSAEdge) {
	test := b.value(boolean, at)
	b.Instructions = append(b.Instructions, ir.SSAInstruction{Op: ir.SSACall, Callee: plan.Predicate, Args: []ir.SSAValueID{value}, Result: test, Origin: at})
	b.Branch = &ir.SSABranch{Condition: test.ID, Origin: origin, True: yes, False: no}
}

func (b *executableBlock) scalar(op ir.BodyOperation) (ir.SSAValueID, error) {
	if op.Integer != nil {
		return b.constant(*op.Integer, op.Origin)
	}
	if len(op.Uses) != 1 || op.Call.Valid() {
		return 0, unsupportedAt(b.source, op.Origin, "expected an integer literal or reference")
	}
	return b.reference(op.Uses[0]), nil
}

// Close the current block and both arms. Only their common Int result flows
// into the continuation; the formals and earlier definitions still dominate.
func (l *executableLowerer) joinChoice(b *executableBlock, blocks *[]ir.SSABlock, choice ir.BodyOperation) (ir.SSAValueID, error) {
	at, use, truth := choice.Origin, choice.Uses[0], choice.Choice.Truth
	yes, no := choice.Choice.True, choice.Choice.False
	if err := l.ensureTruth(b, truth, use.Origin); err != nil {
		return 0, err
	}
	origin := b.Origin
	join := b.ID + 3
	b.branch(truth, l.program.Bool, b.reference(use), use.Origin, at, ir.SSAEdge{Target: b.ID + 1, Origin: yes.Origin}, ir.SSAEdge{Target: b.ID + 2, Origin: no.Origin})
	*blocks = append(*blocks, b.SSABlock)
	for _, op := range []ir.BodyOperation{yes, no} {
		b.SSABlock = ir.SSABlock{ID: b.ID + 1, Origin: op.Origin}
		value, err := b.scalar(op)
		if err != nil {
			return 0, err
		}
		b.Jump = &ir.SSAEdge{Target: join, Args: []ir.SSAValueID{value}, Origin: op.Origin}
		*blocks = append(*blocks, b.SSABlock)
	}
	result := b.value(b.integer, at)
	b.SSABlock = ir.SSABlock{ID: join, Origin: origin, Parameters: []ir.SSAValue{result}}
	return result.ID, nil
}
