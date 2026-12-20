package compiler

import "github.com/rowland/tuppence/tup/ir"

// A reservation owns an empty dynamic array. Only the selected integer
// representation constructor permits emitting the capacity as a constant.
func (l *executableLowerer) reserveBytes(b *executableBlock, op ir.BodyOperation) (ir.SSAValueID, error) {
	a := op.Reserve
	t, found := l.p.Types.Find(op.Result)
	ctor, selected := l.p.Functions.Find(a.Capacity.Constructor)
	arg, ok := a.Argument()
	p := &l.program
	if !found || t.Kind != ir.TypeArray || t.FixedLength || l.p.IntrinsicStorage(t.Element) != ir.StorageU8 ||
		p.ByteArray.Valid() && p.ByteArray != op.Result || p.U8.Valid() && p.U8 != t.Element || !ok || arg.LiteralNegated ||
		!selected || ctor.Storage != ir.StorageI64 || ctor.Result != b.integer || a.Capacity.Type != b.integer {
		return 0, unsupportedAt(b.source, op.Origin, "expected a dynamic byte array with an integer capacity")
	}
	size, err := b.constant(arg, a.Capacity.Origin.Primary)
	if err != nil {
		return 0, err
	}
	p.ByteArray, p.U8 = op.Result, t.Element
	v := b.value(op.Result, op.Origin)
	b.Instructions = append(b.Instructions, ir.SSAInstruction{Op: ir.SSAReserveBytes, Args: []ir.SSAValueID{size}, Result: v, Origin: op.Origin})
	return v.ID, nil
}

func (l *executableLowerer) appendByte(b *executableBlock, op ir.BodyOperation) (ir.SSAValueID, error) {
	s := op.Shift
	if s.Callee != 0 || s.Operator != "shl" || len(op.Uses) != 2 || !op.Result.Valid() || s.Input != op.Result || op.Result != l.program.ByteArray || s.Element != l.program.U8 {
		return 0, unsupportedAt(b.source, op.Origin, "expected a built-in byte array append")
	}
	v := b.value(op.Result, op.Origin)
	b.Instructions = append(b.Instructions, ir.SSAInstruction{Op: ir.SSAAppendByte, Args: []ir.SSAValueID{b.reference(op.Uses[0]), b.reference(op.Uses[1])}, Result: v, Origin: op.Origin})
	return v.ID, nil
}
