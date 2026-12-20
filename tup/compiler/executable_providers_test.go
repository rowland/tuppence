package compiler

import (
	"testing"

	"github.com/rowland/tuppence/tup/ast"
	"github.com/rowland/tuppence/tup/ir"
)

func TestBinaryProviderEvidence(t *testing.T) {
	p, g := executableFixture(t, map[string]string{"app.tup": `twice = fx(x: Int, y: Int) Int { return internal.add(x.0, x.0) }
main = fx() Int { twice(21, 0) }`})
	var fn ir.Function
	for _, f := range p.Functions {
		d, _ := p.Declarations.Find(f.Declaration)
		if d.Name == "twice" {
			fn = f
		}
	}
	if !fn.ID.Valid() {
		t.Fatal("missing twice")
	}
	var original ir.IntrinsicCall
	for _, call := range p.Intrinsics {
		if call.Owner == fn.ID {
			original = call
			break
		}
	}
	if !original.Owner.Valid() {
		t.Fatal("missing intrinsic")
	}
	lower := func(calls ...ir.IntrinsicCall) (ir.SSAProgram, bool) {
		l := executableLowerer{
			p: p, graph: g, program: ir.SSAProgram{I64: fn.Result},
			done: map[ir.FunctionID]bool{}, emitted: map[*ast.FunctionDeclaration]bool{},
		}
		l.p.Intrinsics = calls
		ok := l.binaryIntrinsic(fn, l.declaration(fn))
		return l.program, ok
	}
	got, ok := lower(original)
	if !ok || len(got.Functions) != 1 {
		t.Fatal("missing selected provider")
	}
	f := got.Functions[0]
	b := f.Blocks[0]
	op := b.Instructions[0]
	if f.ID != fn.ID || f.Effect != fn.Effect || op.Op != ir.SSAAddI64 || op.Origin != original.Origin.Primary || len(op.Args) != 2 || op.Args[0] != b.Parameters[0].ID || op.Args[1] != op.Args[0] {
		t.Fatal(f)
	}
	if got, ok := lower(original, original); ok || len(got.Functions) != 0 {
		t.Error("emitted duplicate intrinsic")
	}
	for _, tc := range []struct {
		name string
		edit func(*ir.IntrinsicCall)
	}{
		{"wrong owner", func(c *ir.IntrinsicCall) { c.Owner = 0 }},
		{"wrong operation", func(c *ir.IntrinsicCall) { c.Signature.Name = "sub" }},
		{"wrong origin", func(c *ir.IntrinsicCall) { c.Origin.Primary.Start++ }},
		{"unused operand", func(c *ir.IntrinsicCall) { c.Operands[2] = 1 }},
		{"wrong projection", func(c *ir.IntrinsicCall) { c.Operands[1] = 1 }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			forged := original
			tc.edit(&forged)
			if got, ok := lower(forged); ok || len(got.Functions) != 0 {
				t.Fatal("emitted forged intrinsic")
			}
		})
	}
}
