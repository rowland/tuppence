package compiler

import (
	"github.com/rowland/tuppence/tup/ir"
	"testing"
)

func TestTupleTemplate(t *testing.T) {
	p, d := checkSource(t, `Pair[a: Add, b]: type(first: a, second: b, extra: Word)
Box[a] = type(a)
Add[x] = contract(
 add[x] = fn(x,x) x
)`)
	if len(d.Diagnostics) != 0 || !p.Valid() {
		t.Fatal(d.Formatted)
	}
	id, _ := p.ResolveTypeName(ir.ScopeID(p.PrimaryModule), "Pair")
	typ, ok := p.Types.Find(id)
	if !ok || typ.Template == nil || len(typ.Template.Parameters) != 2 || len(typ.Template.Fields) != 3 || typ.DefaultConstructor.Valid() {
		t.Fatal(p.Dump())
	}
	a, _ := p.Types.Find(typ.Template.Parameters[0])
	if a.Declaration != typ.Declaration || a.Kind != ir.TypeGenericParameter || len(typ.Template.Requirements) != 1 || typ.Template.Fields[0].Type != a.ID {
		t.Fatal(p.Dump())
	}
	for i, t1 := range p.Types {
		if t1.Kind == ir.TypeGenericParameter && t1.Name == "a" && t1.Declaration != a.Declaration {
			p.Types[i].Declaration = a.Declaration
			if p.Valid() {
				t.Fatal("foreign owner")
			}
			return
		}
	}
	t.Fatal("missing Box binder")
}
func TestTupleTemplateErrors(t *testing.T) {
	for _, tc := range []struct{ src, code string }{{"Box[a,a] = type(a)", "TUPLE_PARAMETER_DUPLICATE"}, {"Box[a] = type(b)", "TUPLE_FIELD_TYPE"}, {"Box[a: Missing] = type(a)", "TUPLE_BOUND"}, {"Box[a] = type(x: a, x: a)", "TUPLE_FIELD_NAMES_INVALID"}} {
		p, d := checkSource(t, tc.src)
		if !p.Valid() || len(d.Diagnostics) != 1 || d.Diagnostics[0].Code != tc.code {
			t.Error(tc, d.Formatted)
		}
	}
}
