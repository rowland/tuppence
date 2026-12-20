package compiler

import (
	"slices"

	"github.com/rowland/tuppence/tup/ast"
	"github.com/rowland/tuppence/tup/ir"
)

func (b *executableBlock) integerParameters(fn ir.Function) bool {
	for _, param := range fn.Parameters {
		if param.Type != b.integer || param.Default != 0 || param.Rest {
			return false
		}
	}
	return true
}

// The only executable specialization here binds the sole type parameter to
// program.I64. Thus a declaration has at most one emitted instance. Never
// rewrite the generic signature in the checked program.
func (l *executableLowerer) integerSwitch(fn ir.Function, node *ast.FunctionDeclaration) error {
	integer := l.program.I64
	root, ok := l.p.IntegerSwitchPlan(fn.ID, integer)
	if !ok || l.p.IntrinsicStorage(integer) != ir.StorageI64 || fn.Result != integer {
		return unsupported(node, "expected a checked Int switch specialization")
	}
	fn.Parameters = slices.Clone(fn.Parameters)
	for i := range fn.Parameters {
		fn.Parameters[i].Type = integer
	}
	l.active[fn.ID] = true
	b := l.block(fn, node)
	s := switchLowerer{l, b, nil}
	result, err := s.expression(root)
	if err != nil {
		return err
	}
	b.Return = ir.SSAReturn{Value: result, Origin: root.Origin}
	l.finish(fn, node, append(s.blocks, b.SSABlock))
	return nil
}

type switchLowerer struct {
	*executableLowerer
	*executableBlock
	blocks []ir.SSABlock
}

func (s *switchLowerer) binary(id ir.FunctionID, left, right ir.SSAValueID, typ ir.TypeID, at ir.Span) (ir.SSAValueID, error) {
	fn, ok := s.p.Functions.Find(id)
	if !ok || fn.Generic || fn.Effect != ir.EffectPure || fn.Result != typ || len(fn.Parameters) != 2 || !s.integerParameters(fn) {
		return 0, unsupportedAt(s.source, at, "expected a pure integer operator")
	}
	if err := s.ensureCallee(s.executableBlock, fn, at); err != nil {
		return 0, err
	}
	v := s.value(typ, at)
	s.Instructions = append(s.Instructions, ir.SSAInstruction{Op: ir.SSACall, Callee: id, Args: []ir.SSAValueID{left, right}, Result: v, Origin: at})
	return v.ID, nil
}

func (s *switchLowerer) expression(e *ir.IntegerSwitchExpr) (ir.SSAValueID, error) {
	switch {
	case e.Parameter != 0:
		return s.formals[e.Parameter-1].ID, nil
	case e.Sizeof != 0:
		// Every formal in this specialization has checked I64 storage.
		return s.integerConstant(8, e.Origin), nil
	case e.Literal != nil:
		return s.constant(*e.Literal, e.Origin)
	case e.Operator.Valid():
		left, err := s.expression(e.Left)
		if err != nil {
			return 0, err
		}
		right, err := s.expression(e.Right)
		if err != nil {
			return 0, err
		}
		return s.binary(e.Operator, left, right, s.integer, e.Origin)
	default:
		return s.selection(e)
	}
}

func (s *switchLowerer) advance(origin ir.Span) {
	s.blocks = append(s.blocks, s.SSABlock)
	s.SSABlock = ir.SSABlock{ID: s.ID + 1, Origin: origin}
}

// Evaluate the subject once. Each false edge continues testing in source
// order; each selected value jumps over the remaining tests to one join.
func (s *switchLowerer) selection(e *ir.IntegerSwitchExpr) (ir.SSAValueID, error) {
	subject, err := s.expression(e.Subject)
	if err != nil {
		return 0, err
	}
	eq, _ := s.p.Functions.Find(e.Equal)
	if !eq.Result.Valid() || s.program.Bool.Valid() && s.program.Bool != eq.Result {
		return 0, unsupportedAt(s.source, e.Origin, "incompatible switch comparison result")
	}
	s.program.Bool = eq.Result
	if err := s.ensureTruth(s.executableBlock, e.Truth, e.Origin); err != nil {
		return 0, err
	}
	owner := s.Origin
	var exits []*ir.SSAEdge
	arm := func(value *ir.IntegerSwitchExpr) error {
		id, err := s.expression(value)
		if err != nil {
			return err
		}
		s.Jump = &ir.SSAEdge{Args: []ir.SSAValueID{id}, Origin: value.Origin}
		exits = append(exits, s.Jump)
		return nil
	}
	for _, item := range e.Cases {
		key, err := s.expression(item.Key)
		if err != nil {
			return 0, err
		}
		cmp, err := s.binary(e.Equal, subject, key, eq.Result, item.Key.Origin)
		if err != nil {
			return 0, err
		}
		s.branch(e.Truth, eq.Result, cmp, item.Key.Origin, e.Origin, ir.SSAEdge{Target: s.ID + 1, Origin: item.Value.Origin}, ir.SSAEdge{Origin: e.Origin})
		miss := &s.Branch.False
		s.advance(item.Value.Origin)
		if err := arm(item.Value); err != nil {
			return 0, err
		}
		s.advance(e.Origin)
		miss.Target = s.ID
	}
	if err := arm(e.Else); err != nil {
		return 0, err
	}
	s.advance(owner)
	for _, edge := range exits {
		edge.Target = s.ID
	}
	result := s.value(s.integer, e.Origin)
	s.Parameters = []ir.SSAValue{result}
	return result.ID, nil
}
