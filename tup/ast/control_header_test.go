package ast

import "testing"

func TestControlHeaderString(t *testing.T) {
	x := NewIdentifier("x", nil, 0, 1)
	v := NewIdentifier("v", nil, 0, 1)
	lhs := NewOrdinalAssignmentLHS([]*Identifier{v}, nil)
	block := NewFunctionBlock(NewBlockParameters(lhs), NewBlockBody(nil, v))
	call := func(arg Expression, body *FunctionBlock) *FunctionCall {
		args := NewArguments([]*Argument{NewArgument(arg, false)})
		return NewFunctionCall(NewIdentifier("f", nil, 0, 1), nil, NewFunctionArguments(args, nil, false), body)
	}
	closure := call(x, block)
	plain := call(x, nil)
	typ := NewTypeIdentifier("T", nil, 0, 1)
	ctor := NewTypeConstructorCall(NewTypeReference(nil, typ, nil, 0, 1), nil, nil, block)
	array := NewArrayFunctionCall(typ, x)
	array.Initializer = block
	cond := func(n Expression) *IfExpression {
		return NewIfExpression([]Node{n}, []*Block{NewBlock(nil)}, false)
	}
	init := NewInitializer(NewAssignment(lhs, Mutable, closure))
	body := NewForBlock(nil, nil)
	for _, tc := range []struct {
		node Node
		want string
	}{
		{cond(closure), "if (f(x) { |v| v }) {}"},
		{NewIfExpression([]Node{plain, closure}, []*Block{NewBlock(nil), NewBlock(nil)}, false), "if f(x) {} else if (f(x) { |v| v }) {}"},
		{NewSwitchExpression(closure, nil, nil), "switch (f(x) { |v| v }) {\n}"},
		{NewForExpression(NewForHeader(init, closure, NewStepExpression(closure)), body), "for v = mut (f(x) { |v| v }); (f(x) { |v| v }); (f(x) { |v| v }) {}"},
		{NewForExpression(NewForInHeader(nil, lhs, NewIterable(closure), nil), body), "for v in (f(x) { |v| v }) {}"},
		{NewInlineForExpression(NewForInHeader(nil, lhs, NewIterable(array), nil), body), "inline for v in (array(T, x) { |v| v }) {}"},
		{cond(ctor), "if (T() { |v| v }) {}"},
		{cond(NewRelationalComparison(x, OpEq, closure)), "if (x == f(x) { |v| v }) {}"},
		{cond(NewLogicalAndExpression([]Expression{closure, plain})), "if (f(x) { |v| v } && f(x)) {}"},
		{cond(NewMemberAccess(closure, x)), "if (f(x) { |v| v }.x) {}"},
		{cond(NewChainedExpression(x, []*FunctionCall{closure})), "if (x |> f(x) { |v| v }) {}"},
		{cond(NewTryExpression(closure)), "if (try f(x) { |v| v }) {}"},
		{cond(call(closure, nil)), "if f(f(x) { |v| v }) {}"},
		{cond(plain), "if f(x) {}"},
		{NewAssignment(lhs, Mutable, closure), "v = mut f(x) { |v| v }"},
	} {
		if got := tc.node.String(); got != tc.want {
			t.Errorf("got %q, want %q", got, tc.want)
		}
	}
}
