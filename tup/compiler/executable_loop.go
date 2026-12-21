package compiler

import (
	"github.com/rowland/tuppence/tup/ast"
	"github.com/rowland/tuppence/tup/ir"
)

// A checked provider owns its semantic result, but the SSA update carries
// the reservation type across the backedge, including through a local.
func loopSSAType(op ir.BodyOperation, reservation ir.TypeID) ir.TypeID {
	if op.Shift != nil {
		return reservation
	}
	return op.Result
}

func (b *executableBlock) loopLocalType(op ir.BodyOperation, id ir.SSAValueID, reservation ir.TypeID) ir.TypeID {
	// Only a reused value inherits its source's SSA type. A unary call
	// can read the same slot while producing a different value.
	if len(op.Uses) == 1 {
		if slot := op.Uses[0].Parameter; slot > 0 && slot <= len(b.formals) && b.formals[slot-1].ID == id {
			return b.formals[slot-1].Type
		}
	}
	return loopSSAType(op, reservation)
}

func (l *executableLowerer) loopFunction(fn ir.Function, node *ast.FunctionDeclaration, loop *ir.CheckedLoop) error {
	l.active[fn.ID] = true
	b := l.block(fn, node)
	var blocks []ir.SSABlock
	for ; loop != nil; loop = loop.Next {
		values, err := l.loopStage(b, &blocks, loop)
		if err != nil {
			return err
		}
		if loop.Result < 0 || loop.Result >= len(values) {
			return unsupportedAt(node, loop.Origin, "invalid loop result slot")
		}
		result := values[loop.Result]
		if c := loop.Construction; c != nil {
			b.Origin = c.Origin
			result, err = l.packLoopBytes(b, c, result, fn.Result)
			if err != nil {
				return err
			}
		}
		if loop.Next != nil || loop.Terminal != nil || loop.Branch != nil {
			if loop.Construction == nil || len(loop.Outputs) != len(values) {
				return unsupportedAt(node, loop.Origin, "incomplete loop exit bindings")
			}

			// The next stage sees named projections, not the carried or step-local frame.
			for i, output := range loop.Outputs {
				if output.Name != "_" {
					b.formals = append(b.formals, values[i])
				}
			}
			b.formals = append(b.formals, result)
		}
		if loop.Next != nil {
			b.Origin.End = loop.Next.Origin.End
			continue
		}
		at := b.Origin
		if c := loop.Branch; c != nil {
			at = c.Origin
			b.Origin.End = at.End
			u := c.Condition
			if err := l.ensureTruth(b, c.Truth, u.Origin); err != nil {
				return err
			}
			b.branch(c.Truth, l.program.Bool, b.reference(u), u.Origin, at, ir.SSAEdge{Target: b.ID + 1, Origin: c.True.Origin}, ir.SSAEdge{Origin: c.False.Origin})
			branch := b.Branch
			join := valueJoin{owner: b.Origin, at: at, typ: fn.Result}
			for i, arm := range []ir.CheckedRegion{c.True, c.False} {
				b.advance(&blocks, arm.Origin)
				if i == 1 {
					branch.False.Target = b.ID
				}
				value, err := l.region(b, &blocks, arm)
				if err != nil {
					return err
				}
				join.yield(b, value, arm.Origin)
			}
			result.ID = join.close(b, &blocks)
		} else if r := loop.Terminal; r != nil {
			at = r.Origin
			b.Origin.End = at.End
			result.ID, err = l.region(b, &blocks, *r)
			if err != nil {
				return err
			}
		}
		b.Return = ir.SSAReturn{Value: result.ID, Origin: at}
		l.finish(fn, node, append(blocks, b.SSABlock))
		return nil
	}
	return unsupportedAt(node, fn.Origin.Primary, "missing terminal loop")
}

// loopStage leaves b open on normal exit with only outer and prefix bindings.
// Project from the header parameters: they also hold the zero-trip values.
func (l *executableLowerer) loopStage(b *executableBlock, blocks *[]ir.SSABlock, loop *ir.CheckedLoop) ([]ir.SSAValue, error) {
	at := loop.Origin
	truth, ok := l.p.Functions.Find(loop.Truth.Predicate)
	if !ok || !truth.Result.Valid() || l.program.Bool.Valid() && truth.Result != l.program.Bool {
		return nil, unsupportedAt(b.source, at, "incompatible loop truth predicate")
	}
	l.program.Bool = truth.Result
	if err := l.ensureTruth(b, loop.Truth, at); err != nil {
		return nil, err
	}
	// Evaluate the tuple in source order against one unchanged environment.
	state := func(regions []ir.CheckedRegion) ([]ir.SSAValueID, error) {
		args := make([]ir.SSAValueID, len(regions))
		for i, r := range regions {
			v, err := l.region(b, blocks, r)
			if err != nil {
				return nil, err
			}
			args[i] = v
		}
		return args, nil
	}
	// Prefix values dominate the loop; step locals are recomputed on each visit.
	bindings := func(locals []ir.CheckedLoopLocal) error {
		for _, local := range locals {
			id, err := l.region(b, blocks, local.Value)
			if err != nil {
				return err
			}
			ops := local.Value.Operations
			typ := b.loopLocalType(ops[len(ops)-1], id, l.program.ByteArray)
			b.formals = append(b.formals, ir.SSAValue{ID: id, Type: typ, Origin: local.Definition})
		}
		return nil
	}
	after := 0
	for _, g := range loop.Guards {
		if err := bindings(loop.Prefix[after:g.After]); err != nil {
			return nil, err
		}
		after = g.After
		owner := b.Origin
		// Each validated predicate region contains exactly one comparison.
		c := ir.CheckedConditional{
			Origin: g.Origin, GuardReturn: g.GuardReturn, True: g.True,
			Condition: g.Condition.Operations[0], Truth: g.Truth, Logical: g.Logical,
		}
		if g.Right != nil {
			c.Right = &g.Right.Operations[0]
		}
		if err := l.branchCondition(b, &c, blocks); err != nil {
			return nil, err
		}
		if err := b.earlyReturn(blocks, g.True); err != nil {
			return nil, err
		}
		b.Origin = owner
	}
	if err := bindings(loop.Prefix[after:]); err != nil {
		return nil, err
	}
	outer := b.formals
	initial, err := state(loop.Initial)
	if err != nil {
		return nil, err
	}
	header := b.ID + 1
	b.Jump = &ir.SSAEdge{Target: header, Args: initial, Origin: at}
	b.advance(blocks, at)
	for _, r := range loop.Initial {
		typ := b.integer
		if n := len(r.Operations); n != 0 {
			typ = r.Operations[n-1].Result
		}
		b.Parameters = append(b.Parameters, b.value(typ, r.Origin))
	}
	values := b.Parameters
	b.formals = append(b.formals, values...)
	test, err := l.region(b, blocks, loop.Condition)
	if err != nil {
		return nil, err
	}
	b.branch(loop.Truth, l.program.Bool, test, loop.Condition.Origin, at, ir.SSAEdge{Target: b.ID + 1, Origin: at}, ir.SSAEdge{Origin: at})
	exit := &b.Branch.False
	b.advance(blocks, at)
	if err := bindings(loop.Locals); err != nil {
		return nil, err
	}
	next, err := state(loop.Step)
	if err != nil {
		return nil, err
	}
	b.Jump = &ir.SSAEdge{Target: header, Args: next, Origin: at}
	b.advance(blocks, at)
	exit.Target = b.ID
	b.formals = outer
	return values, nil
}

func (l *executableLowerer) packLoopBytes(b *executableBlock, c *ir.LoopConstruction, array ir.SSAValue, want ir.TypeID) (ir.SSAValue, error) {
	ctor, ok := l.p.Functions.Find(c.Function)
	if !ok || !ctor.GeneratedConstructor || ctor.Result != want || want != l.program.Bytes ||
		len(ctor.Parameters) != 1 || ctor.Parameters[0].Type != array.Type || array.Type != l.program.ByteArray {
		return ir.SSAValue{}, unsupportedAt(b.source, c.Origin, "expected a generated byte string constructor")
	}
	packed := b.value(want, c.Origin)
	b.Instructions = append(b.Instructions, ir.SSAInstruction{Op: ir.SSAPackBytes, Args: []ir.SSAValueID{array.ID}, Result: packed, Origin: c.Origin})
	return packed, nil
}
