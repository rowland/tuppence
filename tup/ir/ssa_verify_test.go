package ir

import (
	"strings"
	"testing"
)

func TestSSAVerify(t *testing.T) {
	at := Span{File: 1, End: 15}
	v := func(id SSAValueID) SSAValue { return SSAValue{id, 42, at} }
	sample := func() SSAProgram {
		b := SSABlock{ID: 1, Origin: at, Return: SSAReturn{Origin: at}, Instructions: []SSAInstruction{
			{Op: SSAConstI64, Result: v(1), Integer: -7, Origin: at},
			{Op: SSACall, Result: v(2), Callee: 3, Args: []SSAValueID{1}, Origin: at},
			{Op: SSAPrintI64Line, Args: []SSAValueID{2}, Origin: at},
		}}
		id := SSABlock{ID: 1, Origin: at, Parameters: []SSAValue{v(1)}, Return: SSAReturn{1, at}}
		return SSAProgram{Entry: 7, I64: 42, Functions: []SSAFunction{{7, Effectful, 0, []SSABlock{b}, at}, {3, EffectPure, 42, []SSABlock{id}, at}}}
	}
	p := sample()
	for _, opcode := range []SSAOpcode{SSAAddI64, SSASubI64, SSAMulI64, SSADivI64, SSAModI64} {
		sig, ok := opcode.ArithmeticSignature()
		if !ok || sig.ArithmeticOpcode() != opcode {
			t.Fatalf("invalid arithmetic mapping: %d", opcode)
		}
		checked := sig
		checked.Checked = true
		mixed := sig
		mixed.Inputs[1] = StorageU64
		if checked.ArithmeticOpcode() != 0 || mixed.ArithmeticOpcode() != 0 {
			t.Fatal("accepted incompatible intrinsic")
		}
		t.Run(sig.Name, func(t *testing.T) {
			q := sample()
			op := &q.Functions[0].Blocks[0].Instructions[1]
			*op = SSAInstruction{Op: opcode, Result: v(2), Args: []SSAValueID{1, 1}, Origin: at}
			if err := VerifySSA(q); err != nil {
				t.Fatal(err)
			}
			good := *op
			for name, edit := range map[string]func(){
				"callee":  func() { op.Callee = 3 },
				"payload": func() { op.Integer = 7 },
				"arity":   func() { op.Args = op.Args[:1] },
				"self":    func() { op.Args = []SSAValueID{1, 2} },
				"result":  func() { op.Result = SSAValue{} },
			} {
				*op = good
				edit()
				if VerifySSA(q) == nil {
					t.Errorf("accepted invalid %s", name)
				}
			}
		})
	}
	before := p.Dump()
	if err := VerifySSA(p); err != nil {
		t.Fatal(err)
	}
	if before != sample().Dump() || before != p.Dump() || !strings.Contains(before, `"Integer": -7`) {
		t.Fatal(before)
	}
	for _, tc := range []struct {
		name string
		edit func(*SSAFunction, *SSABlock, []SSAInstruction)
	}{
		{"duplicate", func(f *SSAFunction, b *SSABlock, o []SSAInstruction) { f.ID = 7 }},
		{"zero block", func(f *SSAFunction, b *SSABlock, o []SSAInstruction) { b.ID = 0 }},
		{"no block", func(f *SSAFunction, b *SSABlock, o []SSAInstruction) { f.Blocks = nil }},
		{"missing return", func(f *SSAFunction, b *SSABlock, o []SSAInstruction) { b.Return = SSAReturn{} }},
		{"foreign return", func(f *SSAFunction, b *SSABlock, o []SSAInstruction) { f.Blocks[0].Return.Value = 2 }},
		{"parameter type", func(f *SSAFunction, b *SSABlock, o []SSAInstruction) { f.Blocks[0].Parameters[0].Type = 99 }},
		{"duplicate result", func(f *SSAFunction, b *SSABlock, o []SSAInstruction) { o[1].Result.ID = 1 }},
		{"self use", func(f *SSAFunction, b *SSABlock, o []SSAInstruction) { o[1].Args[0] = 2 }},
		{"missing argument", func(f *SSAFunction, b *SSABlock, o []SSAInstruction) { o[1].Args = nil }},
		{"missing target", func(f *SSAFunction, b *SSABlock, o []SSAInstruction) { o[1].Callee = 8 }},
		{"foreign span", func(f *SSAFunction, b *SSABlock, o []SSAInstruction) { o[0].Result.Origin.File++ }},
		{"empty span", func(f *SSAFunction, b *SSABlock, o []SSAInstruction) { o[2].Origin.End = 0 }},
		{"print result", func(f *SSAFunction, b *SSABlock, o []SSAInstruction) { o[2].Result = v(3) }},
		{"pure output", func(f *SSAFunction, b *SSABlock, o []SSAInstruction) {
			f.Blocks[0].Instructions = []SSAInstruction{{Op: SSAPrintI64Line, Args: []SSAValueID{1}, Origin: at}}
		}},
		{"extra payload", func(f *SSAFunction, b *SSABlock, o []SSAInstruction) { o[1].Integer = 1 }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			p := sample()
			b := &p.Functions[0].Blocks[0]
			tc.edit(&p.Functions[1], b, b.Instructions)
			if VerifySSA(p) == nil {
				t.Fatal("accepted invalid SSA")
			}
		})
	}
}

func TestSSAEmptyEntry(t *testing.T) {
	at := Span{File: 1, End: 10}
	b := SSABlock{ID: 1, Origin: at, Return: SSAReturn{Origin: at}}
	p := SSAProgram{Entry: 7, Functions: []SSAFunction{{7, Effectful, 0, []SSABlock{b}, at}}}
	if err := VerifySSA(p); err != nil {
		t.Fatal(err)
	}
	block := &p.Functions[0].Blocks[0]
	block.Instructions = []SSAInstruction{{Op: SSAConstI64, Result: SSAValue{ID: 1, Origin: at}, Origin: at}}
	if VerifySSA(p) == nil {
		t.Fatal("accepted untyped integer data")
	}
	p.I64, block.Instructions[0].Result.Type, block.Return.Value = 42, 42, 1
	if VerifySSA(p) == nil {
		t.Fatal("accepted data return from status-only entry")
	}
}

func TestSSAIntEntry(t *testing.T) {
	at := Span{File: 1, End: 10}
	v := SSAValue{1, 42, at}
	b := SSABlock{ID: 1, Origin: at, Instructions: []SSAInstruction{{Op: SSAConstI64, Result: v, Origin: at}}, Return: SSAReturn{1, at}}
	p := SSAProgram{Entry: 7, I64: 42, Functions: []SSAFunction{{7, EffectPure, 42, []SSABlock{b}, at}}}
	for _, effect := range []EffectKind{EffectPure, Effectful} {
		f := &p.Functions[0]
		f.Effect = effect
		f.Blocks[0] = b
		if err := VerifySSA(p); err != nil {
			t.Fatal(err)
		}
		f.Blocks[0].Parameters = []SSAValue{{2, 42, at}}
		if VerifySSA(p) == nil {
			t.Error("accepted entry parameter")
		}
		f.Blocks[0] = b
		f.Blocks[0].Return.Value = 0
		if VerifySSA(p) == nil {
			t.Error("accepted missing Int return")
		}
	}
	f := &p.Functions[0]
	f.Blocks[0] = b
	f.Result = 99
	if VerifySSA(p) == nil {
		t.Error("accepted foreign result type")
	}
	f.Result = 0
	f.Effect = EffectPure
	f.Blocks[0].Return.Value = 0
	if VerifySSA(p) == nil {
		t.Error("accepted status-only pure entry")
	}
}
