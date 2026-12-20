package compiler

import "github.com/rowland/tuppence/tup/ir"

func (l *executableLowerer) conditional(fn ir.Function, b *executableBlock) error {
	var blocks []ir.SSABlock
	for c := fn.Conditional; c != nil; c = c.Next {
		if err := l.conditionalStep(b, c, &blocks); err != nil {
			return err
		}
	}
	l.finish(fn, b.source, blocks)
	return nil
}

// Each false edge reaches the next guard's bindings or the final fallthrough.
// Keep the value counter and dominating bindings when switching blocks.
func (l *executableLowerer) conditionalStep(b *executableBlock, c *ir.CheckedConditional, blocks *[]ir.SSABlock) error {
	at, boolean := c.Condition.Origin, c.Condition.Result
	if l.program.Bool != 0 && l.program.Bool != boolean {
		return unsupportedAt(b.source, at, "incompatible comparison result types")
	}
	l.program.Bool = boolean
	if len(c.Prefix) != 0 {
		if err := l.operations(b, c.Prefix, nil); err != nil {
			return err
		}
	}
	comparison, err := l.call(b, c.Condition)
	if err != nil {
		return err
	}

	if err := l.ensureTruth(b, c.Truth, at); err != nil {
		return err
	}
	first := b.ID + 1
	if c.Right != nil {
		first++
	}
	yes := ir.SSAEdge{Target: first, Origin: c.True.Origin}
	no := ir.SSAEdge{Target: first + 1, Origin: c.False.Origin}
	if c.GuardReturn.Valid() {
		// The false edge leaves the guard, not a source-level else arm.
		yes.Origin, no.Origin = c.GuardReturn, c.Origin
	}
	b.branch(c.Truth, boolean, comparison, at, c.Origin, yes, no)
	var rhs executableBlock
	if op := c.Right; op != nil {
		rhs = executableBlock{
			SSABlock: ir.SSABlock{ID: b.ID + 1, Origin: c.Origin},
			source:   b.source, integer: b.integer, next: b.next,
			formals: b.formals, definitions: b.definitions,
		}
		edge := ir.SSAEdge{Target: rhs.ID, Origin: op.Origin}
		if c.Logical == "||" {
			b.Branch.False = edge
		} else {
			b.Branch.True = edge
		}
		comparison, err := l.call(&rhs, *op)
		if err != nil {
			return err
		}
		rhs.branch(c.Truth, boolean, comparison, op.Origin, c.Origin, yes, no)
		b.next = rhs.next
	}
	*blocks = append(*blocks, b.SSABlock)
	if c.Right != nil {
		*blocks = append(*blocks, rhs.SSABlock)
	}
	// Allocate literals only in the selected return blocks.
	for i, op := range []ir.BodyOperation{c.True, c.False} {
		if i == 1 && c.Next != nil {
			origin := c.Next.Origin
			if len(c.Next.Prefix) != 0 {
				origin.Start = c.Next.Prefix[0].Definition.Start
			}
			b.SSABlock = ir.SSABlock{ID: no.Target, Origin: origin}
			return nil
		}
		arm := executableBlock{SSABlock: ir.SSABlock{ID: first + ir.SSABlockID(i), Origin: op.Origin}, source: b.source, integer: b.integer, next: b.next}
		arm.formals, arm.definitions = b.formals, b.definitions
		var result ir.SSAValueID
		if op.Call.Valid() {
			result, err = l.call(&arm, op)
		} else {
			result, err = arm.scalar(op)
		}
		if err != nil {
			return err
		}
		b.next = arm.next
		if i == 0 && c.GuardReturn.Valid() {
			arm.Origin = c.GuardReturn
		}
		arm.Return = ir.SSAReturn{Value: result, Origin: arm.Origin}
		*blocks = append(*blocks, arm.SSABlock)
	}
	return nil
}
