package compiler

import (
	"testing"

	"github.com/rowland/tuppence/tup/ir"
)

func TestArrayShiftPastInapplicableFunction(t *testing.T) {
	const body = `take = fn(xs: []Byte) Int { 1 }
get = fn(b: Byte) Int {
 shl = fn(x: Byte) Byte { x }
 take(array(Byte, 1) << b)
}`
	for _, decl := range []string{"", "shl = 1\n", "shl = import(\"other\")\n"} {
		t.Run(decl, func(t *testing.T) {
			target := fixture(t, map[string]string{"app.tup": decl + body, "other.tup": "thing: 1"})
			target.PrologPaths = []string{DefaultProlog}
			target.PrologExclusions = target.PrologPaths
			g, err := Load(target)
			if err != nil {
				t.Fatal(err)
			}
			p, d, err := g.Check()
			if err != nil || !p.Valid() {
				t.Fatal(err, d.Formatted)
			}
			calls := primaryCalls(p)
			if decl == "" {
				if len(d.Diagnostics) != 0 || len(calls) != 1 || !calls[0].Arguments[0].Array.Init.Shift.Callee.Valid() {
					t.Fatal("expected core shift", d.Formatted)
				}
			} else if len(d.Diagnostics) != 1 || d.Diagnostics[0].Code != "ARRAY_SHIFT_MISMATCH" || len(calls) != 0 {
				t.Fatalf("expected blocked shift, got %v and %d calls", d.Formatted, len(calls))
			}
		})
	}
}

func TestArrayShiftOverload(t *testing.T) {
	const pre = `Byte = type(internal.U8)
Other = type(internal.U8)
shl = fn(xs: []Byte, b: Byte) []Other { array(Other, 0) }
take = fn(xs: []Other) Int { 1 }
`
	p, d := checkSource(t, pre+`get = fn(b: Byte) Int { take(array(Byte, 1) << b) }`)
	if len(d.Diagnostics) != 0 || !p.Valid() || len(p.Calls) != 1 {
		t.Fatal(d.Formatted, p.Calls)
	}
	arg := p.Calls[0].Arguments[0]
	s := arg.Array.Init.Shift
	f, ok := p.Functions.Find(s.Callee)
	decl, _ := p.Declarations.Find(f.Declaration)
	if !ok || decl.Name != "shl" || f.Result != arg.Type || s.Input == arg.Type {
		t.Fatal(s)
	}
	s.Callee = 0
	if p.Valid() {
		t.Fatal("forged built-in instead of overload")
	}
	p, d = checkSource(t, pre+`wrong = fn(xs: []Byte) Int { 1 }
get = fn(b: Byte) Int { wrong(array(Byte, 1) << b) }`)
	if len(d.Diagnostics) != 1 || d.Diagnostics[0].Code != "ARRAY_TYPE_MISMATCH" || !p.Valid() || len(p.Calls) != 0 {
		t.Fatal(d.Formatted, p.Calls)
	}
}

const byteShiftProvider = `Byte = type(internal.U8)
shl = fn(xs: []Byte, b: Byte) []Byte { xs }
`

func requireByteShift(t *testing.T, p ir.IndexedProgram, s *ir.ArrayShift) {
	t.Helper()
	if s == nil || !s.Callee.Valid() {
		t.Fatal("missing shift provider", s)
	}
	fn, ok := p.Functions.Find(s.Callee)
	decl, _ := p.Declarations.Find(fn.Declaration)
	if !ok || decl.Name != "shl" || s.Operator != decl.Name || len(fn.Parameters) != 2 || fn.Parameters[1].Type != s.Element || fn.Result != s.Result {
		t.Fatalf("wrong shift provider: %+v", s)
	}
	// Separate []Byte annotations need not share a type ID.
	for _, id := range []ir.TypeID{s.Input, fn.Parameters[0].Type, s.Result} {
		a, found := p.Types.Find(id)
		if !found || a.Kind != ir.TypeArray || a.FixedLength || a.Element != s.Element {
			t.Fatal("wrong shift array", a, s)
		}
	}
}

func TestArrayShiftMissingProvider(t *testing.T) {
	for _, op := range []string{"<<", ">>"} {
		t.Run(op, func(t *testing.T) {
			p, d := checkSource(t, `Byte = type(internal.U8)
take = fn(xs: []Byte) Int { 1 }
get = fn(b: Byte) Int { take(array(Byte, 1) `+op+` b) }`)
			if !p.Valid() || len(d.Diagnostics) != 1 || d.Diagnostics[0].Code != "ARRAY_SHIFT_MISMATCH" || len(p.Calls) != 0 {
				t.Fatal(d.Formatted, p.Calls)
			}
		})
	}
}

func TestArrayShiftRollback(t *testing.T) {
	const pre = `Byte = type(internal.U8)
shl[a] = fn(xs: []a, b: a) []a { xs }
take = fn(xs: []Word) Word { 1 }
get = fn(b: Byte) Word { `
	base, report := checkSource(t, pre+`1 }`)
	if !base.Valid() || len(report.Diagnostics) != 0 {
		t.Fatal(report.Formatted)
	}
	p, d := checkSource(t, pre+`take(array(Byte, 1) << b) }`)
	if !p.Valid() || len(d.Diagnostics) != 1 || d.Diagnostics[0].Code != "ARRAY_TYPE_MISMATCH" || len(p.Calls) != 0 || len(p.Types) != len(base.Types) || len(p.Functions) != len(base.Functions) || len(p.Declarations) != len(base.Declarations) {
		t.Fatal(d.Formatted, p.Dump())
	}
}

func TestArrayShiftLinks(t *testing.T) {
	const src = byteShiftProvider + `take = fn(xs: []Byte) Int { 1 }
get = fn(b: Byte, c: Byte) Int {
 acc = array(Byte, 1)
 first = acc << c
 second = first << b
 take(second)
}`
	p, d := checkSource(t, src)
	if len(d.Diagnostics) != 0 || !p.Valid() || len(p.Calls) != 1 {
		t.Fatal(d.Formatted, p.Calls)
	}
	a := p.Calls[0].Arguments[0].Array
	fn, _ := p.Functions.Find(a.Owner)
	l := fn.ArrayLocals
	if len(l) != 3 || l[1].Init.Shift == nil || l[2].Init.Shift == nil || l[1].Init.Shift.Source.Local != l[0].Init.Origin.Primary.Start || l[2].Init.Shift.Source.Local != l[1].Init.Origin.Primary.Start || l[1].Init.Shift.Slot != 1 || a.Local != l[2].Init.Origin.Primary.Start {
		t.Fatal(l, a)
	}
	s := l[1].Init.Shift
	requireByteShift(t, p, s)
	requireByteShift(t, p, l[2].Init.Shift)
	if s.Callee != l[2].Init.Shift.Callee {
		t.Fatal("inconsistent shift providers")
	}
	for name, forge := range map[string]func(){
		"scope":            func() { s.Scope++ },
		"owner":            func() { s.Owner++ },
		"missing callee":   func() { s.Callee = 0 },
		"callee":           func() { s.Callee = fn.ID },
		"name":             func() { s.Parameter = "b" },
		"slot":             func() { s.Slot = 0 },
		"element":          func() { s.Element = fn.Result },
		"input":            func() { s.Input = fn.Result },
		"result":           func() { s.Result = fn.Result },
		"order":            func() { s.Source.Local = l[2].Init.Origin.Primary.Start },
		"self":             func() { s.Source.Local = l[1].Init.Origin.Primary.Start },
		"left":             func() { s.Left = s.Right },
		"overlap":          func() { s.Right.Start = s.Left.Start },
		"dual":             func() { s.Source.Init = &l[0].Init },
		"alias input":      func() { a.Local = l[0].Init.Origin.Primary.Start },
		"missing producer": func() { a.ShiftSite = ir.Span{} },
		"earlier sibling":  func() { l[2].Init.Shift.Source.Local = l[0].Init.Origin.Primary.Start },
	} {
		t.Run(name, func(t *testing.T) {
			old, oldUse, oldLast := *s, *a, *l[2].Init.Shift
			defer func() { *s, *a, *l[2].Init.Shift = old, oldUse, oldLast }()
			forge()
			if p.Valid() {
				t.Fatal("accepted forged shift")
			}
		})
	}
}

func TestArrayShiftShadowedConsumer(t *testing.T) {
	for _, body := range []string{`get = fn(b: Byte, take: Int) Int { take(array(Byte, 1) << b) }`, `get = fn(b: Byte) Int { take = 1
 take(array(Byte, 1) << b) }`} {
		p, d := checkSource(t, byteShiftProvider+`take = fn(xs: []Byte) Int { 1 }
`+body)
		if !p.Valid() || len(d.Diagnostics) != 1 || d.Diagnostics[0].Code != "PARSED_CALL_LOCAL_UNSUPPORTED" || len(p.Calls) != 0 {
			t.Fatal(d.Formatted, p.Calls)
		}
	}
}

func TestArrayShiftReject(t *testing.T) {
	const pre = `Byte = type(internal.U8)
Other = type(internal.U8)
take = fn(xs: []Byte) Int { 1 }
`
	for _, tc := range []struct{ name, body string }{
		{"control", `get = fn(b: Byte) Int { take(array(Byte, 1) << b) }`},
		{"nominal", `get = fn(b: Other) Int { take(array(Byte, 1) << b) }`},
		{"local shadow", `get = fn(b: Byte) Int { shl = 2
 take(array(Byte, 1) << b) }`},
		{"module shadow", `shl = 5
get = fn(b: Byte) Int { take(array(Byte, 1) << b) }`},
		{"outer shadow", `get = fn(b: Byte) Int {
 shl = 5
 nested = fn(c: Byte) Int { take(array(Byte, 1) << c) }
 0
}`},
		{"parameter shadow", `get = fn(b: Byte, shl: Int) Int { take(array(Byte, 1) << b) }`},
		{"bound", `get = fn(b: Other) Int { acc = array(Byte, 1)
 out = acc << b
 take(out) }`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			target := fixture(t, map[string]string{
				"app.tup":      scalarTypes + pre + tc.body,
				"provider.tup": `shl[a]: fn(xs: []a, b: a) []a { xs }`,
			})
			target.PrologPaths = []string{target.ModuleRoots.ProgramRoot + "/provider"}
			target.PrologExclusions = target.PrologPaths
			g, err := Load(target)
			if err != nil {
				t.Fatal(err)
			}
			p, d, err := g.Check()
			if err != nil {
				t.Fatal(err)
			}
			if tc.name == "control" {
				if !p.Valid() || len(d.Diagnostics) != 0 || len(p.Calls) != 1 || !p.Calls[0].Arguments[0].Array.Init.Shift.Callee.Valid() {
					t.Fatal(d.Formatted, p.Calls)
				}
				return
			}
			if !p.Valid() || len(d.Diagnostics) != 1 || d.Diagnostics[0].Code != "ARRAY_SHIFT_MISMATCH" || len(p.Calls) > 0 {
				t.Fatal(d.Formatted, p.Calls)
			}
			for _, fn := range p.Functions {
				if len(fn.ArrayLocals) > 1 || tc.name != "bound" && len(fn.ArrayLocals) > 0 {
					t.Fatal(fn.ArrayLocals)
				}
			}
		})
	}
}

func TestArrayShiftOperand(t *testing.T) {
	for _, tc := range []struct {
		name, source string
		bound        bool
	}{
		{"inline", `get = fn(b: Byte) String { String(array(Byte, 1) << b) }`, false},
		{"bound", `get = fn(b: Byte) String {
 acc = array(Byte, 1)
 out = acc << b
 String(out)
}`, true},
		{"ordinary", `take = fn(xs: []Byte) Int { 1 }
get = fn(b: Byte) Int { take(array(Byte, 1) << b) }`, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			p, d := checkSource(t, byteShiftProvider+"String = type(xs: []Byte)\n"+tc.source)
			if len(d.Diagnostics) != 0 || !p.Valid() || len(p.Calls) != 1 {
				t.Fatal(d.Formatted, p.Valid(), p.Calls)
			}
			c := p.Calls[0]
			a := c.Arguments[0].Array
			if len(p.FindCallCandidates(c)) != 1 || a == nil {
				t.Fatal(c)
			}
			fn, _ := p.Functions.Find(a.Owner)
			if tc.bound {
				if len(fn.ArrayLocals) != 2 || a.Local != fn.ArrayLocals[1].Init.Origin.Primary.Start {
					t.Fatal(a, fn.ArrayLocals)
				}
				requireByteShift(t, p, fn.ArrayLocals[1].Init.Shift)
			} else {
				if a.Init == nil || a.Init.Shift == nil {
					t.Fatal(a)
				}
				s := a.Init.Shift
				requireByteShift(t, p, s)
				if s.Parameter != "b" || s.Source.Init == nil || s.Source.Init.Generator == nil || len(s.Source.Init.Generator.Capacity) != 1 {
					t.Fatal(s)
				}
				s.Source.Init.Generator = nil
				if p.Valid() {
					t.Fatal("missing input generator")
				}
			}
		})
	}
}
