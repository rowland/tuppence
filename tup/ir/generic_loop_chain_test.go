package ir

import (
	"slices"
	"strings"
	"testing"
)

// The helper follows its consumer. Its binder and operation evidence belong
// to the helper, even when both specialize to the same concrete Int.
func digitChainSource() string {
	return strings.NewReplacer(
		"Digits[a] = contract(", `mod = fn(x: Int,y: Int) Int { internal.mod(x.0,y.0) }
int = fn(x: Int) Int { x }
sub = fn(x: Int,y: Int) Int { internal.sub(x.0,y.0) }
Magnitude[a] = contract(
 lt? = fn(a,a) Bool
 sub = fn(a,a) a
)
Number[a] = Magnitude[a] | contract(
 mod = fn(a,a) a
 div = fn(a,a) a
)
Digits[a] = Number[a] | contract(
 mod = fn(a,Int) a
 int = fn(a) Int`,
		"{ (n / base, acc + 1) }", `{
  digit = n.mod(base).abs().int()
  (n / base, acc + digit)
 }`,
	).Replace(countSource) + `
abs[a: Magnitude] = fn(x: a) a { if x < 0 { 0 - x } else { x } }
use = fn() Int { digits(Int(-123),Int(10)) }
later = fn() Int { digits(-123,10) }`
}

func TestGenericLoopReceiverCallOrder(t *testing.T) {
	p := buildParsedSignatureTestProgram(t, digitChainSource())
	f, _ := functionByName(p, "digits")
	if !p.Valid() || f.loop == nil || len(f.loop.Locals) != 1 {
		t.Fatal("missing checked digit loop", p.Diagnostics)
	}
	ops := f.loop.Locals[0].Value.Operations
	if len(ops) != 3 {
		t.Fatal("missing mod/abs/int chain")
	}
	slices.Reverse(p.Calls)
	outer, ok := p.findCall(ops[2].Call)
	if !ok || !outer.CallReceiver || outer.Arguments[0].FromCall != ops[1].Call {
		t.Fatal("missing abs receiver for int")
	}
	if !p.Valid() {
		t.Fatal("reversing call rows invalidated receiver chain")
	}
	// Both producers specialize to Int, but mod already feeds abs.
	outer.Arguments[0].FromCall = ops[0].Call
	if p.Valid() {
		t.Fatal("accepted reused receiver after reversal")
	}
}

func TestGenericLoopChain(t *testing.T) {
	src := digitChainSource()
	p := buildParsedSignatureTestProgram(t, src)
	f, _ := functionByName(p, "digits")
	helper, _ := functionByName(p, "abs")
	caller, _ := functionByName(p, "use")
	later, _ := functionByName(p, "later")
	if !p.Valid() || f.loop == nil || len(f.loop.Locals) != 1 || len(f.OpenCalls) != 3 || helper.Conditional == nil || caller.StraightLine == nil || caller.StraightLine.Result != 3 {
		t.Fatal("missing specialized loop", p.Diagnostics, f.OpenCalls)
	}
	if b := later.StraightLine; b != nil && b.Result != 0 && !b.Unsupported.Valid() {
		t.Fatal("executed deferred literals")
	}
	op := caller.StraightLine.Operations[2]
	concrete, ok := p.IntegerCallee(op, f.Result)
	if !ok || !concrete.Valid() || len(concrete.OpenCalls) != 0 {
		t.Fatal("invalid concrete frame")
	}
	a, word := f.Parameters[0].Type, f.Result
	ops := f.loop.Locals[0].Value.Operations
	if len(ops) != 3 {
		t.Fatal(ops)
	}
	for i, want := range []struct {
		text   string
		args   []TypeID
		result TypeID
		callee FunctionID
	}{
		{"n.mod(base)", []TypeID{a, word}, a, 0},
		{"n.mod(base).abs()", []TypeID{a}, a, helper.ID},
		{"n.mod(base).abs().int()", []TypeID{a}, word, 0},
	} {
		edge := f.OpenCalls[i]
		s := edge.Origin.Primary
		if !edge.UFCS || edge.TypeArgument != a || s != ops[i].Origin || src[s.Start:s.End] != want.text || !slices.Equal(edge.Arguments, want.args) || edge.Result != want.result || edge.Callee != want.callee {
			t.Fatal(i, edge)
		}
		provider, _ := functionByName(p, edge.Name)
		if ops[i].Plan.Function != provider.ID {
			t.Fatal("wrong provider", edge.Name)
		}
	}
	call, _ := p.findCall(op.Call)
	for _, bodyOp := range []BodyOperation{op, ops[1]} {
		c, _ := p.findCall(bodyOp.Call)
		r := p.FindCallCandidatesWithResolution(c)
		if _, ok := p.checkedTarget(r); !ok || len(r.OperationEvidence) == 0 {
			t.Fatal("missing evidence", c.Name)
		}
		for i, e := range r.OperationEvidence {
			r.OperationEvidence[i].Operation = f.ID
			if _, ok := p.checkedTarget(r); ok {
				t.Fatal("accepted wrong evidence", c.Name, i)
			}
			r.OperationEvidence[i] = e
		}
	}
	modIndex := slices.IndexFunc(p.Calls, func(c CallExpr) bool { return c.ID == ops[0].Call })
	mod := p.Calls[modIndex]
	stepIndex := slices.IndexFunc(p.Calls, func(c CallExpr) bool { return c.ID == f.loop.Step[1].Operations[0].Call })
	step := p.Calls[stepIndex]
	for name, mutate := range map[string]func(*Function){
		"recursive step target": func(*Function) { p.Calls[stepIndex].Name = "digits" },
		"renamed receiver":      func(*Function) { p.Calls[modIndex].Receiver = "x" },
		"missing scope":         func(*Function) { p.Calls[modIndex].Scope = 0 },
		"missing result":        func(*Function) { ops[0].Result = 0 },
		"missing effect":        func(*Function) { ops[0].Effect = 0 },
		"missing plan operands": func(*Function) { ops[0].Plan.Arguments = nil },
		"missing":               func(f *Function) { f.OpenCalls = f.OpenCalls[:2] },
		"extra":                 func(f *Function) { f.OpenCalls = append(f.OpenCalls, f.OpenCalls[2]) },
		"swapped":               func(f *Function) { f.OpenCalls[1], f.OpenCalls[2] = f.OpenCalls[2], f.OpenCalls[1] },
		"stale span":            func(f *Function) { f.OpenCalls[0].Origin.Primary.End-- },
		"helper":                func(f *Function) { f.OpenCalls[1].Callee = f.ID },
		"wrong mod slot":        func(f *Function) { f.OpenCalls[0].Arguments[1] = a },
		"wrong mod provider":    func(f *Function) { ops[0].Plan.Function = ops[2].Plan.Function },
		"wrong int provider":    func(f *Function) { ops[2].Plan.Function = ops[0].Plan.Function },
		"wrong helper provider": func(f *Function) { ops[1].Plan.Function = ops[2].Plan.Function },
		"stale helper evidence": func(f *Function) { helper.Conditional.True.Plan.Function = ops[0].Plan.Function },
		"wrong div slot":        func(f *Function) { f.loop.Step[0].Operations[0].Uses[1].Parameter = 1 },
	} {
		t.Run(name, func(t *testing.T) {
			idx := slices.IndexFunc(p.Functions, func(fn Function) bool { return fn.ID == f.ID })
			saved, ok := p.LoopBody(f.ID, word)
			if !ok {
				t.Fatal("original loop missing")
			}
			arm := helper.Conditional.True
			defer func() {
				p.Calls[modIndex] = mod
				p.Calls[stepIndex] = step
				p.Functions[idx] = f
				*f.loop = *saved
				ops = f.loop.Locals[0].Value.Operations
				helper.Conditional.True = arm
			}()
			p.Functions[idx].OpenCalls = slices.Clone(f.OpenCalls)
			p.Functions[idx].OpenCalls[0].Arguments = slices.Clone(f.OpenCalls[0].Arguments)
			mutate(&p.Functions[idx])
			if _, ok := p.LoopBody(f.ID, word); ok || p.Valid() {
				t.Fatal("accepted corrupt loop")
			}
			if _, ok := p.IntegerCallee(op, word); ok {
				t.Fatal("executed corrupt loop")
			}
			if _, ok := p.checkedTarget(p.FindCallCandidatesWithResolution(call)); ok {
				t.Fatal("selected corrupt loop")
			}
		})
	}
}
