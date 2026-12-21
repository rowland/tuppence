package ir

import "testing"

func TestTypedAliasConsumer(t *testing.T) {
	p, d := buildSelectiveFunctions(t, "lib", "", `Int = type(internal.I64)
id = fn(x: Int) Int { x }
choose = fn(x: Int,y: Int) Int { x }
run = fn(x: Int,y: Int) Int {
 a = id(x)
 b = id(y)
 c = a
 d = b
 choose(c,d)
}`)
	f, _ := functionByName(p, "run")
	if !p.Valid() || len(d.Diagnostics) != 0 || f.StraightLine == nil || len(f.StraightLine.Operations) != 5 {
		t.Fatal(d.Formatted)
	}
	uses := f.StraightLine.Operations[4].Uses
	if len(uses) != 2 || uses[0].Name != "c" || uses[1].Name != "d" {
		t.Fatal(uses)
	}
	uses[0].Name, uses[1].Name = uses[1].Name, uses[0].Name
	uses[0].Definition, uses[1].Definition = uses[1].Definition, uses[0].Definition
	if p.Valid() {
		t.Fatal("accepted swapped alias operands from distinct producers")
	}
}
