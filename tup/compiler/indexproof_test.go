package compiler

import "testing"

func TestCheckedIndexProlog(t *testing.T) {
	p := checkPrologBody(t, bodyFixture(t, "indexproof"), false)
	for _, fn := range p.Functions {
		d, _ := p.Declarations.Find(fn.Declaration)
		if d.Name == "get" && fn.StraightLine != nil && fn.StraightLine.Result == 3 {
			b := fn.StraightLine
			byteID, ok := p.ResolveTypeName(b.Scope, "Byte")
			text, read, convert := b.Operations[0], b.Operations[1], b.Operations[2]
			if !ok || text.StringLiteral == nil || text.StringLiteral.Value != "0123456789ABCDEF" || read.Index == nil || read.Result != byteID ||
				convert.Uses[0].Definition != 2 || convert.Plan.Arguments[0].Source.Type != byteID || convert.Result != fn.Result {
				t.Fatal("missing string, success payload or conversion edge")
			}
			fallback := read.Index.Fallback
			if fallback.Result != fn.Result || !fallback.Integer.LiteralNegated || fallback.Integer.IntegerLiteral.Text != "1" {
				t.Fatal("wrong fallback", fallback)
			}
			return
		}
	}
	t.Fatal("missing checked index body")
}
