package ir

import "testing"

func TestIntegerDefaults(t *testing.T) {
	const src = loopIndexTypes + `produce = fn(a: 10, b: 12) String { "AB" }
relay = fn() String { produce() }
`
	p, d := buildSelectiveFunctions(t, "lib", "answer: 1\n", src)
	relay, _ := functionByName(p, "relay")
	f, _ := functionByName(p, "produce")
	if !p.Valid() || len(d.Diagnostics) != 0 || !p.StringForward(relay.ID) {
		t.Fatal(d.Formatted)
	}
	op := relay.StraightLine.Operations[0]
	args, ok := p.IntegerDefaults(op)
	if !ok || len(args) != 2 || args[0].Source.IntegerLiteral.Text != "10" || args[1].Source.IntegerLiteral.Text != "12" || len(op.Uses) != 0 {
		t.Fatal(args)
	}
	args[0].Source.IntegerLiteral.Magnitude[0] = 0
	again, ok := p.IntegerDefaults(op)
	if !ok || again[0].Source.IntegerLiteral.Magnitude[0] != 10 {
		t.Fatal("shared literal")
	}
	reject := func() {
		t.Helper()
		if _, ok := p.IntegerDefaults(op); ok || p.StringForward(relay.ID) {
			t.Error("accepted stale default")
		}
	}
	a, b := &op.Plan.Defaults[0], &op.Plan.Defaults[1]
	a.Parameter = 2
	reject()
	a.Parameter = 0
	a.Default, b.Default = b.Default, a.Default
	reject()
	f.Parameters[0].Default, f.Parameters[1].Default = a.Default, b.Default
	reject()
	f.Parameters[0].Default, f.Parameters[1].Default = b.Default, a.Default
	a.Default, b.Default = b.Default, a.Default
	def, _ := p.Defaults.Find(a.Default)
	for i := range p.Expressions {
		e := &p.Expressions[i]
		if e.ID != def.Expression {
			continue
		}
		saved := *e
		e.Constructor = 0
		reject()
		*e = saved
		e.InsertedDefault = false
		reject()
		*e = saved
		e.LiteralText = "123"
		reject()
		*e = saved
		e.Scope = 0
		reject()
		*e = saved
	}
	if !p.Valid() || !p.StringForward(relay.ID) {
		t.Fatal("failed to restore defaults")
	}
}
