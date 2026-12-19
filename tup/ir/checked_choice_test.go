package ir

import (
	"strings"
	"testing"
)

const choiceTypes = conditionalTypes + `sub = fn(a: Int, b: Int) Int { a }
add = fn(a: Int, b: Int) Int { b }
`

func TestChoiceTemplateRange(t *testing.T) {
	const bad = "-9223372036854775809"
	for _, init := range []string{"", bad, "-9223372036854775808 - 1"} {
		prefix, operand := "", bad
		if init != "" {
			prefix, operand = " z = "+init+"\n", "z"
		}
		for _, cond := range []string{"x < " + operand, operand + " < x"} {
			src := choiceTypes + "choose = fn(x: Int) Int {\n" + prefix + " n = " + cond + "\n if n { missing } else { " + bad + " }\n}"
			p, r := buildSelectiveFunctions(t, "lib", "", src)
			fn, _ := functionByName(p, "choose")
			if !p.Valid() || fn.StraightLine != nil || len(r.Diagnostics) != 3 {
				t.Errorf("%s %s: %v", init, cond, r.Formatted)
				continue
			}
			start := strings.Index(src, " n = ")
			for i, want := range []string{operand, "missing", bad} {
				code := "BODY_INTEGER_RANGE"
				if i == 1 {
					code = "BODY_UNDEFINED_IDENTIFIER"
				}
				d := r.Diagnostics[i]
				at := d.Origin.Primary
				if d.Code != code || int(at.Start) != start+strings.Index(src[start:], want) || src[at.Start:at.End] != want {
					t.Errorf("%s %s: %v", init, cond, r.Formatted)
					break
				}
				start = int(at.End)
			}
		}
	}
}

func TestChoiceTemplateOperands(t *testing.T) {
	for _, init := range []string{"0", "2 - 2"} {
		for _, cond := range []string{"x < zero", "zero < x"} {
			for _, tail := range []string{"if n { x } else { zero }", "x + if n { 1 } else { 0 }", "if n { missing } else { 9223372036854775808 }"} {
				src := choiceTypes + "choose = fn(x: Int) Int {\n zero = " + init + "\n n = " + cond + "\n " + tail + "\n}"
				p, r := buildSelectiveFunctions(t, "lib", "", src)
				fn, _ := functionByName(p, "choose")
				b := fn.StraightLine
				if !p.Valid() {
					t.Fatal("invalid snapshot")
				}
				if strings.Contains(tail, "missing") {
					if b != nil || len(r.Diagnostics) != 2 || r.Diagnostics[0].Code != "BODY_UNDEFINED_IDENTIFIER" || r.Diagnostics[1].Code != "BODY_INTEGER_RANGE" {
						t.Errorf("%s %s: %v", init, cond, r.Formatted)
					}
					continue
				}
				if len(r.Diagnostics) != 0 || b == nil || b.Result == 0 {
					t.Errorf("%s %s %s: %v", init, cond, tail, r.Formatted)
					continue
				}
				i := 0
				if strings.HasPrefix(cond, "x") {
					i = 1
				}
				cmp := b.Operations[1]
				if cmp.Uses[i].Definition != 1 || cmp.Plan.Arguments[i].Adaptation != AdaptLiteral {
					t.Fatal("lost template link")
				}
				cmp.Uses[i].Definition = 0
				if p.Valid() {
					t.Fatal("accepted detached template")
				}
			}
		}
	}
}

func TestCheckedChoiceResultDiagnostics(t *testing.T) {
	const large = "9223372036854775808"
	const choice = "if n { 1 } else { 2 }"
	for _, tc := range []struct{ result, expr, code, site string }{
		{"Other", choice, "BODY_RESULT_MISMATCH", choice},
		{"Int", "if n { " + large + " } else { 2 }", "BODY_INTEGER_RANGE", large},
		{"Int", "x + if n { 1 } else { " + large + " }", "BODY_INTEGER_RANGE", large},
	} {
		src := choiceTypes + "Other = type(internal.I64)\nchoose = fn(x: Int) " + tc.result + " {\n n = x < 0\n " + tc.expr + "\n}"
		p, r := buildSelectiveFunctions(t, "lib", "", src)
		fn, _ := functionByName(p, "choose")
		if !p.Valid() || fn.StraightLine != nil || len(r.Diagnostics) != 1 || r.Diagnostics[0].Code != tc.code {
			t.Errorf("%s: %v", tc.expr, r.Formatted)
			continue
		}
		s := r.Diagnostics[0].Origin.Primary
		if src[s.Start:s.End] != tc.site {
			t.Errorf("got %s want %s", src[s.Start:s.End], tc.site)
		}
	}
}

func checkChoiceLeaves(t *testing.T, condition, expr string, sites ...string) {
	t.Helper()
	src := choiceTypes + "choose = fn(x: Int) Int {\n n = " + condition + "\n " + expr + "\n}"
	p, r := buildSelectiveFunctions(t, "lib", "", src)
	fn, ok := functionByName(p, "choose")
	if !p.Valid() || !ok || (fn.StraightLine != nil) != (len(sites) == 0) || len(r.Diagnostics) != len(sites) {
		t.Fatalf("%s; %s: body=%v diagnostics=%v", condition, expr, fn.StraightLine != nil, r.Formatted)
	}
	if len(sites) == 0 {
		b := fn.StraightLine
		if b.Result == 0 || b.Operations[b.Result-1].Result != fn.Result {
			t.Fatal(p.Dump())
		}
		cmp := b.Operations[0]
		if cmp.Plan.Function != p.Functions[1].ID || len(cmp.Uses) != 2 || (cmp.Uses[0].Name == "x") != strings.HasPrefix(condition, "x") {
			t.Fatal(p.Dump())
		}
	}
	for i, site := range sites {
		code := "BODY_INTEGER_RANGE"
		if site == "missing" {
			code = "BODY_UNDEFINED_IDENTIFIER"
		}
		d := r.Diagnostics[i]
		at := d.Origin.Primary
		if d.Code != code || at.File != fn.Origin.Primary.File || int(at.Start) != strings.Index(src, site) || src[at.Start:at.End] != site {
			t.Fatalf("want %s at %s; got %v", code, site, r.Formatted)
		}
	}
}

func TestCheckedChoiceComparisonRange(t *testing.T) {
	for _, literal := range []string{"9223372036854775808", "-9223372036854775809", "9223372036854775807", "-9223372036854775808"} {
		var sites []string
		if literal == "9223372036854775808" || literal == "-9223372036854775809" {
			sites = []string{literal}
		}
		for _, cond := range []string{"x < " + literal, literal + " < x"} {
			for _, expr := range []string{"if n { x } else { 0 }", "x + if n { 1 } else { 0 }"} {
				t.Run(cond+"/"+expr, func(t *testing.T) { checkChoiceLeaves(t, cond, expr, sites...) })
			}
		}
	}
}

func TestCheckedChoiceMixedComparison(t *testing.T) {
	const large = "9223372036854775808"
	src := strings.Replace(choiceTypes, "lt? =", "lt?[Bool,Int,Int] =", 1) + `Wide = type(internal.U64)
lt?[Bool,Int,Wide] = fn(a: Int,b: Wide) Bool { internal.lt?(a.0,b.0) }
choose = fn(x: Int) Int {
 n = x < ` + large + `
 if n { x } else { 0 } + if n { 1 } else { 0 }
}`
	p, r := buildSelectiveFunctions(t, "lib", "", src)
	if !p.Valid() || len(p.Calls) != 1 || len(r.Diagnostics) != 1 || r.Diagnostics[0].Code != "BODY_COMPARISON_UNSUPPORTED" || int(r.Diagnostics[0].Origin.Primary.Start) != strings.Index(src, large) {
		t.Fatalf("%v calls=%d", r.Formatted, len(p.Calls))
	}
	result := p.FindCallCandidatesWithResolution(p.Calls[0])
	if len(result.Functions) != 1 || result.Functions[0] != p.Functions[4].ID {
		t.Fatal(result)
	}
}

func TestCheckedChoiceIndependentLeaves(t *testing.T) {
	const hi, lo = "9223372036854775808", "-9223372036854775809"
	for _, pair := range [][2]string{{hi, lo}, {hi, "9223372036854775809"}, {"missing", lo}, {hi, "missing"}} {
		for _, i := range []int{0, 1} {
			a, b := pair[i], pair[1-i]
			branch := "if n { " + a + " } else { " + b + " }"
			for _, expr := range []string{branch, "x + " + branch, "if n { " + a + " } else { 0 } + if n { " + b + " } else { 0 }"} {
				t.Run(expr, func(t *testing.T) { checkChoiceLeaves(t, "x < 0", expr, a, b) })
			}
		}
	}
	checkChoiceLeaves(t, "x < "+hi, "if n { missing } else { "+lo+" }", hi, "missing", lo)
}

func TestCheckedChoiceTerminal(t *testing.T) {
	const src = choiceTypes + `choose = fn(x: Int, width: Int) Int {
 zero = x - x
 neg = x < zero
 if neg { width } else { zero }
}`
	p := buildParsedSignatureTestProgram(t, src)
	b := p.Functions[4].StraightLine
	if !p.Valid() || len(p.Diagnostics) != 0 || b == nil || b.Result != 3 || !strings.Contains(p.Dump(), "choice=") || !strings.Contains(p.Dump(), "      true at=") || !strings.Contains(p.Dump(), "      false at=") {
		t.Fatal(p.Dump())
	}
	cmp, op := b.Operations[1], b.Operations[2]
	if cmp.Name != "neg" || cmp.Plan.Function != p.Functions[1].ID || cmp.Result != p.Functions[1].Result || cmp.Uses[1].Definition != 1 || op.Uses[0].Definition != 2 || op.Result != p.Functions[4].Result {
		t.Fatal(p.Dump())
	}
	for span, text := range map[Span]string{cmp.Origin: "x < zero", op.Origin: "if neg { width } else { zero }", op.Uses[0].Origin: "neg"} {
		if src[span.Start:span.End] != text {
			t.Errorf("%v want %q", span, text)
		}
	}
}

func TestCheckedChoiceArithmetic(t *testing.T) {
	const src = choiceTypes + `choose = fn(x: Int, width: Int) Int {
 zero = x - x
 neg = x < zero
 size = width + if neg { 1 } else { 0 }
 size + if neg { 1 } else { 0 }
}`
	p := buildParsedSignatureTestProgram(t, src)
	b := p.Functions[4].StraightLine
	if !p.Valid() || len(p.Diagnostics) != 0 || b == nil || b.Result != 6 {
		t.Fatal(p.Dump())
	}
	for _, i := range []int{2, 4} {
		op, add := b.Operations[i], b.Operations[i+1]
		if op.Choice == nil || op.Choice.Truth.Predicate != p.Functions[0].ID || op.Choice.True.Integer.IntegerLiteral.Text != "1" || op.Choice.False.Integer.IntegerLiteral.Text != "0" || op.Uses[0].Definition != 2 || add.Plan.Function != p.Functions[3].ID || add.Uses[1].Definition != i+1 || add.Uses[1].Origin != op.Origin || add.Plan.Arguments[1].Source != (CallArgument{Type: op.Result}) || src[op.Origin.Start:op.Origin.End] != "if neg { 1 } else { 0 }" {
			t.Fatal(p.Dump())
		}
	}
	if b.Operations[3].Uses[0].Parameter != 2 || b.Operations[5].Uses[0].Definition != 4 {
		t.Fatal(p.Dump())
	}
}

func TestCheckedChoiceOrder(t *testing.T) {
	const src = choiceTypes + `gt? = fn(a: Int, b: Int) Bool { internal.gt?(a.0,b.0) }
eq? = fn(a: Int, b: Int) Bool { internal.eq?(a.0,b.0) }
choose = fn(x: Int, width: Int) Int {
 pos = x > 0
 same = x == width
 if pos { width } else { 1 } - if same { x } else { 2 }
}`
	p := buildParsedSignatureTestProgram(t, src)
	b := p.Functions[6].StraightLine
	if !p.Valid() || len(p.Diagnostics) != 0 || b == nil || b.Result != 5 {
		t.Fatal(p.Dump())
	}
	ops := b.Operations
	if ops[0].Plan.Function != p.Functions[4].ID || ops[1].Plan.Function != p.Functions[5].ID || ops[2].Uses[0].Definition != 1 || ops[3].Uses[0].Definition != 2 || ops[4].Uses[0].Definition != 3 || ops[4].Uses[1].Definition != 4 || ops[4].Plan.Function != p.Functions[2].ID {
		t.Fatal(p.Dump())
	}
}

func TestCheckedChoiceDependencies(t *testing.T) {
	for _, rhs := range []string{"x + if neg { missing } else { absent }", "if neg { missing } else { absent }"} {
		src := choiceTypes + `choose = fn(x: Int) Int {
 neg = x < unknown
 size = ` + rhs + `
 size + last
}`
		p, report := buildSelectiveFunctions(t, "lib", `Word: type(internal.I64)`, src)
		if !p.Valid() || len(p.Calls) != 0 || p.Functions[4].StraightLine != nil || len(report.Diagnostics) != 4 {
			t.Fatalf("%v calls=%v", report.Diagnostics, p.Calls)
		}
		for i, name := range []string{"unknown", "missing", "absent", "last"} {
			d := report.Diagnostics[i]
			at := d.Origin.Primary
			if d.Code != "BODY_UNDEFINED_IDENTIFIER" || src[at.Start:at.End] != name {
				t.Fatal(report.Diagnostics)
			}
		}
	}
}

func TestCheckedChoiceEffects(t *testing.T) {
	for _, kind := range []string{"fx", "fn"} {
		src := strings.Replace(choiceTypes, "lt? = fn", "lt? = fx", 1) + `read = fx(flag: Bool) Int { 0 }
choose = ` + kind + `(x: Int) Int {
 neg = x < 0
 width = read(neg)
 width + if neg { 1 } else { 0 }
}`
		p, report := buildSelectiveFunctions(t, "lib", `Word: type(internal.I64)`, src)
		b := p.Functions[5].StraightLine
		if !p.Valid() || len(p.Calls) != 3 {
			t.Fatalf("%s %v calls=%v", kind, report.Diagnostics, p.Calls)
		}
		if kind == "fn" {
			if b != nil || len(report.Diagnostics) != 2 {
				t.Fatal(report.Diagnostics)
			}
			for i, s := range []string{"x < 0", "read(neg)"} {
				d := report.Diagnostics[i]
				at := d.Origin.Primary
				if d.Code != "BODY_EFFECT" || src[at.Start:at.End] != s {
					t.Fatal(report.Diagnostics)
				}
			}
		} else if len(report.Diagnostics) != 0 || b == nil || b.Result != 4 || b.Operations[0].Effect != Effectful || b.Operations[1].Uses[0].Definition != 1 || b.Operations[2].Uses[0].Definition != 1 {
			t.Fatal(p.Dump())
		}
	}
}

func TestCheckedChoiceValidation(t *testing.T) {
	const src = choiceTypes + `choose = fn(x: Int) Int {
 zero = x - x
 neg = x < zero
 x + if neg { 1 } else { zero }
}`
	for name, mutate := range map[string]func([]BodyOperation, CallTable){
		"comparison callee": func(o []BodyOperation, c CallTable) { c[1].Callee = c[0].ID },
		"arithmetic callee": func(o []BodyOperation, c CallTable) { c[2].Callee = c[0].ID },
		"comparison type":   func(o []BodyOperation, c CallTable) { o[1].Result = o[0].Result },
		"truth":             func(o []BodyOperation, c CallTable) { o[2].Choice.Truth.Predicate = o[1].Plan.Function },
		"condition bounds":  func(o []BodyOperation, c CallTable) { o[2].Uses[0].Definition = 4 },
		"condition name":    func(o []BodyOperation, c CallTable) { o[2].Uses[0].Name = "bad" },
		"condition span":    func(o []BodyOperation, c CallTable) { o[2].Uses[0].Origin = o[1].Definition },
		"wrong definition":  func(o []BodyOperation, c CallTable) { o[2].Uses[0].Definition = 1 },
		"choice effect":     func(o []BodyOperation, c CallTable) { o[2].Effect = Effectful },
		"choice result":     func(o []BodyOperation, c CallTable) { o[2].Result = o[1].Result },
		"choice plan":       func(o []BodyOperation, c CallTable) { o[2].Plan = o[1].Plan },
		"mixed variant":     func(o []BodyOperation, c CallTable) { o[3].Choice = o[2].Choice },
		"cycle":             func(o []BodyOperation, c CallTable) { o[2].Choice.False.Choice = o[2].Choice },
		"arm order":         func(o []BodyOperation, c CallTable) { a := o[2].Choice; a.True, a.False = a.False, a.True },
		"arm link":          func(o []BodyOperation, c CallTable) { o[2].Choice.False.Uses[0].Definition = 2 },
		"arm literal":       func(o []BodyOperation, c CallTable) { o[2].Choice.True.Integer.IntegerLiteral.Text = "2" },
		"parent link":       func(o []BodyOperation, c CallTable) { o[3].Uses[1].Definition = 1 },
		"parent order":      func(o []BodyOperation, c CallTable) { u := o[3].Uses; u[0], u[1] = u[1], u[0] },
	} {
		t.Run(name, func(t *testing.T) {
			p := buildParsedSignatureTestProgram(t, src)
			b := p.Functions[4].StraightLine
			if !p.Valid() || b == nil || b.Result != 4 {
				t.Fatal(p.Dump())
			}
			mutate(b.Operations, p.Calls)
			if p.Valid() {
				t.Fatal("accepted mutation")
			}
		})
	}
}

func TestCheckedChoiceIndependentEffect(t *testing.T) {
	for _, prefix := range []string{"bad = missing\n neg = x < 0", "neg = x < 0\n bad = missing"} {
		src := strings.Replace(choiceTypes, "add = fn", "add = fx", 1) + `choose = fn(x: Int) Int {
 ` + prefix + `
 x + if neg { 1 } else { x }
}`
		p, report := buildSelectiveFunctions(t, "lib", "", src)
		if !p.Valid() || p.Functions[4].StraightLine != nil || len(report.Diagnostics) != 2 || report.Diagnostics[0].Code != "BODY_UNDEFINED_IDENTIFIER" || report.Diagnostics[1].Code != "BODY_EFFECT" {
			t.Errorf("%s: %v", prefix, report.Formatted)
		}
	}
}

func TestCheckedChoiceRejectOtherNominal(t *testing.T) {
	src := strings.Replace(choiceTypes, "lt? = fn(a: Int, b: Int)", "Other = type(internal.I64)\nlt? = fn(a: Other, b: Other)", 1) + `choose = fn(x: Other, width: Int) Int {
 neg = x < 0
 width + if neg { 1 } else { 0 }
}`
	p, _ := buildSelectiveFunctions(t, "lib", "", src)
	if !p.Valid() || len(p.Calls) > 1 || p.Functions[4].StraightLine != nil && p.Functions[4].StraightLine.Result != 0 {
		t.Fatal(p.Dump())
	}
}

func TestCheckedChoiceUnsupportedArm(t *testing.T) {
	src := choiceTypes + `trace = fx(x: Int) Int { x }
choose = fn(x: Int) Int {
 neg = x < 0
 x + if neg { trace(x) } else { 0 }
}`
	p, report := buildSelectiveFunctions(t, "lib", "", src)
	if !p.Valid() || len(p.Calls) != 1 || p.Calls[0].Name != "lt?" || p.Functions[5].StraightLine != nil || len(report.Diagnostics) != 1 || report.Diagnostics[0].Code != "BODY_EFFECT" {
		t.Fatal(p.Dump())
	}
}

func TestCheckedChoiceLateFailure(t *testing.T) {
	src := choiceTypes + `Other = type(internal.I64)
need = fn(y: Other) Int { 1 }
choose = fn(x: Int) Int {
 zero = x - x
 bad = need(zero)
 if x < zero { return 1 }
 0
}`
	p, report := buildSelectiveFunctions(t, "lib", "", src)
	if !p.Valid() || p.Functions[5].Conditional != nil || p.Functions[5].StraightLine != nil || len(p.Calls) != 2 || len(report.Diagnostics) != 1 || report.Diagnostics[0].Code != "BODY_CALL_UNRESOLVED" {
		t.Fatalf("%v calls=%d guard=%v", report.Formatted, len(p.Calls), p.Functions[5].Conditional != nil)
	}
}
