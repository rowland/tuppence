package ir

import (
	"strings"
	"testing"
)

const mixedLoop = `count = fn(n: Int) Int {
    _, i = for out, j = (array(Byte, 2), n); j > 0 {
        (out, j - 1)
    }
    i
}
`

func TestMixedLoopReservation(t *testing.T) {
	for _, source := range []string{
		mixedLoop,
		strings.Replace(mixedLoop, "array(Byte, 2)", "(array(Byte, 2))", 1),
		"Octet = Byte\n" + strings.Replace(mixedLoop, "Byte", "Octet", 1),
	} {
		p, d := buildSelectiveFunctions(t, "lib", "answer: 1\n", loopIndexTypes+source)
		f, _ := functionByName(p, "count")
		l, ok := p.LoopBody(f.ID, f.Result)
		if !ok || !p.Valid() || len(d.Diagnostics) != 0 || l.Result != 1 || len(p.Calls) != 2 {
			t.Fatal("missing mixed loop", d.Formatted)
		}
		a := l.Initial[0].Operations[0]
		typ, _ := p.findType(a.Result)
		conv, _ := functionByName(p, "int")
		if typ.Kind != TypeArray || typ.FixedLength || typ.Element != conv.Parameters[0].Type ||
			a.Reserve == nil || a.Reserve.Capacity.Text != "2" || !a.Reserve.Capacity.Constructor.Valid() ||
			l.Initial[1].Operations[0].Result != f.Result || l.Step[0].Operations[0].Result != a.Result ||
			l.Step[0].Operations[0].Uses[0].Parameter != 2 || l.Step[1].Operations[0].Uses[0].Parameter != 3 {
			t.Fatal(l)
		}
		a.Reserve.Capacity.Text = "8"
		if !p.Valid() {
			t.Fatal("query aliases reservation")
		}
	}
}

func TestMixedLoopSwap(t *testing.T) {
	src := strings.NewReplacer("_, i", "_, _, i", "out, j =", "aa, bb, j =", "array(Byte, 2)", "array(Byte, 2), array(Byte, 3)", "(out, j - 1)", "(bb, aa, j - 1)").Replace(mixedLoop)
	p, d := buildSelectiveFunctions(t, "lib", "answer: 1\n", loopIndexTypes+src)
	f, _ := functionByName(p, "count")
	l, ok := p.LoopBody(f.ID, f.Result)
	if !ok || !p.Valid() || len(d.Diagnostics) != 0 || l.Step[0].Operations[0].Uses[0].Parameter != 3 || l.Step[1].Operations[0].Uses[0].Parameter != 2 {
		t.Fatal(d.Formatted, l)
	}
	r := &f.loop.Step[0]
	op := &r.Operations[0]
	u := &op.Uses[0]
	if u.Name != "bb" || u.Origin != r.Origin {
		t.Fatal("wrong swap source", u)
	}
	reject := func(what string) {
		t.Helper()
		if p.Valid() {
			t.Errorf("Valid accepted %s", what)
		}
		if _, ok := p.LoopBody(f.ID, f.Result); ok {
			t.Errorf("LoopBody accepted %s", what)
		}
	}
	first, second := &f.loop.Initial[0], &f.loop.Initial[1]
	left, right := &first.Operations[0], &second.Operations[0]
	if left.Result != right.Result || left.Reserve == nil || right.Reserve == nil {
		t.Fatal("expected same-type reservations")
	}
	original := first.Origin
	first.Origin.Start++
	left.Origin = first.Origin
	reject("trimmed reservation start")
	first.Origin = original
	first.Origin.End++
	left.Origin = first.Origin
	reject("extended reservation end")
	first.Origin, left.Origin = original, original
	left.Reserve, right.Reserve = right.Reserve, left.Reserve
	reject("swapped reservation identities")
	left.Reserve, right.Reserve = right.Reserve, left.Reserve

	u.Name, u.Parameter = "aa", 2
	reject("retargeted carry")
	u.Name, u.Parameter = "bb", 3
	u.Origin.Start++
	u.Origin.End++
	op.Origin, r.Origin = u.Origin, u.Origin
	reject("shifted carry span")
}

func TestMixedLoopMismatch(t *testing.T) {
	for _, step := range []string{"(j, j - 1)", "(j - 1, j)", "(out, out)"} {
		src := loopTypes + "Byte = type(internal.U8)\n" + strings.Replace(mixedLoop, "(out, j - 1)", step, 1)
		p, d := buildSelectiveFunctions(t, "lib", "answer: 1\n", src)
		f, ok := functionByName(p, "count")
		if !ok || !p.Valid() || f.loop != nil || len(p.Calls) != 0 || len(d.Diagnostics) != 1 || d.Diagnostics[0].Code != "BODY_LOOP_SHAPE" {
			t.Errorf("%s: %v", step, d.Formatted)
		}
		for _, typ := range p.Types {
			if typ.Kind == TypeArray {
				t.Fatal("leaked reservation")
			}
		}
		for _, fn := range p.Functions {
			if fn.Storage.Valid() {
				t.Fatal("leaked constructor")
			}
		}
	}
}
