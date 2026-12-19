package ir

import (
	"strings"
	"testing"
)

func TestScalarArmComparisonReads(t *testing.T) {
	const root = "BODY_UNDEFINED_IDENTIFIER:a"
	for _, tc := range []struct{ condition, extra string }{
		{"b < x", ""},
		{"b < other", ";BODY_UNDEFINED_IDENTIFIER:other"},
		{"other < b", ";BODY_UNDEFINED_IDENTIFIER:other"},
		{"b < other && x < missing", ";BODY_UNDEFINED_IDENTIFIER:other;BODY_UNDEFINED_IDENTIFIER:missing"},
		{"x < other || b < x", ";BODY_UNDEFINED_IDENTIFIER:other"},
	} {
		t.Run(tc.condition, func(t *testing.T) { checkInvalid(t, "b = a\n if "+tc.condition+" { return x }\n x", root+tc.extra) })
	}
	checkInvalid(t, "if x < other { return x }\n x", "BODY_UNDEFINED_IDENTIFIER:other")
}

func TestScalarArmComparisonOperands(t *testing.T) {
	for _, tc := range []struct{ operand, extra string }{
		{"10/z", ";INTEGER_DIVISION_BY_ZERO:z"},
		{"other+1", ";BODY_UNDEFINED_IDENTIFIER:other"},
		{"z+1", ""},
		{"sub(x,10/z)", ";INTEGER_DIVISION_BY_ZERO:z"},
	} {
		for _, condition := range []string{tc.operand + " < b", "b < " + tc.operand + " && x < 1"} {
			t.Run(condition, func(t *testing.T) {
				checkInvalid(t, "z = 2-2\n b = missing\n if "+condition+" { return x }\n x", "BODY_UNDEFINED_IDENTIFIER:missing"+tc.extra)
			})
		}
	}
}

func TestScalarArmLogicalEffect(t *testing.T) {
	src := strings.Replace(conditionalTypes, "lt? = fn", "lt? = fx", 1) + `f = fn(x: Int) Int {
 if x < 1 && x < other { return x }
 x
}`
	p, r := buildSelectiveFunctions(t, "lib", "", src)
	if !p.Valid() || len(p.Calls) != 0 || len(r.Diagnostics) != 2 || r.Diagnostics[0].Code != "BODY_EFFECT" || r.Diagnostics[1].Code != "BODY_UNDEFINED_IDENTIFIER" {
		t.Fatal(r.Formatted)
	}
}

func TestInvalidPrefixPredicateEffect(t *testing.T) {
	for _, cond := range []string{"x < 1 && b < x", "b < x || x < 1", "x < 1", "b < x || b < x && x < 1"} {
		src := strings.Replace(conditionalTypes, "lt? = fn", "lt? = fx", 1) + "f = fn(x: Int) Int {\n b = missing\n if " + cond + " { return x }\n x\n}"
		p, r := buildSelectiveFunctions(t, "lib", "", src)
		if !p.Valid() || len(p.Calls) != 0 || len(r.Diagnostics) != 2 || r.Diagnostics[0].Code != "BODY_UNDEFINED_IDENTIFIER" || r.Diagnostics[1].Code != "BODY_EFFECT" || int(r.Diagnostics[1].Origin.Primary.Start) != strings.LastIndex(src, "x < 1") {
			t.Errorf("%s: calls=%d, %v", cond, len(p.Calls), r.Formatted)
		}
	}
}

func TestNestedGuardPredicateEffect(t *testing.T) {
	src := strings.Replace(conditionalTypes, "lt? = fn", "lt? = fx", 1) + "f = fn(x: Int) Int {\n if other < x || x < 1 && x < 2 { return x }\n x\n}"
	p, r := buildSelectiveFunctions(t, "lib", "", src)
	if !p.Valid() || len(p.Calls) != 0 || len(r.Diagnostics) != 3 || r.Diagnostics[0].Code != "BODY_UNDEFINED_IDENTIFIER" || r.Diagnostics[1].Code != "BODY_EFFECT" || r.Diagnostics[2].Code != "BODY_EFFECT" {
		t.Fatal(r.Formatted)
	}
}

func TestScalarArmArrayScope(t *testing.T) {
	const prefix = conditionalTypes + `arr = fn() []Int { [1,2] }
consume = fn(a: []Int) Int { 1 }
f = fn(x: Int) Int {
 a = arr()
 if x < 1 { `
	for _, tc := range []struct{ arm, tail, code string }{
		{"return consume(a)", "x", ""},
		{"a = consume(a)\n return a", "consume(a)", ""},
		{"v = a\n return consume(v)", "x", ""},
		{"a = a\n return consume(a)", "x", ""},
		{"a = arr()\n return consume(a)", "x", ""},
		{"a = missing\n return consume(a)", "consume(a)", "BODY_UNDEFINED_IDENTIFIER"},
		{"a = 1\n a = 2\n return a", "x", "BODY_DUPLICATE_BINDING"},
		{"return a", "x", "ARRAY_TYPE_MISMATCH"},
	} {
		t.Run(tc.arm, func(t *testing.T) {
			p, r := buildSelectiveFunctions(t, "lib", "", prefix+tc.arm+" }\n "+tc.tail+"\n}")
			f, ok := functionByName(p, "f")
			want := 0
			if tc.code != "" {
				want = 1
			}
			if !ok || !p.Valid() || f.Conditional != nil || len(r.Diagnostics) != want || want == 1 && r.Diagnostics[0].Code != tc.code {
				t.Fatalf("%v calls=%d", r.Formatted, len(p.Calls))
			}
			if len(f.ArrayLocals) != 1 || len(p.Calls) == 0 || p.Calls[0].Name != "arr" {
				t.Fatal(p.Dump())
			}
			if tc.tail == "x" && len(p.Calls) != 1 || tc.tail != "x" && (len(p.Calls) != 2 || p.Calls[1].Name != "consume") {
				t.Fatal(p.Dump())
			}
		})
	}
}
