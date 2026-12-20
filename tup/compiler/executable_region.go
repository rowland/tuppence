package compiler

import "github.com/rowland/tuppence/tup/ir"

// A region owns its operation numbering. It shares the function's SSA value
// counter and formals, but its definitions cannot escape into sibling arms.
func (l *executableLowerer) region(b *executableBlock, blocks *[]ir.SSABlock, r ir.CheckedRegion) (ir.SSAValueID, error) {
	if r.Switch != nil {
		return l.selection(b, blocks, r.Switch)
	}
	if len(r.Operations) == 0 {
		return 0, unsupportedAt(b.source, r.Origin, "missing region result")
	}
	outer := b.definitions
	b.definitions = nil
	err := l.operations(b, r.Operations, blocks)
	values := b.definitions
	b.definitions = outer
	if err != nil {
		return 0, err
	}
	return values[len(values)-1], nil
}

func (b *executableBlock) advance(blocks *[]ir.SSABlock, origin ir.Span) {
	*blocks = append(*blocks, b.SSABlock)
	b.SSABlock = ir.SSABlock{ID: b.ID + 1, Origin: origin}
}

// Each normally completing arm supplies one value on its outgoing edge.
// The continuation's ID is known only after all nested blocks are emitted.
type valueJoin struct {
	owner, at ir.Span
	typ       ir.TypeID
	exits     []*ir.SSAEdge
}

func (j *valueJoin) yield(b *executableBlock, value ir.SSAValueID, at ir.Span) {
	b.Jump = &ir.SSAEdge{Args: []ir.SSAValueID{value}, Origin: at}
	j.exits = append(j.exits, b.Jump)
}

func (j *valueJoin) close(b *executableBlock, blocks *[]ir.SSABlock) ir.SSAValueID {
	b.advance(blocks, j.owner)
	for _, edge := range j.exits {
		edge.Target = b.ID
	}
	result := b.value(j.typ, j.at)
	b.Parameters = []ir.SSAValue{result}
	return result.ID
}
