package ir

import "testing"

func TestRejectedLocalReceiverIntegrity(t *testing.T) {
	p, _ := buildSelectiveFunctions(t, "lib", `Int: type(internal.I64)
keep: fn(a: Int) Int { a }
`, `lib = import("lib")
Int = lib.Int
take = fn(n: Int) Int { n }
use = fn(n: Int, m: Int) Int {
 x = lib.keep(n)
 y = lib.keep(m)
 x.take().take(1/0)
}`)
	f, _ := functionByName(p, "use")
	if !p.Valid() || len(p.Diagnostics) != 1 || f.StraightLine != nil || len(p.Calls) != 3 {
		t.Fatal(p.Diagnostics, f.StraightLine, len(p.Calls))
	}
	x, y, read := &p.Calls[0], &p.Calls[1], &p.Calls[2]
	if read.Receiver != "x" || read.receiverToken.producer != x.ID || x.Name != "keep" || y.Name != "keep" {
		t.Fatal(p.Calls)
	}
	read.receiverToken.producer = y.ID
	if p.Valid() {
		t.Error("accepted substituted initializer")
	}
	read.receiverToken.producer = x.ID
	x.ID, y.ID = y.ID, x.ID
	if p.Valid() {
		t.Error("accepted swapped initializer IDs")
	}
}

func TestLocalReceiverIntegrity(t *testing.T) {
	p, _ := buildSelectiveFunctions(t, "lib", `Int: type(internal.I64)
keep: fn(a: Int) Int { a }
`, `lib = import("lib")
Int = lib.Int
take = fn(n: Int, b: Int) Int { n }
use = fn(n: Int) Int {
 x = lib.keep(n)
 y = lib.keep(x)
 x.take(y).take(n)
}`)
	f, _ := functionByName(p, "use")
	b := f.StraightLine
	if !p.Valid() || len(p.Diagnostics) != 0 || b == nil || len(b.Operations) != 4 {
		t.Fatal(p.Diagnostics, b)
	}
	op := &b.Operations[2]
	c, _ := p.findCall(op.Call)
	if c.Receiver != "x" || c.Arguments[0].FromCall.Valid() || op.Uses[0].Definition != 1 {
		t.Fatal(c, op)
	}
	for i := range p.Calls {
		if p.Calls[i].ID == op.Call {
			call := &p.Calls[i]
			call.Receiver = "y"
			call.receiverToken.name = "y"
			op.Uses[0].Name = "y"
			op.Uses[0].Definition = 2
			if p.Valid() {
				t.Fatal("accepted retargeted local receiver")
			}
			return
		}
	}
	t.Fatal("missing call")
}

func TestReceiverIntegrity(t *testing.T) {
	for _, expr := range []string{"(lib.keep(n)).take()", "lib.keep(n).take().missing()", "lib.keep(n).take().take(1/0)"} {
		t.Run(expr, func(t *testing.T) {
			p, _ := buildSelectiveFunctions(t, "lib", `Int: type(internal.I64)
keep: fn(a: Int) Int { a }
`, `lib = import("lib")
Int = lib.Int
take = fn(a: Int) Int { a }
digit = fn(n: Int) Int { `+expr+` }
`)
			if !p.Valid() {
				t.Fatal("invalid snapshot", p.Diagnostics)
			}
			for i, c := range p.Calls {
				if c.CallReceiver && c.Name == "take" {
					p.Calls[i].CallReceiver = false
					if p.Valid() {
						t.Fatal("erased receiver accepted")
					}
					return
				}
			}
			t.Fatal("no receiver")
		})
	}
}

func TestRejectedReceiverIntegrity(t *testing.T) {
	for _, expr := range []string{"n.take().take(1 / 0)", "(n).take().take(1 / 0)"} {
		p, _ := buildSelectiveFunctions(t, "lib", `Int: type(internal.I64)
`, `lib = import("lib")
Int = lib.Int
take = fn(a: Int) Int { a }
digit = fn(n: Int,m: Int) Int { `+expr+` }
`)
		if !p.Valid() || len(p.Diagnostics) != 1 || p.Diagnostics[0].Code != "INTEGER_DIVISION_BY_ZERO" || len(p.Calls) != 1 || p.Calls[0].Receiver != "n" {
			t.Fatal(expr, p.Diagnostics, p.Calls)
		}
		c := &p.Calls[0]
		c.Receiver = "m"
		if p.Valid() {
			t.Error(expr, "substituted receiver accepted")
		}
		c.Receiver = "n"
		c.receiverSpan.Start++
		c.receiverSpan.End++
		if p.Valid() {
			t.Error(expr, "shifted receiver accepted")
		}
	}
}

func TestCarriedReceiverIntegrity(t *testing.T) {
	for _, step := range []string{"x.sub(1)", "x = x.sub(1)\n x.sub(1)"} {
		p := buildParsedSignatureTestProgram(t, loopTypes+`down = fn(x: Int) Int { for x = x; x > 0 { `+step+` } }`)
		f, _ := functionByName(p, "down")
		if !p.Valid() || f.loop == nil {
			t.Fatal("missing loop")
		}
		for i, c := range p.Calls {
			if c.Receiver != "" {
				p.Calls[i].Receiver = ""
				_, ok := p.LoopBody(f.ID, f.Result)
				if ok || p.Valid() {
					t.Error("erased named receiver accepted", step, i)
				}
				p.Calls[i] = c
			}
		}
	}
}
