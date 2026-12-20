package ir

import "testing"

const integerBranchTypes = conditionalTypes + `sub = fn(a: Int, b: Int) Int { internal.sub(a.0, b.0) }
Branch[t] = contract(
 lt? = fn(t,t) Bool
 sub = fn(t,t) t
)
`

func TestIntegerBranchProviders(t *testing.T) {
	p := buildParsedSignatureTestProgram(t, integerBranchTypes+`use = fn(n: Int) Int { reflect_low(n) }
reflect_low[t: Branch] = fn(y: t) t { if y < 5 { 9 - y } else { y } }`)
	if !p.Valid() || len(p.Diagnostics) != 0 || len(p.Functions) < 5 || p.Functions[3].StraightLine == nil || p.Functions[4].Conditional == nil {
		t.Fatal(p.Dump())
	}
	f := p.Functions[4]
	c := f.Conditional
	op := p.Functions[3].StraightLine.Operations[0]
	if !f.Generic || c.Condition.Plan.Function != p.Functions[1].ID || c.True.Plan.Function != p.Functions[2].ID || c.False.Uses[0].Parameter != 1 {
		t.Fatal(p.Dump())
	}
	concrete, ok := p.IntegerCallee(op, op.Result)
	if !ok || concrete.Generic || concrete.Result != op.Result || concrete.ID != f.ID {
		t.Fatal("missing concrete body")
	}
	concrete.Conditional.True.Plan.Arguments[0].Source.IntegerLiteral.Magnitude[0] = 0
	concrete.Conditional.False.Uses[0].Parameter = 0
	if !p.Valid() {
		t.Fatal("callee aliases declaration")
	}
	call, _ := p.Calls.Find(op.Call)
	result := p.FindCallCandidatesWithResolution(call)
	if len(result.OperationEvidence) != 2 {
		t.Fatal(result)
	}
	for i := range result.OperationEvidence {
		saved := result.OperationEvidence[i]
		result.OperationEvidence[i].Operation = f.ID
		if _, ok := p.checkedTarget(result); ok {
			t.Fatal("accepted stale provider", i)
		}
		result.OperationEvidence[i] = saved
	}
	for _, target := range []*FunctionID{&c.Condition.Plan.Function, &c.True.Plan.Function, &c.Truth.Predicate} {
		saved := *target
		*target = f.ID
		if p.Valid() {
			t.Fatal("accepted stale plan")
		}
		if _, ok := p.IntegerCallee(op, op.Result); ok {
			t.Fatal("executed stale plan")
		}
		*target = saved
	}
}

func TestIntegerBranchRollback(t *testing.T) {
	for _, arms := range []string{"{ 9223372036854775808 - y } else { y }", "{ return 9 - y } else { y }", "{ 9 - y } else { return y }"} {
		p := buildParsedSignatureTestProgram(t, integerBranchTypes+`reflect_low[t: Branch] = fn(y: t) t { if y < 5 `+arms+` }`)
		if !p.Valid() || len(p.Diagnostics) != 0 || len(p.Functions) != 4 || len(p.Declarations) != 6 || p.Functions[3].Conditional != nil || len(p.Calls) != 0 {
			t.Fatal(p.Dump())
		}
	}
}
