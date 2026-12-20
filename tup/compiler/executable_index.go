package compiler

import "github.com/rowland/tuppence/tup/ir"

// Only the success edge defines the byte. The failure block returns directly,
// so the continuation can use that definition without a join or sentinel.
func (l *executableLowerer) indexValue(b *executableBlock, blocks *[]ir.SSABlock, op ir.BodyOperation, collection ir.TypeID) (ir.SSAValueID, error) {
	x := op.Index
	scope, _ := l.p.Scopes.Find(ir.ScopeID(l.p.PrimaryModule))
	boolean, ok := l.p.ResolveTypeName(scope.Parent, "Bool")
	p := &l.program
	if !ok || l.p.IntrinsicStorage(boolean) != ir.StorageBOOL ||
		p.Bool.Valid() && p.Bool != boolean || p.Bytes.Valid() && p.Bytes != collection || p.U8.Valid() && p.U8 != op.Result {
		return 0, unsupportedAt(b.source, x.Access, "incompatible byte index representations")
	}
	p.Bool, p.Bytes, p.U8 = boolean, collection, op.Result
	flag, payload := b.value(boolean, x.Access), b.value(op.Result, x.Access)
	b.Instructions = append(b.Instructions, ir.SSAInstruction{Op: ir.SSAIndexBytesI64, Origin: x.Access,
		Args: []ir.SSAValueID{b.reference(op.Uses[0]), b.reference(op.Uses[1])}, Result: flag, Payload: payload})
	b.Branch = &ir.SSABranch{Condition: flag.ID, Origin: op.Origin,
		True: ir.SSAEdge{Target: b.ID + 2, Origin: x.Access}, False: ir.SSAEdge{Target: b.ID + 1, Origin: x.Fallback.Origin}}
	return payload.ID, b.earlyReturn(blocks, x.Fallback)
}

// The first successor returns; resume lowering in the second successor.
func (b *executableBlock) earlyReturn(blocks *[]ir.SSABlock, op ir.BodyOperation) error {
	owner := b.Origin
	b.advance(blocks, op.Origin)
	v, err := b.scalar(op)
	if err != nil {
		return err
	}
	b.Return = ir.SSAReturn{Value: v, Origin: op.Origin}
	b.advance(blocks, owner)
	return nil
}
