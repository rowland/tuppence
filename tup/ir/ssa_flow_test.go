package ir

import (
	"strings"
	"testing"
)

func diamondSSA() SSAProgram {
	p := predicateSSA()
	f := &p.Functions[0]
	at := f.Origin
	f.Result = p.I64
	f.Blocks[0].Return = SSAReturn{}
	f.Blocks = append(f.Blocks,
		SSABlock{ID: 10, Origin: at, Parameters: []SSAValue{{4, p.I64, at}}, Instructions: []SSAInstruction{{Op: SSAAddI64, Args: []SSAValueID{4, 1}, Result: SSAValue{5, p.I64, at}, Origin: at}}},
		SSABlock{ID: 6, Origin: at, Parameters: []SSAValue{{6, p.Bool, at}}},
		SSABlock{ID: 2, Origin: at, Parameters: []SSAValue{{7, p.I64, at}}, Return: SSAReturn{7, at}})
	f.Blocks[0].Branch = &SSABranch{Condition: 3, True: SSAEdge{10, []SSAValueID{1}, at}, False: SSAEdge{6, []SSAValueID{2}, at}, Origin: at}
	f.Blocks[1].Jump = &SSAEdge{2, []SSAValueID{5}, at}
	f.Blocks[2].Jump = &SSAEdge{2, []SSAValueID{1}, at}
	return p
}

func TestSSAVerifyDiamond(t *testing.T) {
	p := diamondSSA()
	before := p.Dump()
	if err := VerifySSA(p); err != nil {
		t.Fatal(err)
	}
	if before != p.Dump() || !strings.Contains(before, `"Condition": 3`) {
		t.Fatal("missing or unstable branch dump")
	}
	for name, edit := range map[string]func([]SSABlock){
		"duplicate block":         func(b []SSABlock) { b[2].ID = 10 },
		"unreachable":             func(b []SSABlock) { b[0].Branch.False = b[0].Branch.True },
		"back edge":               func(b []SSABlock) { b[2].Jump.Target = 10 },
		"self edge":               func(b []SSABlock) { b[1].Jump.Target = 10 },
		"unknown target":          func(b []SSABlock) { b[1].Jump.Target = 99 },
		"missing terminator":      func(b []SSABlock) { b[1].Jump = nil },
		"branch with jump":        func(b []SSABlock) { b[0].Jump = b[2].Jump },
		"branch with return":      func(b []SSABlock) { b[0].Return.Value = 1 },
		"jump with return":        func(b []SSABlock) { b[2].Return.Origin = b[2].Origin },
		"branch origin":           func(b []SSABlock) { b[0].Branch.Origin.End++ },
		"branch edge origin":      func(b []SSABlock) { b[0].Branch.False.Origin.File++ },
		"jump origin":             func(b []SSABlock) { b[1].Jump.Origin = Span{} },
		"integer condition":       func(b []SSABlock) { b[0].Branch.Condition = 1 },
		"future condition":        func(b []SSABlock) { b[0].Branch.Condition = 6 },
		"edge arity":              func(b []SSABlock) { b[0].Branch.False.Args = nil },
		"edge type":               func(b []SSABlock) { b[0].Branch.True.Args[0] = 3 },
		"jump type":               func(b []SSABlock) { b[1].Jump.Args[0] = 2 },
		"sibling parameter reuse": func(b []SSABlock) { b[2].Parameters[0].ID = 4 },
		"sibling result reuse":    func(b []SSABlock) { b[2].Parameters[0].ID = 5 },
		"sibling instruction": func(b []SSABlock) {
			b[2].Instructions = []SSAInstruction{{Op: SSAPrintI64Line, Args: []SSAValueID{5}, Origin: b[2].Origin}}
		},
		"sibling jump":     func(b []SSABlock) { b[2].Jump.Args[0] = 4 },
		"join leaks true":  func(b []SSABlock) { b[3].Return.Value = 5 },
		"join leaks false": func(b []SSABlock) { b[2].Parameters[0].Type = 42; b[0].Branch.False.Args[0] = 1; b[3].Return.Value = 6 },
	} {
		t.Run(name, func(t *testing.T) {
			q := diamondSSA()
			edit(q.Functions[0].Blocks)
			if VerifySSA(q) == nil {
				t.Fatal("accepted invalid diamond")
			}
		})
	}
}

func TestSSASignaturesBeforeBodies(t *testing.T) {
	p := predicateSSA()
	p.Functions[0].Blocks[0].Instructions[0].Op = 255
	p.Functions[1].Blocks[0].Parameters[0].Type = 99
	if err := VerifySSA(p); err == nil || !strings.Contains(err.Error(), "function 8") {
		t.Fatalf("want helper signature error, got %v", err)
	}
}

func predicateSSA() SSAProgram {
	at := Span{File: 1, End: 10}
	b := SSABlock{ID: 1, Origin: at, Return: SSAReturn{Origin: at}, Instructions: []SSAInstruction{
		{Op: SSAConstI64, Result: SSAValue{1, 42, at}, Origin: at},
		{Op: SSALtI64, Args: []SSAValueID{1, 1}, Result: SSAValue{2, 43, at}, Origin: at},
		{Op: SSACall, Callee: 8, Args: []SSAValueID{2}, Result: SSAValue{3, 43, at}, Origin: at},
	}}
	helper := SSABlock{ID: 1, Origin: at, Parameters: []SSAValue{{1, 43, at}}, Return: SSAReturn{1, at}}
	return SSAProgram{Entry: 7, I64: 42, Bool: 43, Functions: []SSAFunction{{7, Effectful, 0, []SSABlock{b}, at}, {8, EffectPure, 43, []SSABlock{helper}, at}}}
}

func TestSSANotBool(t *testing.T) {
	p := predicateSSA()
	b := &p.Functions[0].Blocks[0]
	op := &b.Instructions[2]
	op.Op, op.Callee = SSANotBool, 0
	if err := VerifySSA(p); err != nil {
		t.Fatal(err)
	}
	good := *op
	for _, edit := range []func(*SSAInstruction){
		func(i *SSAInstruction) { i.Integer = 1 },
		func(i *SSAInstruction) { i.Callee = 8 },
		func(i *SSAInstruction) { i.Args = nil },
		func(i *SSAInstruction) { i.Args = []SSAValueID{2, 2} },
		func(i *SSAInstruction) { i.Args = []SSAValueID{1} },
		func(i *SSAInstruction) { i.Args = []SSAValueID{3} },
		func(i *SSAInstruction) { i.Result.Type = p.I64 },
	} {
		*op = good
		edit(op)
		if VerifySSA(p) == nil {
			t.Fatalf("accepted invalid inversion: %+v", op)
		}
	}
}

func TestSSALtI64Signature(t *testing.T) {
	want := IntrinsicSignature{Name: "lt?", Inputs: [3]StorageKind{StorageI64, StorageI64}, Result: StorageBOOL}
	if got := LtI64Signature(); got != want || got.ArithmeticOpcode() != 0 {
		t.Fatalf("got %+v, want %+v", got, want)
	}
}

func TestSSAComparisonSignatures(t *testing.T) {
	for name, op := range map[string]SSAOpcode{"lt?": SSALtI64, "gt?": SSAGtI64, "eq?": SSAEqI64} {
		want := IntrinsicSignature{Name: name, Inputs: [3]StorageKind{StorageI64, StorageI64}, Result: StorageBOOL}
		if got, ok := op.ComparisonSignature(); !ok || got != want || got.ComparisonOpcode() != op || got.ArithmeticOpcode() != 0 {
			t.Fatalf("%d: got %+v, want %+v", op, got, want)
		}
		for _, change := range []func(*IntrinsicSignature){
			func(s *IntrinsicSignature) { s.Checked = true },
			func(s *IntrinsicSignature) { s.Result = StorageI64 },
			func(s *IntrinsicSignature) { s.Inputs[0] = StorageI32 },
			func(s *IntrinsicSignature) { s.Inputs[1] = StorageI32 },
			func(s *IntrinsicSignature) { s.Inputs[2] = StorageI64 },
		} {
			bad := want
			change(&bad)
			if bad.ComparisonOpcode() != 0 {
				t.Fatalf("accepted %+v", bad)
			}
		}
		p := predicateSSA()
		b := &p.Functions[0].Blocks[0]
		b.Instructions[1].Op = op
		if err := VerifySSA(p); err != nil {
			t.Fatal(err)
		}
		b.Instructions = b.Instructions[:2]
		b.Instructions[1].Result.Type = p.I64
		if VerifySSA(p) == nil {
			t.Fatalf("accepted integer result for %s", name)
		}
	}
}

func TestSSAVerifyPredicate(t *testing.T) {
	p := predicateSSA()
	if err := VerifySSA(p); err != nil {
		t.Fatal(err)
	}
	for name, edit := range map[string]func(*SSAProgram, []SSAInstruction){
		"missing bool": func(p *SSAProgram, o []SSAInstruction) {
			p.Bool = 0
			p.Functions = p.Functions[:1]
			p.Functions[0].Blocks[0].Instructions = o[:2]
			o[1].Result = SSAValue{}
		},
		"aliased bool": func(p *SSAProgram, o []SSAInstruction) {
			p.Bool = p.I64
			p.Functions = p.Functions[:1]
			p.Functions[0].Blocks[0].Instructions = o[:1]
		},
		"constant type": func(p *SSAProgram, o []SSAInstruction) { o[0].Result.Type = p.Bool },
		"comparison type": func(p *SSAProgram, o []SSAInstruction) {
			o[1].Result.Type = p.I64
			p.Functions[0].Blocks[0].Instructions = o[:2]
		},
		"comparison operand": func(p *SSAProgram, o []SSAInstruction) {
			o[2].Op = SSALtI64
			o[2].Callee = 0
			o[2].Args = []SSAValueID{1, 2}
		},
		"comparison payload": func(p *SSAProgram, o []SSAInstruction) { o[1].Integer = 3 },
		"comparison callee":  func(p *SSAProgram, o []SSAInstruction) { o[1].Callee = 8 },
		"comparison arity":   func(p *SSAProgram, o []SSAInstruction) { o[1].Args = o[1].Args[:1] },
		"arithmetic operand": func(p *SSAProgram, o []SSAInstruction) {
			o[2] = SSAInstruction{Op: SSAAddI64, Args: []SSAValueID{2, 1}, Result: SSAValue{3, p.I64, o[2].Origin}, Origin: o[2].Origin}
		},
		"arithmetic result": func(p *SSAProgram, o []SSAInstruction) { o[1].Op = SSAAddI64 },
		"print bool": func(p *SSAProgram, o []SSAInstruction) {
			o[2] = SSAInstruction{Op: SSAPrintI64Line, Args: []SSAValueID{2}, Origin: o[2].Origin}
		},
		"call argument": func(p *SSAProgram, o []SSAInstruction) { o[2].Args[0] = 1 },
		"call result":   func(p *SSAProgram, o []SSAInstruction) { o[2].Result.Type = p.I64 },
		"return type": func(p *SSAProgram, o []SSAInstruction) {
			p.Functions[0].Result = p.I64
			p.Functions[0].Blocks[0].Return.Value = 2
		},
		"bool entry": func(p *SSAProgram, o []SSAInstruction) {
			p.Functions[0].Result = p.Bool
			p.Functions[0].Blocks[0].Return.Value = 2
		},
	} {
		t.Run(name, func(t *testing.T) {
			q := predicateSSA()
			edit(&q, q.Functions[0].Blocks[0].Instructions)
			if VerifySSA(q) == nil {
				t.Fatal("accepted invalid predicate SSA")
			}
		})
	}
}

func TestSSAVerifyIntegerEntry(t *testing.T) {
	at := Span{File: 1, End: 10}
	b := SSABlock{ID: 5, Origin: at, Instructions: []SSAInstruction{{Op: SSAConstI64, Result: SSAValue{1, 42, at}, Origin: at}}, Return: SSAReturn{1, at}}
	for _, effect := range []EffectKind{EffectPure, Effectful} {
		p := SSAProgram{Entry: 7, I64: 42, Functions: []SSAFunction{{7, effect, 42, []SSABlock{b}, at}}}
		if err := VerifySSA(p); err != nil {
			t.Errorf("effect %v: %v", effect, err)
		}
	}
}
