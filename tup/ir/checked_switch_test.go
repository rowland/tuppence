package ir

import (
	"strings"
	"testing"
)

func TestSwitchProviderOrder(t *testing.T) {
	const provider = `width[t: Add] = fn(x: t, n: Int) Int { switch sizeof(x) { 8 { n } else { 0 } } }
`
	const consumer = `choose = fn(x: Int) Int { switch x { 1 { width(x,x) } else { x } } }
`
	for _, src := range []string{consumer + provider, provider + consumer} {
		p, fn := ordinarySelection(t, switchProviders+src)
		root, ok := p.SwitchBody(fn.ID, fn.Result)
		if !ok || len(p.Calls) != 1 {
			t.Fatalf("%s: missing switch or call: %v", src, p.Diagnostics)
		}
		target, _ := p.Functions.Find(root.Cases[0].Body.Operations[0].Plan.Function)
		if !target.Generic || target.selection == nil {
			t.Fatal("missing generic provider")
		}
	}
}

func TestOrdinarySwitchRegions(t *testing.T) {
	const src = switchProviders + `choose = fn(x: Int, base: Int) Int {
 switch base { 2, 8 { x + 1 } 10 { switch x { 0 { 4 } else { x } } } else { x - 1 } }
}`
	p, fn := ordinarySelection(t, src)
	root, ok := p.SwitchBody(fn.ID, fn.Result)
	if !ok || root.Result != fn.Result || len(root.Cases) != 2 || root.Subject.Operations[0].Uses[0].Parameter != 2 || root.Else == nil {
		t.Fatal("ordinary switch missing", root)
	}
	first, inner := root.Cases[0], root.Cases[1].Body.Switch
	if len(first.Keys) != 2 || first.Keys[0].Operations[0].Integer.IntegerLiteral.Text != "2" || first.Keys[1].Operations[0].Integer.IntegerLiteral.Text != "8" || len(first.Body.Operations) != 1 || inner == nil || inner.Subject.Operations[0].Uses[0].Parameter != 1 || inner.Equal != root.Equal || inner.Truth != root.Truth || inner.Else.Operations[0].Uses[0].Parameter != 1 {
		t.Fatal(root)
	}
	for _, tc := range []struct {
		op        BodyOperation
		name, src string
	}{{first.Body.Operations[0], "add", "x + 1"}, {root.Else.Operations[0], "sub", "x - 1"}} {
		f, _ := p.Functions.Find(tc.op.Plan.Function)
		d, _ := p.Declarations.Find(f.Declaration)
		if d.Name != tc.name || src[tc.op.Origin.Start:tc.op.Origin.End] != tc.src || tc.op.Uses[0].Parameter != 1 || tc.op.Plan.Arguments[1].Adaptation != AdaptLiteral {
			t.Fatal(tc)
		}
	}
	keys := fn.selection.Cases[0].Keys
	keys[0], keys[1] = keys[1], keys[0]
	if _, ok := p.SwitchBody(fn.ID, fn.Result); ok || p.Valid() {
		t.Fatal("accepted reordered alternatives")
	}
}

func ordinarySelection(t *testing.T, src string) (IndexedProgram, Function) {
	t.Helper()
	p := buildParsedSignatureTestProgram(t, src)
	if !p.Valid() {
		t.Fatal("invalid snapshot", p.Dump())
	}
	for _, fn := range p.Functions {
		d, _ := p.Declarations.Find(fn.Declaration)
		if d.Name == "choose" {
			return p, fn
		}
	}
	t.Fatal("missing declaration")
	return p, Function{}
}

func TestSwitchRegionCallPlans(t *testing.T) {
	const src = switchProviders + `choose = fn(x: Int, base: Int) Int {
 switch bump(base) + 1 { 1, 2 { bump(x) } 3 { bump(x + 2 * 3) } else { 4 * 5 } }
}
bump = fn(n: Int) Int { n }`
	p, fn := ordinarySelection(t, src)
	sw, ok := p.SwitchBody(fn.ID, fn.Result)
	if !ok {
		t.Fatal("missing ordinary call plan")
	}
	subject, first, second := sw.Subject.Operations, sw.Cases[0].Body.Operations, sw.Cases[1].Body.Operations
	if len(subject) != 2 || len(first) != 1 || len(second) != 2 || len(p.Calls) != 5 {
		t.Fatal(subject, first, second, len(p.Calls))
	}
	bump := first[0].Plan.Function
	if !bump.Valid() || subject[0].Plan.Function != bump || second[1].Plan.Function != bump || first[0].Uses[0].Parameter != 1 || subject[0].Uses[0].Parameter != 2 {
		t.Fatal(subject, first, second)
	}
	for _, ops := range [][]BodyOperation{subject, second} {
		if ops[1].Uses[0].Definition != 1 || ops[1].Plan.Arguments[0].Source.FromCall != ops[0].Call {
			t.Fatal(ops)
		}
	}
	folded := second[0].Plan.Arguments[1].Source
	if folded.FoldedSource != "2 * 3" || folded.IntegerLiteral.Text != "6" || sw.Else.Operations[0].Integer.IntegerLiteral.Text != "20" {
		t.Fatal(folded, sw.Else)
	}
	folded.IntegerLiteral.Magnitude[0]++
	first[0].Uses[0].Parameter++
	if !p.Valid() {
		t.Fatal("query mutated original plan")
	}
	fn.selection.Cases[1].Body.Operations[0].Plan.Arguments[1].Source.IntegerLiteral.Magnitude[0]++
	if _, ok := p.SwitchBody(fn.ID, fn.Result); ok || p.Valid() {
		t.Fatal("accepted stale folded operand")
	}
}

func TestSwitchDiagnostics(t *testing.T) {
	const providers = switchProviders + `bump = fn(n: Int) Int { n }
trace = fx(n: Int) Int { n }
choose = fn(x: Int) Int { switch `
	const large = "9223372036854775808"
	for _, tc := range []struct{ body, want string }{
		{"x { 1 { missing } else { 1 / 0 } }", "BODY_UNDEFINED_IDENTIFIER:missing;INTEGER_DIVISION_BY_ZERO:0"},
		{"x { 1 { bump(x) } else { " + large + " } }", "BODY_INTEGER_RANGE:" + large},
		{"absent { 1, " + large + " { switch x { 2 { missing } else { 9223372036854775807 + 1 } } } 3 { x + other } else { 4 / 0 } }", "BODY_UNDEFINED_IDENTIFIER:absent;BODY_INTEGER_RANGE:" + large + ";BODY_UNDEFINED_IDENTIFIER:missing;BODY_INTEGER_RANGE:9223372036854775807 + 1;BODY_UNDEFINED_IDENTIFIER:other;INTEGER_DIVISION_BY_ZERO:0"},
		{"missing(x) { 1 { bump(x) + nope(x) } else { bump(trace(x)) } }", "BODY_CALL_UNRESOLVED:missing(x);BODY_CALL_UNRESOLVED:nope(x);BODY_EFFECT:trace(x)"},
		{"x { 1 { bump(missing(x)) } else { 1 + trace(x) } }", "BODY_CALL_UNRESOLVED:missing(x);BODY_EFFECT:trace(x)"},
		{"x { 1 { bump(1 / 0) } else { other + x } }", "INTEGER_DIVISION_BY_ZERO:0;BODY_UNDEFINED_IDENTIFIER:other"},
		{"x { 1 { bump(x) } else { true?(x) } }", "BODY_CALL_UNRESOLVED:true?(x)"},
		{"x { 1 { bump(x) } else { bump(it) } }", ""},
		{"x { 1 { bump(x) } else { it + x } }", ""},
		{`x { 1 { bump(x) } else { bump("abc") } }`, ""},
		{`x { 1 { bump(x) } else { "abc" + x } }`, ""},
		{"x { 1 { a = x\n a } else { missing } }", ""},
		{"x { 1 { bump(x) } }", ""},
		{"eq?(x,x) { 1 { missing } else { x } }", ""},
		{"x { 1 { bump(eq?(x,x)) } else { x } }", ""},
		{"x { 1 { bump(-x) } else { x } }", ""},
		{"x { 1 { sizeof(x + 1) } else { x } }", ""},
		{"x { 1 { bump(missing) } else { bump(1 / 0 + 2 / 0) } }", "BODY_UNDEFINED_IDENTIFIER:missing;INTEGER_DIVISION_BY_ZERO:0;INTEGER_DIVISION_BY_ZERO:0"},
		{"x { 1 { bump(unknown(2 * 3)) } else { trace(x) + trace(x) } }", "BODY_CALL_UNRESOLVED:unknown(2 * 3);BODY_EFFECT:trace(x);BODY_EFFECT:trace(x)"},
		{"x { 1 { missing(x) + other } else { trace(x) + 1 / 0 } }", "BODY_CALL_UNRESOLVED:missing(x);BODY_UNDEFINED_IDENTIFIER:other;BODY_EFFECT:trace(x);INTEGER_DIVISION_BY_ZERO:0"},
		{"x { 1 { bump(x) } 2, 3..4 { x } else { x } }", ""},
		{"x { 1 { bump(x) } else { switch x { 1 { x } } } }", ""},
	} {
		t.Run(tc.body, func(t *testing.T) {
			src := providers + tc.body + " }"
			p, r := buildSelectiveFunctions(t, "lib", "", src)
			f, found := functionByName(p, "choose")
			var got []string
			for _, diag := range r.Diagnostics {
				at := diag.Origin.Primary
				got = append(got, diag.Code+":"+src[at.Start:at.End])
			}
			if !found || !p.Valid() || strings.Join(got, ";") != tc.want {
				t.Fatalf("got %v; want %s", r.Formatted, tc.want)
			}
			if _, ok := p.SwitchBody(f.ID, f.Result); ok || f.selection != nil || len(p.Calls) != 0 {
				t.Fatal("published failed switch", p.Dump())
			}
			for _, fn := range p.Functions {
				if fn.Storage.Valid() {
					t.Fatal("leaked constructor", fn)
				}
			}
		})
	}
}

func TestSwitchOperandParity(t *testing.T) {
	const providers = switchProviders + `trace = fx(n: Int) Int { n }
choose = fn(x: Int) Int { `
	for _, expr := range []string{"missing + x", "x + missing", "2 * 3 + missing", "x + 1 / 0", "1 / 0 + x", "9223372036854775807 + 1", "trace(x) + 2"} {
		t.Run(expr, func(t *testing.T) {
			var want string
			for _, body := range []string{expr, "switch " + expr + " { 1 { x } else { x } }", "switch x { 1 { " + expr + " } else { x } }"} {
				src := providers + body + " }"
				p, r := buildSelectiveFunctions(t, "lib", "", src)
				if !p.Valid() || len(r.Diagnostics) != 1 {
					t.Fatalf("%s: %v", body, r.Formatted)
				}
				d := r.Diagnostics[0]
				at := d.Origin.Primary
				got := d.Code + ":" + src[at.Start:at.End]
				if want == "" {
					want = got
				} else if got != want || len(p.Calls) != 0 {
					t.Fatalf("%s: got %s, want %s; calls=%d", body, got, want, len(p.Calls))
				}
			}
		})
	}
}

func TestSwitchBodyGenericCalls(t *testing.T) {
	const src = switchProviders + `choose[t: Add] = fn(x: t, n: Int) Int {
 switch sizeof(x) + bump(n) + 1 { 1, 2 { bump(n) } else { 2 + 3 } }
}
bump = fn(n: Int) Int { n }`
	p, fn := switchFunction(t, src)
	sw, ok := p.SwitchBody(fn.ID, fn.Result)
	if !ok || len(sw.Subject.Operations) != 4 || sw.Subject.Operations[0].Sizeof != 1 || sw.Subject.Operations[1].Plan.Function != sw.Cases[0].Body.Operations[0].Plan.Function || sw.Subject.Operations[2].Uses[1].Definition != 2 || sw.Else.Operations[0].Integer.IntegerLiteral.Text != "5" || len(p.Calls) != 4 {
		t.Fatal("generic call regions", sw, p.Dump())
	}
}

func TestSwitchOrdinaryShadowedSizeof(t *testing.T) {
	p, f := ordinarySelection(t, switchProviders+`choose = fn(n: Int) Int {
 switch sizeof(n) + 1 { 0 { sizeof(n) } else { n } }
}
sizeof = fn(n: Int) Int { n }`)
	sw, ok := p.SwitchBody(f.ID, f.Result)
	if !ok {
		t.Fatal("shadowing call not checked")
	}
	for _, op := range []BodyOperation{sw.Subject.Operations[0], sw.Cases[0].Body.Operations[0]} {
		fn, _ := p.Functions.Find(op.Plan.Function)
		d, _ := p.Declarations.Find(fn.Declaration)
		if op.Sizeof != 0 || d.Name != "sizeof" {
			t.Fatal("shadowed builtin", op)
		}
	}
}

func TestSwitchSignatureIsolation(t *testing.T) {
	p, fn := ordinarySelection(t, switchProviders+`choose = fn(x: Int, unused: Bool) Int {
 switch x { 1 { x + 1 } else { x } }
}`)
	if _, ok := p.SwitchBody(fn.ID, fn.Result); ok || len(p.Calls) > 0 || fn.selection != nil {
		t.Fatal("ineligible function leaked a region")
	}
}
