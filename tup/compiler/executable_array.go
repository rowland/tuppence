package compiler

import "github.com/rowland/tuppence/tup/ir"

// A reservation owns an empty dynamic array. Only the selected integer
// representation constructor permits emitting the capacity as a constant.
func (l *executableLowerer) reserveBytes(b *executableBlock, op ir.BodyOperation) (ir.SSAValueID, error) {
	a := op.Reserve
	t, found := l.p.Types.Find(op.Result)
	p := &l.program
	invalid := func() (ir.SSAValueID, error) {
		return 0, unsupportedAt(b.source, op.Origin, "expected a dynamic byte array with an integer capacity")
	}
	if !found || t.Kind != ir.TypeArray || t.FixedLength || l.p.IntrinsicStorage(t.Element) != ir.StorageU8 ||
		p.ByteArray.Valid() && p.ByteArray != op.Result || p.U8.Valid() && p.U8 != t.Element || a.Capacity.Type != b.integer {
		return invalid()
	}
	var size ir.SSAValueID
	if len(op.Uses) == 0 {
		ctor, selected := l.p.Functions.Find(a.Capacity.Constructor)
		arg, ok := a.Argument()
		if !ok || arg.LiteralNegated || !selected || ctor.Storage != ir.StorageI64 || ctor.Result != b.integer {
			return invalid()
		}
		var err error
		size, err = b.constant(arg, a.Capacity.Origin.Primary)
		if err != nil {
			return 0, err
		}
	} else {
		// Prefix locals and parameters share the pre-header frame.
		u := op.Uses[0]
		if len(op.Uses) != 1 || u.Parameter <= 0 || u.Parameter > len(b.formals) || b.formals[u.Parameter-1].Type != b.integer ||
			u.Definition != 0 || u.Origin != a.Capacity.Origin.Primary || a.Capacity.Constructor.Valid() || a.Capacity.Literal != 0 {
			return invalid()
		}
		size = b.reference(u)
	}
	p.ByteArray, p.U8 = op.Result, t.Element
	v := b.value(op.Result, op.Origin)
	b.Instructions = append(b.Instructions, ir.SSAInstruction{Op: ir.SSAReserveBytes, Args: []ir.SSAValueID{size}, Result: v, Origin: op.Origin})
	return v.ID, nil
}

func (l *executableLowerer) updateBytes(b *executableBlock, op ir.BodyOperation) (ir.SSAValueID, error) {
	s := op.Shift
	// A user declaration never inherits the legacy operator fallback.
	var opcode ir.SSAOpcode
	if s.Callee.Valid() {
		fn, found := l.p.Functions.Find(s.Callee)

		// Loop validation has resolved the exact array and element on this
		// edge. Check the definition itself without rewriting generic formals.
		if found && fn.Valid() && !fn.Any && !fn.Cast && !fn.GeneratedConstructor && fn.Storage == 0 {
			provider := l.providerDeclaration(fn)
			if body, ok := l.checkedIntrinsic(fn, provider); ok {
				switch {
				case body.Signature.IsAppend():
					opcode = ir.SSAAppendByte
				case body.Signature.IsPrepend():
					opcode = ir.SSAPrependByte
				default:
					return 0, unsupportedAt(b.source, op.Origin, "expected a byte array update provider")
				}
				l.emitted[provider] = true
			}
		}
	} else if s.Operator == "shl" {
		opcode = ir.SSAAppendByte
	} else if s.Operator == "shr" {
		opcode = ir.SSAPrependByte
	}
	// The declaration's result and the reservation have distinct array IDs.
	// The checked loop proves the same shape; SSA carries the reservation ID.
	if opcode == 0 || len(op.Uses) != 2 || !op.Result.Valid() || s.Result != op.Result || s.Input != l.program.ByteArray || s.Element != l.program.U8 {
		return 0, unsupportedAt(b.source, op.Origin, "expected a byte array update provider")
	}
	v := b.value(s.Input, op.Origin)
	b.Instructions = append(b.Instructions, ir.SSAInstruction{Op: opcode, Args: []ir.SSAValueID{b.reference(op.Uses[0]), b.reference(op.Uses[1])}, Result: v, Origin: op.Origin})
	return v.ID, nil
}
