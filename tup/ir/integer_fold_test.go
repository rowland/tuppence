package ir

import "testing"

func TestFoldBodyRejectsCallMetadata(t *testing.T) {
	p := buildParsedSignatureTestProgram(t, `Int = type(internal.I64)
foo = fn() Int { 6 * 7 }`)
	if !p.Valid() {
		t.Fatal(p.Dump())
	}
	a := p.Functions[0].StraightLine.Operations[0].Integer
	original := *a
	for name, forge := range map[string]func(){
		"name":      func() { a.Name = "forged" },
		"ordinal":   func() { a.Ordinal = new(int) },
		"ambiguous": func() { a.LiteralAmbiguous = true },
		"range":     func() { a.LiteralOutOfIntegerRange = true },
	} {
		forge()
		if p.Valid() {
			t.Errorf("accepted forged %s on folded body", name)
		}
		*a = original
	}
}

func TestFoldReads(t *testing.T) {
	p := buildParsedSignatureTestProgram(t, `Word = type(internal.I64)
show = fx(n: Word) Word { n }
run = fx() Word {
 x = -6
 y = x * x
 show(y)
 show(y)
 show((x + x) * -y)
 y + x
}`)
	b := p.Functions[1].StraightLine
	if !p.Valid() || b == nil || b.Result != 6 || len(p.Calls) != 3 {
		t.Fatal(p.Dump())
	}
	a := p.Calls[0].Arguments[0]
	links := p.Calls[0].LocalTemplates
	p.Calls[0].LocalTemplates = nil
	if p.Valid() {
		t.Error("accepted missing initializer link")
	}
	p.Calls[0].LocalTemplates = links
	other := p.Calls[2]
	other.Arguments = []CallArgument{a}
	if other.Valid() {
		t.Error("accepted transplant as inline argument")
	}
	plan := b.Operations[2].Plan.Arguments[0].Source
	if a.fold == nil || len(a.fold.reads) != 2 || a.fold.reads[0].Use == a.fold.reads[1].Use || a.fold.reads[0].Definition != b.Operations[0].Definition || a.fold.reads[0].Value != "-6" || p.Calls[2].Arguments[0].IntegerLiteral.Text != "432" || b.Operations[5].Integer.IntegerLiteral.Text != "30" {
		t.Fatal(p.Dump())
	}
	for _, other := range []CallArgument{plan, p.Calls[1].Arguments[0], *b.Operations[1].Integer} {
		if a.IntegerLiteral == other.IntegerLiteral || &a.IntegerLiteral.Magnitude[0] == &other.IntegerLiteral.Magnitude[0] || &a.fold.reads[0] == &other.fold.reads[0] {
			t.Fatal("shared mutable evidence")
		}
	}
	// A different, independently valid definition must invalidate every dependent fold.
	b.Operations[0].Integer.LiteralNegated = false
	if p.Valid() {
		t.Error("accepted stale dependency")
	}
	b.Operations[0].Integer.LiteralNegated = true
	r := &b.Operations[5].Integer.fold.reads[0]
	original := *r
	for _, change := range []func(){func() { r.Name = "x" }, func() { r.Owner++ }, func() { r.Definition.Start++ }, func() { r.Initializer.End++ }, func() { r.Use.Start++ }, func() { r.Value = "0" }} {
		change()
		if p.Valid() {
			t.Errorf("accepted forged edge %+v", *r)
		}
		*r = original
	}
	if n := testing.AllocsPerRun(10, func() {
		if !a.Valid() {
			t.Fatal("invalid fold")
		}
	}); n != 0 {
		t.Errorf("fold validation allocated %v times", n)
	}
}
