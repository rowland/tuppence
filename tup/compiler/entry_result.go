package compiler

import "github.com/rowland/tuppence/tup/ir"

// Straight-line functions have one known return alternative. Retain the tag
// during lowering; only an integer payload needs an SSA result. A zero carrier
// for an erased payload is never inspected to decide which member returned.
func (l *executableLowerer) projected(id ir.TypeID) bool {
	if !id.Valid() || id == l.program.I64 {
		return false
	}
	t, _ := l.p.Types.Find(id)
	return t.IsError || entryResult(l.p, id)
}

func (l *executableLowerer) activeMember(op ir.BodyOperation) ir.TypeID {
	if member := l.members[op.Plan.Function]; member.Valid() {
		return member
	}
	return op.Result
}

func (l *executableLowerer) projectReturn(fn *ir.Function, b *executableBlock) error {
	body := fn.StraightLine
	op := body.Operations[body.Result-1]
	member := b.escaped
	if !member.Valid() {
		// The read reuses the SSA value. Recover its member from the same
		// checked definition, not the destination union or its carrier.
		if !op.Call.Valid() && len(op.Uses) == 1 && op.Uses[0].Definition != 0 && l.projected(op.Result) {
			op = body.Operations[op.Uses[0].Definition-1]
		}
		member = l.activeMember(op)
	}
	typ, _ := l.p.Types.Find(member)
	at := body.Operations[len(b.definitions)-2].Origin
	var value ir.SSAValueID
	switch {
	case member == b.integer:
		value = b.definitions[body.Result]
	case member == prologNil(l.p):
		value = b.integerConstant(0, at)
	case typ.IsError:
		var status int64
		if fn.ID == l.program.Entry {
			status = 1
		}
		value = b.integerConstant(status, at)
	default:
		return unsupportedAt(b.source, at, "expected a known result member")
	}
	l.members[fn.ID] = member
	fn.Result = b.integer
	b.Return = ir.SSAReturn{Value: value, Origin: at}
	return nil
}
