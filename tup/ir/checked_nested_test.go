package ir

import "testing"

func TestCheckedNestedLocal(t *testing.T) {
	p := buildParsedSignatureTestProgram(t, `Int = type(internal.I64)
identity = fn(n: Int) Int { n }
run = fn() Int {
 a = identity(identity(-42))
 identity(identity(a))
}`)
	b := p.Functions[1].StraightLine
	if !p.Valid() || b == nil || b.Result != 4 || b.Operations[1].Name != "a" || b.Operations[2].Uses[0].Definition != 2 || !b.Operations[0].Plan.Arguments[0].Source.LiteralNegated {
		t.Fatal(p.Dump())
	}
}

func TestCheckedNestedOrder(t *testing.T) {
	p := buildParsedSignatureTestProgram(t, `Int = type(internal.I64)
trace = fx(n: Int) Int { n }
first = fn(a: Int, b: Int) Int { a }
main = fx() _ {
 debug(first(b: trace(9), a: trace(11)))
}
debug = fx(n: Int) Int { n }`)
	b := p.Functions[2].StraightLine
	if !p.Valid() || b == nil || b.Result != 4 {
		t.Fatal(p.Dump())
	}
	ops := b.Operations
	for j, text := range []string{"9", "11"} {
		u := ops[2].Uses[j]
		if ops[j].Effect != Effectful || ops[j].Plan.Arguments[0].Source.IntegerLiteral.Text != text || u.Definition != j+1 || u.Name != "" || u.Origin != ops[j].Origin || ops[2].Plan.Arguments[j].Parameter != 1-j {
			t.Fatal(p.Dump())
		}
	}
	if ops[3].Uses[0].Definition != 3 {
		t.Fatal(p.Dump())
	}
	ops[2].Uses[1].Definition = 1
	if p.Valid() {
		t.Fatal("accepted reused inner effect")
	}
}
