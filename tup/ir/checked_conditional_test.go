package ir

import (
	"strings"
	"testing"
)

const conditionalTypes = `Int = type(internal.I64)
@bool
Bool = type(internal.BOOL)
true? = fn(b: Bool) Bool { b }
lt? = fn(a: Int, b: Int) Bool { internal.lt?(a.0, b.0) }
`

func TestInequalityEvidence(t *testing.T) {
	const src = conditionalTypes + `eq? = fn(a: Int, b: Int) Bool { internal.eq?(a.0, b.0) }
choose = fn(n: Int) Int { if n != 0 || n < 1 { 1 } else { 2 } }
saved = fn(n: Int) Int { different = n != 0; if different {1} else {2} }`
	p := buildParsedSignatureTestProgram(t, src)
	if !p.Valid() || len(p.Diagnostics) != 0 || strings.Count(p.Dump(), " invert=true") != 2 {
		t.Fatal(p.Dump())
	}
	c := p.Functions[3].Conditional
	b := p.Functions[4].StraightLine
	if c == nil || c.Right == nil || b == nil || len(b.Operations) != 2 || b.Operations[1].Choice == nil ||
		!c.Condition.InvertsEquality() || !b.Operations[0].InvertsEquality() || c.Right.InvertsEquality() ||
		c.Condition.Plan.Function != p.Functions[2].ID || b.Operations[0].Plan.Function != p.Functions[2].ID {
		t.Fatal(p.Dump())
	}
	for name, op := range map[string]*BodyOperation{
		"wrong call": &c.Condition, "ordering": c.Right, "literal": &c.True,
		"choice": &b.Operations[1], "arm": &b.Operations[1].Choice.False,
	} {
		before := op.inverted
		op.inverted = c.Right.Call
		if p.Valid() {
			t.Errorf("accepted invalid inversion on %s", name)
		}
		op.inverted = before
	}
}

func TestCheckedConditional(t *testing.T) {
	const src = conditionalTypes + `choose = fn(n: Int) Int { if n < 0 { 1 } else { 2 } }`
	p := buildParsedSignatureTestProgram(t, src)
	if !p.Valid() || len(p.Diagnostics) != 0 || !strings.Contains(p.Dump(), "checked_conditional owner=") {
		t.Fatal(p.Dump())
	}
	c := p.Functions[2].Conditional
	if c == nil || c.Condition.Plan.Function != p.Functions[1].ID || c.Truth.Predicate != p.Functions[0].ID || c.Condition.Uses[0].Parameter != 1 || c.Condition.Plan.Arguments[1].Storage != StorageI64 || c.True.Integer.IntegerLiteral.Text != "1" || c.False.Integer.IntegerLiteral.Text != "2" {
		t.Fatal(p.Dump())
	}
	for s, w := range map[Span]string{c.Origin: "if n < 0 { 1 } else { 2 }", c.Condition.Origin: "n < 0", c.True.Origin: "1", c.False.Origin: "2"} {
		if src[s.Start:s.End] != w {
			t.Errorf("%v want %s", s, w)
		}
	}
}

func TestEqualityNeedsTwoOperatorBytes(t *testing.T) {
	p := buildParsedSignatureTestProgram(t, conditionalTypes+`eq? = fn(a: Int, b: Int) Bool { internal.eq?(a.0, b.0) }
choose = fn(n: Int) Int { if n==0 { 1 } else { n } }`)
	c := p.Functions[3].Conditional
	if c == nil || !p.Valid() {
		t.Fatal(p.Dump())
	}
	c.Condition.Uses[1].Origin.Start--
	if p.Valid() {
		t.Fatal("accepted a single byte for ==")
	}
}

func TestCheckedConditionalTruthBody(t *testing.T) {
	p := buildParsedSignatureTestProgram(t, conditionalTypes+`choose = fn(n: Int) Int { if n < 0 { 1 } else { n } }`)
	c := p.Functions[2].Conditional
	target, ok := p.findFunction(c.Truth.Predicate)
	if !ok || target.StraightLine == nil || target.StraightLine.Result != 1 || target.StraightLine.Operations[0].Uses[0].Parameter != 1 || !p.Valid() {
		t.Fatal("missing checked Bool identity")
	}
	op := &target.StraightLine.Operations[0]
	op.Integer = c.True.Integer
	op.Uses = nil
	if p.Valid() {
		t.Fatal("accepted an integer as Bool")
	}
}

func TestCheckedConditionalShadow(t *testing.T) {
	for _, result := range []string{"Bool", "Int"} {
		body := "internal.lt?(y.0, x.0)"
		if result == "Int" {
			body = "x"
		}
		src := conditionalTypes + `outer = fn() Int {
 lt? = fn(x: Int, y: Int) ` + result + ` { ` + body + ` }
 choose = fn(n: Int) Int { if n < 0 { n } else { -1 } }
 0
}`
		p := buildParsedSignatureTestProgram(t, src)
		var local FunctionID
		var c *CheckedConditional
		for _, fn := range p.Functions {
			d, _ := p.Declarations.Find(fn.Declaration)
			if d.Name == "lt?" && d.Scope != 1 {
				local = fn.ID
			}
			if d.Name == "choose" {
				c = fn.Conditional
			}
		}
		if !p.Valid() || local == 0 {
			t.Fatal(p.Dump())
		}
		if result == "Bool" && (c == nil || c.Condition.Plan.Function != local) {
			t.Fatal("ignored lexical lt?")
		}
		if result == "Int" && (c != nil || len(p.Calls) != 0) {
			t.Fatal("published unsupported shadow")
		}
	}
}

func TestCheckedConditionalUnsupported(t *testing.T) {
	for _, src := range []string{
		conditionalTypes + `Other = type(internal.I64)
choose = fn(n: Int) Other { if n < 0 { 1 } else { 2 } }`,
		conditionalTypes + `choose = fn(n: Int) Int { if n < 0 { 1 } else { missing() } }`,
		conditionalTypes + `choose = fn(n: Int) Int { if n < 0 { 1 } }`,
		conditionalTypes + `choose = fn(n: Int) Int { if n < 0 { 1 } else if n < 1 { 2 } else { 3 } }`,
		conditionalTypes + `choose = fn(n: Int) Int { if n < 0 { 9223372036854775808 } else { 3 } }`,
	} {
		p := buildParsedSignatureTestProgram(t, src)
		f := p.Functions[2]
		if !p.Valid() || f.Conditional != nil || f.StraightLine != nil || len(p.Calls) != 0 {
			t.Errorf("published unsupported conditional: %s", src)
		}
	}
}

func TestCheckedConditionalRejectedArmEffect(t *testing.T) {
	for name, body := range map[string]string{
		"unsupported": `Int { if n<0 { n } else { missing() } }`,
		"range":       `Int { if n<0 { 9223372036854775808 } else { n } }`,
		"nominal":     `Other { if n<0 { 1 } else { 2 } }`,
	} {
		t.Run(name, func(t *testing.T) {
			src := strings.Replace(conditionalTypes, "lt? = fn", "lt? = fx", 1) + `Other = type(internal.I64)
choose = fn(n: Int) ` + body
			p, r := buildSelectiveFunctions(t, "lib", `Word: type(internal.I64)`, src)
			if !p.Valid() || len(p.Calls) != 0 || len(p.Functions) != 3 || p.Functions[2].Conditional != nil || p.Functions[2].StraightLine != nil {
				t.Fatal(p.Dump())
			}
			if len(r.Diagnostics) != 1 || r.Diagnostics[0].Code != "BODY_EFFECT" {
				t.Fatalf("want BODY_EFFECT, got %v", r.Diagnostics)
			}
			if at := r.Diagnostics[0].Origin.Primary; src[at.Start:at.End] != "n<0" {
				t.Fatalf("wrong comparison span: %v", at)
			}
		})
	}
}

func TestCheckedConditionalCallOrder(t *testing.T) {
	p := buildParsedSignatureTestProgram(t, conditionalTypes+`choose = fn(n: Int) Int { if n < 1 { n } else { -1 } }
other = fn(n: Int) Int { if n < 2 { 1 } else { n } }`)
	if len(p.Calls) != 2 || p.Functions[2].Conditional.Condition.Call != p.Calls[0].ID || p.Functions[3].Conditional.Condition.Call != p.Calls[1].ID {
		t.Fatal("wrong recorded calls")
	}
	p.Calls[0], p.Calls[1] = p.Calls[1], p.Calls[0]
	if !p.Valid() {
		t.Fatal("global call order changed local schedule")
	}
	c := p.Functions[2].Conditional
	c.Origin.Start = c.Condition.Origin.Start
	if p.Valid() {
		t.Fatal("condition consumed if keyword")
	}
}

func TestCheckedConditionalSyntaxGaps(t *testing.T) {
	const src = conditionalTypes + `choose = fn(n: Int) Int { if n<0{n}else{n} }`
	for name, mutate := range map[string]func(*CheckedConditional){
		"if":   func(c *CheckedConditional) { c.Origin.Start++ },
		"less": func(c *CheckedConditional) { c.Condition.Uses[1].Origin.Start-- },
		"else": func(c *CheckedConditional) {
			c.False.Origin.Start--
			c.False.Origin.End--
			c.False.Uses[0].Origin = c.False.Origin
		},
	} {
		t.Run(name, func(t *testing.T) {
			p := buildParsedSignatureTestProgram(t, src)
			c := p.Functions[2].Conditional
			if c == nil || !p.Valid() {
				t.Fatal("rejected compact conditional")
			}
			mutate(c)
			if p.Valid() {
				t.Fatal("accepted insufficient syntax gap")
			}
		})
	}
}

func TestCheckedConditionalPlanIndependent(t *testing.T) {
	p := buildParsedSignatureTestProgram(t, conditionalTypes+`choose = fn(n: Int) Int { if n < 1 { n } else { -1 } }`)
	lit := p.Calls[0].Arguments[1].IntegerLiteral
	lit.Text = "2"
	lit.Magnitude[0] = 2
	if p.Valid() {
		t.Fatal("call mutation rewrote plan")
	}
}

func TestCheckedConditionalSnapshot(t *testing.T) {
	const src = conditionalTypes + `choose = fn(a: Int, n: Int) Int { if n < -1 { -2 } else { a } }`
	for name, mutate := range map[string]func(*Function, *CheckedConditional){
		"owner":      func(_ *Function, c *CheckedConditional) { c.Owner++ },
		"scope":      func(_ *Function, c *CheckedConditional) { c.Scope++ },
		"span":       func(_ *Function, c *CheckedConditional) { c.Origin.Start = c.Condition.Origin.End },
		"fn start":   func(f *Function, c *CheckedConditional) { c.Origin.Start = f.Origin.Primary.Start },
		"fn end":     func(f *Function, c *CheckedConditional) { c.Origin.End = f.Origin.Primary.End },
		"order":      func(_ *Function, c *CheckedConditional) { c.True, c.False = c.False, c.True },
		"call":       func(_ *Function, c *CheckedConditional) { c.Condition.Call++ },
		"function":   func(_ *Function, c *CheckedConditional) { c.Condition.Plan.Function++ },
		"truth":      func(_ *Function, c *CheckedConditional) { c.Truth.Predicate++ },
		"condition":  func(_ *Function, c *CheckedConditional) { c.Condition.Result = c.True.Result },
		"effect":     func(_ *Function, c *CheckedConditional) { c.Condition.Effect = Effectful },
		"parameter":  func(_ *Function, c *CheckedConditional) { c.Condition.Uses[0].Parameter = 1 },
		"arity":      func(_ *Function, c *CheckedConditional) { c.Condition.Uses = nil },
		"literal":    func(_ *Function, c *CheckedConditional) { c.True.Integer.IntegerLiteral.Magnitude[0]++ },
		"definition": func(_ *Function, c *CheckedConditional) { c.False.Uses[0].Definition = 1 },
		"extra":      func(_ *Function, c *CheckedConditional) { c.False.Call = c.Condition.Call },
		"other body": func(f *Function, c *CheckedConditional) {
			f.StraightLine = &CheckedBody{Owner: f.ID, Scope: c.Scope, Unsupported: c.Origin}
		},
	} {
		t.Run(name, func(t *testing.T) {
			p := buildParsedSignatureTestProgram(t, src)
			f := &p.Functions[2]
			if f.Conditional == nil || !p.Valid() {
				t.Fatal("missing valid body")
			}
			mutate(f, f.Conditional)
			if p.Valid() {
				t.Fatal("accepted corrupt conditional")
			}
		})
	}
}
