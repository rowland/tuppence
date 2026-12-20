package compiler

import (
	"github.com/rowland/tuppence/tup/ast"
	"github.com/rowland/tuppence/tup/ir"
)

// Both the initial jump and the backedge supply the entire state. The
// condition observes the header parameters, including on the first visit.
func (l *executableLowerer) loopFunction(fn ir.Function, node *ast.FunctionDeclaration, loop *ir.CheckedLoop) error {
	l.active[fn.ID] = true
	b := l.block(fn, node)
	at := loop.Origin
	truth, ok := l.p.Functions.Find(loop.Truth.Predicate)
	if !ok || !truth.Result.Valid() || l.program.Bool.Valid() && truth.Result != l.program.Bool {
		return unsupportedAt(node, at, "incompatible loop truth predicate")
	}
	l.program.Bool = truth.Result
	if err := l.ensureTruth(b, loop.Truth, at); err != nil {
		return err
	}
	var blocks []ir.SSABlock
	// Evaluate the tuple in source order against one unchanged environment.
	state := func(regions []ir.CheckedRegion) ([]ir.SSAValueID, error) {
		args := make([]ir.SSAValueID, len(regions))
		for i, r := range regions {
			v, err := l.region(b, &blocks, r)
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
			id, err := l.region(b, &blocks, local.Value)
			if err != nil {
				return err
			}
			ops := local.Value.Operations
			typ := ops[len(ops)-1].Result
			b.formals = append(b.formals, ir.SSAValue{ID: id, Type: typ, Origin: local.Definition})
		}
		return nil
	}
	if err := bindings(loop.Prefix); err != nil {
		return err
	}
	initial, err := state(loop.Initial)
	if err != nil {
		return err
	}
	header := b.ID + 1
	b.Jump = &ir.SSAEdge{Target: header, Args: initial, Origin: at}
	b.advance(&blocks, at)
	for _, r := range loop.Initial {
		typ := b.integer
		if n := len(r.Operations); n != 0 {
			typ = r.Operations[n-1].Result
		}
		b.Parameters = append(b.Parameters, b.value(typ, r.Origin))
	}
	result := b.Parameters[loop.Result].ID
	b.formals = append(b.formals, b.Parameters...)
	test, err := l.region(b, &blocks, loop.Condition)
	if err != nil {
		return err
	}
	b.branch(loop.Truth, l.program.Bool, test, loop.Condition.Origin, at, ir.SSAEdge{Target: b.ID + 1, Origin: at}, ir.SSAEdge{Origin: at})
	exit := &b.Branch.False
	b.advance(&blocks, at)
	headerFormals := b.formals
	if err := bindings(loop.Locals); err != nil {
		return err
	}
	next, err := state(loop.Step)
	b.formals = headerFormals
	if err != nil {
		return err
	}
	b.Jump = &ir.SSAEdge{Target: header, Args: next, Origin: at}
	b.advance(&blocks, at)
	exit.Target = b.ID
	b.Return = ir.SSAReturn{Value: result, Origin: at}
	l.finish(fn, node, append(blocks, b.SSABlock))
	return nil
}
