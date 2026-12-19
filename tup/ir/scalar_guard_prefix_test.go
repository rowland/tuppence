package ir

import (
	"strings"
	"testing"
)

const computedGuardTypes = conditionalTypes + `eq? = fn(a: Int, b: Int) Bool { internal.eq?(a.0, b.0) }
sub = fn(a: Int, b: Int) Int { a }
`

func TestScalarGuardPrefixEffects(t *testing.T) {
	const body = `check = fn(x: Int) Int {
 zero = x - x
 if zero == x { return zero }
 x
}`
	for _, tc := range []struct{ from, to, site string }{
		{"sub = fn", "sub = fx", "x - x"},
		{"eq? = fn", "eq? = fx", "zero == x"},
	} {
		types := strings.Replace(computedGuardTypes, tc.from, tc.to, 1)
		for _, result := range []string{"zero", "missing()"} {
			src := types + strings.Replace(body, "return zero", "return "+result, 1)
			p, r := buildSelectiveFunctions(t, "lib", `Word: type(internal.I64)`, src)
			f := p.Functions[4]
			if !p.Valid() || len(r.Diagnostics) != 1 || r.Diagnostics[0].Code != "BODY_EFFECT" || f.Conditional != nil || f.StraightLine != nil || len(p.Calls) != 1 {
				t.Fatalf("%s: %v", src, r.Diagnostics)
			}
			at := r.Diagnostics[0].Origin.Primary
			if src[at.Start:at.End] != tc.site {
				t.Fatal(at)
			}
		}
		p := buildParsedSignatureTestProgram(t, types+strings.Replace(body, "check = fn", "check = fx", 1))
		c := p.Functions[4].Conditional
		if !p.Valid() || c == nil || len(c.Prefix) != 1 || (c.Prefix[0].Effect == Effectful) != (tc.site == "x - x") || (c.Condition.Effect == Effectful) != (tc.site == "zero == x") {
			t.Fatal("missing selected effects")
		}
	}
}

func TestScalarGuardPrefixChain(t *testing.T) {
	const src = computedGuardTypes + `outer = fn() Int {
 sub = fn(a: Int, b: Int) Int { b }
 check = fn(x: Int) Int {
  first = x - x
  other = first - x
  if first < 1 && other == first { return other }
  first
 }
 0
}`
	for name, mutate := range map[string]func(*CheckedConditional){
		"missing":    func(c *CheckedConditional) { c.Prefix = nil },
		"call":       func(c *CheckedConditional) { c.Prefix[0].Call++ },
		"scope":      func(c *CheckedConditional) { c.Scope++ },
		"plan":       func(c *CheckedConditional) { c.Prefix[1].Plan.Function++ },
		"effect":     func(c *CheckedConditional) { c.Prefix[1].Effect = Effectful },
		"result":     func(c *CheckedConditional) { c.Prefix[0].Result++ },
		"definition": func(c *CheckedConditional) { c.Prefix[0].Definition.File++ },
		"order":      func(c *CheckedConditional) { c.Prefix[0], c.Prefix[1] = c.Prefix[1], c.Prefix[0] },
		"self":       func(c *CheckedConditional) { c.Prefix[1].Uses[0].Definition = 2 },
		"left":       func(c *CheckedConditional) { c.Condition.Uses[0].Definition = 2 },
		"right":      func(c *CheckedConditional) { c.Right.Uses[1].Definition = 3 },
		"return":     func(c *CheckedConditional) { c.True.Uses[0].Definition = 1 },
		"tail":       func(c *CheckedConditional) { c.False.Uses[0].Parameter = 1 },
	} {
		t.Run(name, func(t *testing.T) {
			p := buildParsedSignatureTestProgram(t, src)
			var local FunctionID
			var c *CheckedConditional
			for _, f := range p.Functions {
				d, _ := p.Declarations.Find(f.Declaration)
				if d.Name == "sub" && d.Scope != 1 {
					local = f.ID
				}
				if d.Name == "check" {
					c = f.Conditional
				}
			}
			if !p.Valid() || local == 0 || c == nil || len(c.Prefix) != 2 || c.Right == nil ||
				c.Prefix[0].Plan.Function != local ||
				c.Prefix[1].Plan.Function != local ||
				c.Prefix[1].Uses[0].Definition != 1 || c.Condition.Uses[0].Definition != 1 ||
				c.Right.Uses[0].Definition != 2 ||
				c.Right.Uses[1].Definition != 1 ||
				c.True.Uses[0].Definition != 2 || c.False.Uses[0].Definition != 1 {
				t.Fatal("incorrect lexical plan or definition links")
			}
			mutate(c)
			if p.Valid() {
				t.Fatal("accepted corrupt prefix")
			}
		})
	}
}

func TestScalarGuardPrefixUnsupported(t *testing.T) {
	for _, body := range []string{
		"y = mut sub(x,x); if y<x{return y};x",
		"y = 0; if y<x{return y};x",
		"y = x - x; if y<x{1}else{0}",
		"y = x - x; if y<x{return y};missing",
		"y = x - x; if y<x{return y};return x",
		"y = x - x; if y<x{return y};if y<x{return missing};x",
		"y = x - x; if y<x{return y};z = x - x;z",
		"x = x - x; if x<x{return x};x",
		"y = x - x; y = x - x; if y<x{return y};x",
		"sub = x - x; y = sub - x; if y<x{return y};sub",
		"sub(x,x); y = x - x; if y<x{return y};x",
		"touch(x); y = x - x; if y<x{return y};x",
		"y = missing(x); if y<x{return y};x",
		"y = other(x); if x<x{return x};y",
	} {
		p, _ := buildSelectiveFunctions(t, "lib", `Word: type(internal.I64)`, computedGuardTypes+`Other = type(internal.I64)
other = fn(x: Int) Other { 1 }
check = fx(x: Int) Int {`+body+`}
touch = fx(x: Int) Int { x }`)
		f := p.Functions[5]
		if !p.Valid() || f.Conditional != nil || f.StraightLine != nil && (len(f.StraightLine.Operations) != 0 || !f.StraightLine.Unsupported.Valid()) {
			t.Errorf("published partial guard: %s", body)
		}
	}
}

func TestScalarGuardPrefix(t *testing.T) {
	p := buildParsedSignatureTestProgram(t, computedGuardTypes+`check = fn(x: Int) Int {
 zero = x - x
 if x == zero { return 1 }
 0
}`)
	f := p.Functions[4]
	if !p.Valid() || f.Conditional == nil || f.StraightLine != nil || len(p.Calls) != 2 || f.Conditional.Condition.Uses[1].Definition != 1 || !strings.Contains(p.Dump(), "define=zero@") {
		t.Fatal(p.Dump())
	}
}
