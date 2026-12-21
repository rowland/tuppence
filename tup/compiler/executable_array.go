package compiler

import (
	"github.com/rowland/tuppence/tup/ast"
	"github.com/rowland/tuppence/tup/ir"
)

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

func (b *executableBlock) updateOperand(use ir.BodyUse, slot int, storage ir.TypeID) bool {
	if use.Definition == 0 {
		return use.Parameter > 0 && use.Parameter <= len(b.formals) && b.formals[use.Parameter-1].Type == storage
	}
	// Only the array can come from a nested update. Its region-local
	// definition must be the value just emitted, not a prior frame slot.
	if slot != 0 || use.Name != "" || use.Parameter != 0 || use.Definition < 1 || use.Definition != len(b.definitions)-1 || len(b.Instructions) == 0 {
		return false
	}
	prev := b.Instructions[len(b.Instructions)-1]
	return (prev.Op == ir.SSAAppendByte || prev.Op == ir.SSAPrependByte) && prev.Origin == use.Origin &&
		prev.Result.Type == storage && prev.Result.ID != 0 && prev.Result.ID == b.reference(use)
}

func (l *executableLowerer) updateBytes(b *executableBlock, op ir.BodyOperation) (ir.SSAValueID, error) {
	s := op.Shift
	const missing = "expected a byte array update provider"
	// The declaration's result and the reservation have distinct array IDs.
	// The checked loop proves the same shape; SSA carries the reservation ID.
	if s == nil || !s.Callee.Valid() || len(op.Uses) != 2 || !op.Result.Valid() || s.Result != op.Result || !l.program.ByteArray.Valid() || s.Element != l.program.U8 {
		return 0, unsupportedAt(b.source, op.Origin, missing)
	}
	input, found := l.p.Types.Find(s.Input)
	if !found || input.Kind != ir.TypeArray || input.FixedLength || input.Element != s.Element {
		return 0, unsupportedAt(b.source, op.Origin, missing)
	}
	// Reads stay in source order. Only the SSA operands use formal order.
	if op.Plan.Function != s.Callee || len(op.Plan.Arguments) != 2 || op.Plan.Rest != nil || len(op.Plan.Defaults) != 0 {
		return 0, unsupportedAt(b.source, op.Origin, missing)
	}
	types := [2]ir.TypeID{s.Input, s.Element}
	storage := [2]ir.TypeID{l.program.ByteArray, l.program.U8}
	args := make([]ir.SSAValueID, 2)
	for i, arg := range op.Plan.Arguments {
		slot, use := arg.Parameter, op.Uses[i]
		if slot < 0 || slot >= len(args) || args[slot] != 0 || arg.Adaptation != ir.AdaptExact || arg.Cast.Valid() || arg.Source.Type != types[slot] ||
			!b.updateOperand(use, slot, storage[slot]) {
			return 0, unsupportedAt(b.source, op.Origin, missing)
		}
		args[slot] = b.reference(use)
	}
	opcode, ok := l.byteUpdateProvider(s.Callee, s.Input)
	if !ok {
		return 0, unsupportedAt(b.source, op.Origin, missing)
	}
	v := b.value(loopSSAType(op, l.program.ByteArray), op.Origin)
	b.Instructions = append(b.Instructions, ir.SSAInstruction{Op: opcode, Args: args, Result: v, Origin: op.Origin})
	return v.ID, nil
}

// Inline only an unbroken chain of argument-preserving calls. Do not mark
// any declaration covered until the selected implementation is proven.
func (l *executableLowerer) byteUpdateProvider(id ir.FunctionID, input ir.TypeID) (ir.SSAOpcode, bool) {
	chain := make(map[*ast.FunctionDeclaration]bool)
	for id.Valid() {
		fn, found := l.p.Functions.Find(id)
		if !found || !fn.Valid() || fn.Any || fn.Cast || fn.GeneratedConstructor || fn.Storage != 0 {
			break
		}
		node := l.providerDeclaration(fn)
		if node == nil || chain[node] || node.Body == nil || node.Body.Body == nil {
			break
		}
		chain[node] = true
		if next, ok := l.p.ArrayForwardAt(id, input); ok {
			id = next
			continue
		}
		// Only a proven forwarding edge may account for local aliases.
		if len(node.Body.Body.Statements) != 0 {
			break
		}
		body, ok := l.checkedIntrinsic(fn, node)
		var opcode ir.SSAOpcode
		switch {
		case ok && body.Signature.IsAppend():
			opcode = ir.SSAAppendByte
		case ok && body.Signature.IsPrepend():
			opcode = ir.SSAPrependByte
		default:
			return 0, false
		}
		for provider := range chain {
			l.emitted[provider] = true
		}
		return opcode, true
	}
	return 0, false
}
