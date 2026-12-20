package ir

import "testing"

func TestStringLoopGeneratedConstructorOrigins(t *testing.T) {
	for _, tc := range []struct {
		name  string
		forge func(owner, typ, decl, fn *Origin, other Origin)
	}{
		{"missing declaration", func(_, _, d, _ *Origin, _ Origin) { *d = Origin{} }},
		{"unrelated declaration", func(_, _, d, _ *Origin, other Origin) { *d = other }},
		{"unrelated function", func(_, _, _, f *Origin, other Origin) { *f = other }},
		{"function file", func(_, _, _, f *Origin, _ Origin) { f.Primary.File = 999 }},
		{"declaration derivation", func(_, _, d, _ *Origin, _ Origin) { d.DerivedFrom = []OriginID{1} }},
		{"function derivation", func(_, _, _, f *Origin, _ Origin) { f.DerivedFrom = []OriginID{1} }},
		{"matching impostors", func(_, _, d, f *Origin, other Origin) { *d, *f = other, other }},
		{"owner only", func(o, _, _, _ *Origin, other Origin) { *o = other }},
		{"moved tuple", func(_, typ, d, f *Origin, other Origin) { *typ, *d, *f = other, other, other }},
		{"owner starts at tuple", func(o, typ, _, _ *Origin, _ Origin) { o.Primary.Start = typ.Primary.Start }},
		{"stale alias span", func(_, typ, d, f *Origin, _ Origin) {
			typ.Primary.Start++
			*d, *f = *typ, *typ
		}},
		{"owner file", func(o, _, _, _ *Origin, _ Origin) { o.Primary.File = 999 }},
		{"unowned file", func(o, typ, d, f *Origin, _ Origin) {
			for _, origin := range []*Origin{o, typ, d, f} {
				origin.Primary.File = 999
			}
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			p, diagnostics := buildSelectiveFunctions(t, "lib", "answer: 1\n", loopIndexTypes+forwardCopy)
			f, ok := functionByName(p, "copy")
			if !ok || len(diagnostics.Diagnostics) != 0 || !p.Valid() {
				t.Fatalf("invalid fixture: %v", diagnostics.Formatted)
			}
			integer := f.Parameters[0].Type
			if _, ok := p.LoopBody(f.ID, integer); !ok {
				t.Fatal("missing loop")
			}
			typ := &p.Types[typTableIndex(p.Types, f.Result)]
			owner, _ := p.typeDeclaration(*typ)
			var o, d, fn *Origin
			for i := range p.Declarations {
				switch p.Declarations[i].ID {
				case owner.ID:
					o = &p.Declarations[i].Origin
				case typ.DefaultConstructor:
					d = &p.Declarations[i].Origin
				}
			}
			for i := range p.Functions {
				if p.Functions[i].ID == f.loop.Construction.Function {
					fn = &p.Functions[i].Origin
				}
			}
			tc.forge(o, &typ.Origin, d, fn, f.Origin)
			if _, ok := p.LoopBody(f.ID, integer); ok {
				t.Error("LoopBody accepted forgery")
			}
			if p.Valid() {
				t.Error("Valid accepted forgery")
			}
		})
	}
}

func TestStringLoopConstructorAndIndexProvenance(t *testing.T) {
	for _, tc := range []struct {
		name  string
		forge func(*Function, *CheckedLoop)
	}{
		{"rest", func(c *Function, _ *CheckedLoop) {
			c.Parameters[0].Rest = true
			c.Parameters[0].RestArray = c.Parameters[0].Type
		}},
		{"rest array only", func(c *Function, _ *CheckedLoop) { c.Parameters[0].RestArray = c.Parameters[0].Type }},
		{"body constructor", func(c *Function, l *CheckedLoop) { c.BodyConstructor = l.owner }},
		{"body call", func(c *Function, _ *CheckedLoop) { c.BodyCall = 1 }},
		{"straight line", func(c *Function, _ *CheckedLoop) { c.StraightLine = &CheckedBody{} }},
		{"array tail", func(c *Function, _ *CheckedLoop) { c.ArrayTail = c.Result }},
		{"origin", func(c *Function, _ *CheckedLoop) { c.Origin = Origin{} }},
		{"access", func(_ *Function, l *CheckedLoop) { l.Locals[1].Value.Operations[0].Index.Access.End++ }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			p, d := buildSelectiveFunctions(t, "lib", "answer: 1\n", loopIndexTypes+forwardCopy)
			f, ok := functionByName(p, "copy")
			if !ok || len(d.Diagnostics) != 0 || !p.Valid() {
				t.Fatalf("invalid fixture: %v", d.Formatted)
			}
			integer := f.Parameters[0].Type
			if _, ok := p.LoopBody(f.ID, integer); !ok {
				t.Fatal("missing loop")
			}
			for i := range p.Functions {
				c := &p.Functions[i]
				if c.ID != f.loop.Construction.Function {
					continue
				}
				tc.forge(c, f.loop)
				if _, ok := p.LoopBody(f.ID, integer); ok {
					t.Error("LoopBody accepted forgery")
				}
				if p.Valid() {
					t.Error("Valid accepted forgery")
				}
				return
			}
			t.Fatal("missing constructor")
		})
	}
}
