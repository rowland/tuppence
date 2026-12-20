package ir

import "testing"

func TestParsedCallResultUFCS(t *testing.T) {
	const library = `Int: type(internal.I64)
Other: type(internal.I64)
keep: fn(a: Int) Int { a }
other: fn(a: Other) Other { a }
`
	for _, tc := range []struct {
		expr, code string
		chain      bool
	}{
		{"lib.keep(n).take(1: lib.keep(n))", "", true},
		{"lib.keep(n).hidden()", "PARSED_CALL_LOCAL_UNSUPPORTED", false},
		{"lib.other(o).take(n)", "PARSED_CALL_ARGS_UNSUPPORTED", false},
		{"lib.keep(n).take(lib.keep(n), 1 / 0)", "INTEGER_DIVISION_BY_ZERO", false},
	} {
		t.Run(tc.expr, func(t *testing.T) {
			p, _ := buildSelectiveFunctions(t, "lib", library, `lib = import("lib")
Int = lib.Int
Other = lib.Other
take = fn(a: Int,b: Int) Int { a }
hidden = fn(a: Int) Int { a }
digit = fn(n: Int, o: Other, hidden: Int) Int { `+tc.expr+` }
`)
			if !p.Valid() || tc.code == "" && len(p.Diagnostics) != 0 || tc.code != "" && (len(p.Diagnostics) != 1 || p.Diagnostics[0].Code != tc.code) {
				t.Fatalf("diagnostics=%v calls=%v", p.Diagnostics, p.Calls)
			}
			if !tc.chain {
				for _, fn := range p.Functions {
					d, _ := p.findDeclaration(fn.Declaration)
					if d.Name == "digit" && fn.StraightLine != nil {
						t.Fatal("published partial receiver evaluation")
					}
				}
				for _, c := range p.Calls {
					if c.Qualifier != "lib" || c.hasReceiver() {
						t.Fatalf("unexpected consumer: %+v", c)
					}
				}
				return
			}
			if len(p.Calls) != 3 {
				t.Fatalf("calls=%v", p.Calls)
			}
			first, second, outer := p.Calls[0], p.Calls[1], &p.Calls[2]
			if first.Qualifier != "lib" || first.hasReceiver() || !outer.CallReceiver || len(outer.Arguments) != 2 || outer.Arguments[0].FromCall != first.ID || outer.Arguments[1].FromCall != second.ID {
				t.Fatalf("calls=%v", p.Calls)
			}
			outer.Arguments[0].FromCall = second.ID
			if p.Valid() {
				t.Fatal("accepted wrong receiver")
			}
			outer.Arguments[0].FromCall = first.ID
			outer.Qualifier = "lib"
			if outer.Valid() {
				t.Fatal("accepted qualified UFCS")
			}
			outer.Qualifier = ""
			outer.Receiver = "n"
			if outer.Valid() {
				t.Fatal("accepted both receiver forms")
			}
			outer.Receiver = ""
			outer.CallReceiver = false
			if p.Valid() {
				t.Fatal("accepted missing receiver marker")
			}
		})
	}
}

func TestTypedUFCSHomeAmbiguity(t *testing.T) {
	p, _ := buildSelectiveFunctions(t, "lib", `Int: type(internal.I64)
Other: type(internal.I64)
pick[Int]: fn(a: Int) Int { a }
pick[Other]: fn(a: Int) Other { internal.add(a.0,a.0) }
`, `lib = import("lib")
Int = lib.Int
pick = fn(a: Int) Int { a }
digit = fn(n: Int) Int { n.pick() }
`)
	if len(p.Diagnostics) != 1 || p.Diagnostics[0].Code != "OVERLOAD_CALL_AMBIGUOUS" || len(p.Calls) != 1 {
		t.Fatalf("diagnostics=%v calls=%v", p.Diagnostics, p.Calls)
	}
	r := p.FindCallCandidatesWithResolution(p.Calls[0])
	if r.OverloadAmbiguity == nil || len(r.Functions) != 2 {
		t.Fatalf("resolution=%+v", r)
	}
	for _, id := range r.Functions {
		fn, _ := p.findFunction(id)
		if fn.Origin.Primary.File != 1 {
			t.Fatalf("lexical fallback: %v", fn.Origin)
		}
	}
}

func TestTypedUFCSSelectiveType(t *testing.T) {
	for _, decl := range []string{"Int: type(internal.I64)", "Word: type(internal.I64)\nInt: Word", "Word: type(internal.I64)\nWide: Word\nInt: Wide"} {
		t.Run(decl, func(t *testing.T) { checkSelectiveReceiver(t, decl) })
	}
}

func checkSelectiveReceiver(t *testing.T, decl string) {
	for _, name := range []string{"Int", "Number"} {
		selection := name
		if name != "Int" {
			selection += ": Int"
		}
		for _, tc := range []struct {
			method string
			file   FileID
		}{{"pick", 1}, {"secret", 2}} {
			t.Run(name+"/"+tc.method, func(t *testing.T) {
				p, _ := buildSelectiveFunctions(t, "lib", decl+`
pick: fn(a: Int, b: Int) Int { a }
secret = fn(a: Int, b: Int) Int { a }
`, `(`+selection+`) = import("lib")
`+tc.method+` = fn(a: `+name+`, b: `+name+`) `+name+` { b }
digit = fn(n: `+name+`, b: `+name+`) `+name+` { n.`+tc.method+`(b) }
`)
				if len(p.Diagnostics) != 0 || len(p.Calls) != 1 || p.Calls[0].Receiver != "n" || !p.Valid() {
					t.Fatalf("calls=%v diagnostics=%v", p.Calls, p.Diagnostics)
				}
				c := p.Calls[0]
				for _, v := range []IndexedProgram{p, p.Query().program} {
					ids := v.FindCallCandidates(c)
					if len(ids) != 1 {
						t.Fatalf("candidates=%v", ids)
					}
					fn, _ := v.findFunction(ids[0])
					if fn.Origin.Primary.File != tc.file {
						t.Errorf("indexed=%t provider=%v want file %d", v.index != nil, fn.Origin, tc.file)
					}
					if _, ok := v.ResolveCallPlan(c, fn.ID); !ok {
						t.Fatal("missing plan")
					}
				}
			})
		}
	}
}

func TestTypedUFCSHiddenFallback(t *testing.T) {
	for _, body := range []string{"fn(n: Int, pick: Int) Int { n.pick() }", "fn(n: Int) Int {\n pick = 10\n n.pick()\n}"} {
		p, _ := buildSelectiveFunctions(t, "lib", `Int: type(internal.I64)
pick: fn(a: Int, b: Int) Int { a }
`, `(Int) = import("lib")
pick = fn(a: Int) Int { a }
digit = `+body+"\n")
		if len(p.Calls) != 0 || len(p.Diagnostics) != 1 || p.Diagnostics[0].Code != "PARSED_CALL_LOCAL_UNSUPPORTED" {
			t.Errorf("%s: calls=%v diagnostics=%v", body, p.Calls, p.Diagnostics)
		}
	}
}

func TestTypedUFCSVisibility(t *testing.T) {
	const library = `Int: type(internal.I64)
pick: fn(a: Int, b: Int) Int { a }
secret = fn(a: Int, b: Int) Int { a }
`
	for _, tc := range []struct {
		expr string
		file FileID
	}{
		{"n.pick(b)", 1}, {"n.secret(b)", 2}, {"lib.pick(n,b)", 1}, {"pick(n,b)", 2},
	} {
		t.Run(tc.expr, func(t *testing.T) {
			p, _ := buildSelectiveFunctions(t, "lib", library, `lib = import("lib")
Int = lib.Int
pick = fn(a: Int, b: Int) Int { b }
secret = fn(a: Int, b: Int) Int { b }
digit = fn(n: Int, b: Int) Int { `+tc.expr+` }
`)
			if len(p.Diagnostics) != 0 || len(p.Calls) != 1 {
				t.Fatalf("calls=%+v diagnostics=%v", p.Calls, p.Diagnostics)
			}
			c := p.Calls[0]
			ids := p.FindCallCandidates(c)
			if len(ids) != 1 || len(c.Arguments) != 2 {
				t.Fatalf("call=%+v candidates=%v", c, ids)
			}
			fn, _ := p.findFunction(ids[0])
			if fn.Origin.Primary.File != tc.file {
				t.Fatalf("provider=%v", fn.Origin)
			}
			if _, ok := p.ResolveCallPlan(c, fn.ID); !ok {
				t.Fatal("missing plan")
			}
			if tc.expr == "n.pick(b)" {
				if c.Receiver != "n" || c.Qualifier != "" {
					t.Fatal("lost receiver")
				}
				p.Calls[0].Receiver = "missing"
				if p.Valid() {
					t.Fatal("accepted forged receiver")
				}
			}
		})
	}
}
