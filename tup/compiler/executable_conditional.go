package compiler

import "github.com/rowland/tuppence/tup/ir"

func (l *executableLowerer) conditional(fn ir.Function, b *executableBlock) error {
	var blocks []ir.SSABlock
	for c := fn.Conditional; c != nil; c = c.Next {
		if err := l.conditionalStep(b, c, &blocks); err != nil {
			return err
		}
	}
	b.SSABlock = blocks[0]
	l.finish(fn, b, blocks[1:]...)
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
		if err := l.operations(b, c.Prefix); err != nil {
			return err
		}
	}
	comparison, err := l.call(b, c.Condition)
	if err != nil {
		return err
	}

	// A truth plan selects a declaration, not an implementation. Only a checked
	// direct return of the Bool formal is executable here.
	truth, _ := l.p.Functions.Find(c.Truth.Predicate)
	body := truth.StraightLine
	node := l.declaration(truth)
	if node == nil || truth.Result != boolean || truth.Cast || len(truth.Parameters) != 1 ||
		truth.Parameters[0].Type != boolean || truth.Parameters[0].Default != 0 || truth.Parameters[0].Rest ||
		body == nil || body.Result != 1 || len(body.Operations) != 1 || body.Operations[0].Call != 0 ||
		len(body.Operations[0].Uses) != 1 || body.Operations[0].Uses[0].Parameter != 1 {
		return unsupportedAt(b.source, at, "expected a checked Bool identity predicate")
	}
	if !l.done[truth.ID] {
		if err := l.function(truth, node); err != nil {
			return err
		}
	}
	branch := func(block *executableBlock, value ir.SSAValueID, origin ir.Span, yes, no ir.SSAEdge) {
		test := block.value(boolean, origin)
		block.Instructions = append(block.Instructions, ir.SSAInstruction{Op: ir.SSACall, Callee: truth.ID, Args: []ir.SSAValueID{value}, Result: test, Origin: origin})
		block.Branch = &ir.SSABranch{Condition: test.ID, Origin: c.Origin, True: yes, False: no}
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
	branch(b, comparison, at, yes, no)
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
		branch(&rhs, comparison, op.Origin, yes, no)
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
		var result ir.SSAValueID
		if op.Integer != nil {
			result, err = arm.constant(*op.Integer, op.Origin)
			if err != nil {
				return err
			}
			b.next = arm.next
		} else {
			result = b.reference(op.Uses[0])
		}
		if i == 0 && c.GuardReturn.Valid() {
			arm.Origin = c.GuardReturn
		}
		arm.Return = ir.SSAReturn{Value: result, Origin: arm.Origin}
		*blocks = append(*blocks, arm.SSABlock)
	}
	return nil
}
