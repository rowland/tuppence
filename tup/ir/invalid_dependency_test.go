package ir

import (
	"sort"
	"strings"
	"testing"
)

func TestInvalidDependency(t *testing.T) {
	checkInvalid(t, "if x<2{return 1}\nunknown", "BODY_UNDEFINED_IDENTIFIER:unknown")
	checkInvalid(t, "b = a\n sub(b * b,b)", "BODY_UNDEFINED_IDENTIFIER:a")
}

func TestInvalidDependencyLexical(t *testing.T) {
	src := guardSequenceTypes + `opaque = sub(1,2)
outer = fn(y: Int) Int {
 cap = 1
 inner = fn() Int {
  a = opaque
  b = y
  c = cap
  d = it
  e = missing
  e
 }
 y
}`
	_, r := buildSelectiveFunctions(t, "lib", "", src)
	if len(r.Diagnostics) != 1 || r.Diagnostics[0].Code != "BODY_UNDEFINED_IDENTIFIER" || int(r.Diagnostics[0].Origin.Primary.Start) != strings.Index(src, "missing") {
		t.Fatal(r.Formatted)
	}
}

func TestInvalidDependencySiblings(t *testing.T) {
	const root = "BODY_UNDEFINED_IDENTIFIER:a"
	for _, tc := range []struct{ tail, want string }{
		{"sub(b*b,c)", ";BODY_UNDEFINED_IDENTIFIER:c"},
		{"sub(b,x+other)", ";BODY_UNDEFINED_IDENTIFIER:other"},
		{"sub(x+other,b)", ";BODY_UNDEFINED_IDENTIFIER:other"},
		{"sub(c,b*b)", ";BODY_UNDEFINED_IDENTIFIER:c"},
		{"sub(b*b,10/0)", ";INTEGER_DIVISION_BY_ZERO:0"},
		{"sub(b,1/0 + 2/0)", ";INTEGER_DIVISION_BY_ZERO:0;INTEGER_DIVISION_BY_ZERO:0"},
		{"sub(b,1/(2/0))", ";INTEGER_DIVISION_BY_ZERO:0"},
		{"Int[Missing](b)", ";TYPE_NOT_FOUND:Missing"},
		{"sub(10/0,b*b)", ";INTEGER_DIVISION_BY_ZERO:0"},
		{"sub(sub(b,b),c+1)", ";BODY_UNDEFINED_IDENTIFIER:c"},
		{"b = 42\n b", ";BODY_DUPLICATE_BINDING:b"},
		{"c = b*b\n d = sub(c,b)\n e = d+1\n 0", ""},
		{"c = b\n return sub(c*b,b)", ""},
		{"sub(b,sub[Bool](x,x))", ";OVERLOAD_CALL_UNRESOLVED:sub[Bool](x,x)"},
		{"sub[Missing](b,x)", ";TYPE_NOT_FOUND:Missing"},
		{"sub[Bool](b,x)", ""},
		{"sub(sub[Missing](b,x),other)", ";TYPE_NOT_FOUND:Missing;BODY_UNDEFINED_IDENTIFIER:other"},
	} {
		t.Run(tc.tail, func(t *testing.T) { checkInvalid(t, "b = a\n "+tc.tail, root+tc.want) })
	}
}

func TestInvalidDependencyNestedTemplates(t *testing.T) {
	const root = "BODY_UNDEFINED_IDENTIFIER:missing"
	for _, tc := range []struct{ init, sibling, extra string }{
		{"0", "sub(x,10/z)", ";INTEGER_DIVISION_BY_ZERO:z"},
		{"2-2", "sub(x,10/z)", ";INTEGER_DIVISION_BY_ZERO:z"},
		{"0", "sub(z,z)", ""},
		{"2-2", "sub(z+1,z)", ""},
	} {
		for _, pair := range [][2]string{{"b", tc.sibling}, {tc.sibling, "b"}} {
			call := "sub(" + pair[0] + "," + pair[1] + ")"
			sum := pair[0] + " + " + pair[1]
			for _, expr := range []string{call, "return " + call, sum, "return " + sum, "v = " + call + "\n v"} {
				for _, prefix := range []string{"", "if x < 1 { return x }\n "} {
					body := prefix + "z = " + tc.init + "\n b = missing\n " + expr
					t.Run(body, func(t *testing.T) { checkInvalid(t, body, root+tc.extra) })
				}
			}
		}
	}
}

func TestInvalidDependencyNestedTemplateEffect(t *testing.T) {
	for _, expr := range []string{"sub(b,touch(z))", "return sub(b,touch(z))", "b + touch(z)", "return touch(z) + b"} {
		src := "touch = fx(a: Int) Int { a }\n" + assignmentTypes + "z = 2-2\n b = missing\n " + expr + "\n}"
		p, r := buildSelectiveFunctions(t, "lib", "", src)
		if !p.Valid() || len(p.Calls) != 1 || len(r.Diagnostics) != 2 || r.Diagnostics[0].Code != "BODY_UNDEFINED_IDENTIFIER" || r.Diagnostics[1].Code != "BODY_EFFECT" {
			t.Errorf("%s: calls=%d, %v", expr, len(p.Calls), r.Formatted)
		}
	}
}

func TestInvalidMutableInitializerOperators(t *testing.T) {
	for _, operand := range []string{"x-x", "sub(x,x)"} {
		src := "touch = fx(a: Int) Int { a }\n" + assignmentTypes + "b = missing\n v = mut sub(b,touch(" + operand + "))\n v\n}"
		p, r := buildSelectiveFunctions(t, "lib", "", src)
		if !p.Valid() || len(r.Diagnostics) != 2 || r.Diagnostics[0].Code != "BODY_UNDEFINED_IDENTIFIER" || r.Diagnostics[1].Code != "BODY_EFFECT" {
			t.Errorf("%s: %v", operand, r.Formatted)
		}
	}
}

func TestInvalidDependencyOperators(t *testing.T) {
	for _, expr := range []string{"sub(x,x)", "x-x"} {
		for _, prefix := range []string{"b = missing\n v = " + expr, "v = " + expr + "\n b = missing"} {
			src := strings.Replace(assignmentTypes, "lt? = fn", "lt? = fx", 1) + prefix + "\n if v < x { return x }\n x\n}"
			p, r := buildSelectiveFunctions(t, "lib", "", src)
			if !p.Valid() || len(r.Diagnostics) != 2 || r.Diagnostics[0].Code != "BODY_UNDEFINED_IDENTIFIER" || r.Diagnostics[1].Code != "BODY_EFFECT" {
				t.Errorf("%s: %v", prefix, r.Formatted)
			}
		}
		for _, tail := range []string{"sub(b,sub(" + expr + ",x))", "return sub(b,sub(" + expr + ",x))", "if x < 1 { return sub(b,sub(" + expr + ",x)) }\n x"} {
			checkInvalid(t, "b = missing\n "+tail, "BODY_UNDEFINED_IDENTIFIER:missing")
		}
	}
}

func TestInvalidDependencyProducer(t *testing.T) {
	for _, tc := range []struct{ init, root string }{
		{"sub[Bool](x,x)", "OVERLOAD_CALL_UNRESOLVED:sub[Bool](x,x)"},
		{"sub(sub[Bool](x,x),x)", "OVERLOAD_CALL_UNRESOLVED:sub[Bool](x,x)"},
		{"10/0", "INTEGER_DIVISION_BY_ZERO:0"},
		{"a", "BODY_UNDEFINED_IDENTIFIER:a"},
	} {
		for _, guard := range []bool{false, true} {
			body := "b = " + tc.init + "\n c = sub(b,b)\n d = sub(c,b)\n "
			if guard {
				body = "if x < 0 { return 0 }\n " + body + "if x < 2 { return 1 }\n "
			}
			t.Run(body, func(t *testing.T) { checkInvalid(t, body+"sub(d*d,other)", tc.root+";BODY_UNDEFINED_IDENTIFIER:other") })
		}
	}
}

func TestInvalidDependencyArithmetic(t *testing.T) {
	for _, tc := range []struct{ expr, want string }{
		{"x + unknown", "BODY_UNDEFINED_IDENTIFIER:unknown"},
		{"unknown * x", "BODY_UNDEFINED_IDENTIFIER:unknown"},
		{"unknown + 10/0", "BODY_UNDEFINED_IDENTIFIER:unknown;INTEGER_DIVISION_BY_ZERO:0"},
		{"sub(10/0,x)", "INTEGER_DIVISION_BY_ZERO:0"},
		{"sub[Missing](x,x)", "TYPE_NOT_FOUND:Missing"},
	} {
		t.Run(tc.expr, func(t *testing.T) { checkInvalid(t, "v = "+tc.expr+"\n w = v*v\n sub(w,w)", tc.want) })
	}
}

func TestInvalidDependencyCall(t *testing.T) {
	t.Run("template", func(t *testing.T) {
		checkInvalid(t, "arg = 2\n b = sub(arg)\n sub(b*b,b)", "BODY_CALL_UNRESOLVED:sub(arg)")
	})
	t.Run("computed", func(t *testing.T) {
		checkInvalid(t, "arg = sub(x,x)\n b = sub(arg)\n sub(b*b,b)", "BODY_CALL_UNRESOLVED:sub(arg)")
	})
	checkInvalid(t, "sub = a\n sub(x,x)", "BODY_UNDEFINED_IDENTIFIER:a")
}

func TestInvalidDependencyGuardEffect(t *testing.T) {
	src := "touch = fx(a: Int) Int { a }\n" + assignmentTypes + `if x<0 { return 0 }
 b = missing
 c = sub(b,touch(x))
 if x<1 { return 2 }
 sub(b,c)
}`
	p, r := buildSelectiveFunctions(t, "lib", "", src)
	if !p.Valid() || len(p.Calls) != 0 || len(r.Diagnostics) != 2 || r.Diagnostics[0].Code != "BODY_UNDEFINED_IDENTIFIER" || r.Diagnostics[1].Code != "BODY_EFFECT" {
		t.Fatalf("calls=%d, %v", len(p.Calls), r.Formatted)
	}
}

func TestInvalidDependencyScope(t *testing.T) {
	src := assignmentTypes + `b = missing
 captured = fn() Int { sub(b*b,b) }
 shadow = fn() Int {
  b = 1
  sub(b,b)
 }
 sub(b,b)
}`
	p, r := buildSelectiveFunctions(t, "lib", "", src)
	if !p.Valid() || len(r.Diagnostics) != 1 || r.Diagnostics[0].Code != "BODY_UNDEFINED_IDENTIFIER" || len(p.Calls) != 1 || int(p.Calls[0].Origin.Primary.Start) != strings.Index(src, "sub(b,b)") {
		t.Fatalf("calls=%d, %v", len(p.Calls), r.Formatted)
	}
}

func TestInvalidDependencyGuardReturn(t *testing.T) {
	t.Run("direct", func(t *testing.T) {
		checkInvalid(t, "if x < 0 { return unknown }\n x", "BODY_UNDEFINED_IDENTIFIER:unknown")
	})
	checkInvalid(t, "if x < 0 { b = missing\n return sub(b*b,other) }\n b = 1\n sub(b,b)", "BODY_UNDEFINED_IDENTIFIER:missing;BODY_UNDEFINED_IDENTIFIER:other")
}

func TestInvalidDependencyArmShadow(t *testing.T) {
	for _, name := range []string{"x", "y"} {
		for _, init := range []string{"0", "2-2"} {
			t.Run(name+"="+init, func(t *testing.T) {
				checkInvalid(t, "if x < 1 { "+name+" = "+init+"\n b = missing\n return sub(b,10/"+name+") }\n x", "BODY_UNDEFINED_IDENTIFIER:missing;INTEGER_DIVISION_BY_ZERO:"+name)
			})
		}
	}
	checkInvalid(t, "x0 = 0\n if x < 1 { x0 = 10/x0\n return x0 }\n x", "INTEGER_DIVISION_BY_ZERO:x0")
}

func TestInvalidDependencyBlockShadow(t *testing.T) {
	checkInvalid(t, "b = missing\n if x < 0 { b = 1\n return sub[Bool](b,b) }\n sub(b,b)", "BODY_UNDEFINED_IDENTIFIER:missing;OVERLOAD_CALL_UNRESOLVED:sub[Bool](b,b)")
}

func TestInvalidDependencyArmMutable(t *testing.T) {
	for _, tc := range []struct{ body, want string }{
		{"b = mut missing\n return sub(b,other)", "BODY_UNDEFINED_IDENTIFIER:missing;BODY_UNDEFINED_IDENTIFIER:other"},
		{"b = a\n c = mut b\n return sub(c,other)", "BODY_UNDEFINED_IDENTIFIER:a;BODY_UNDEFINED_IDENTIFIER:other"},
		{"b = missing\n u,v = (1,2)\n return b", "BODY_UNDEFINED_IDENTIFIER:missing"},
		{"b = mut arr()\n return b", "ARRAY_TYPE_MISMATCH:b"},
		{"b = mut [1,2]\n return b", "ARRAY_TYPE_MISMATCH:b"},
	} {
		t.Run(tc.body, func(t *testing.T) {
			checkInvalid(t, "if x < 1 { "+tc.body+" }\n x", tc.want)
		})
	}
}

func TestInvalidDependencyArmEffect(t *testing.T) {
	src := "touch = fx(a: Int) Int { a }\n" + assignmentTypes + `if x < 1 {
 b = mut missing
 return sub(b,touch(x))
 }
 x
}`
	p, r := buildSelectiveFunctions(t, "lib", "", src)
	if !p.Valid() || len(p.Calls) != 0 || len(r.Diagnostics) != 2 || r.Diagnostics[0].Code != "BODY_UNDEFINED_IDENTIFIER" || r.Diagnostics[1].Code != "BODY_EFFECT" {
		t.Fatalf("calls=%d, %v", len(p.Calls), r.Formatted)
	}
}

func TestInvalidDependencyMutable(t *testing.T) {
	checkInvalid(t, "b = mut 10/0\n sub(b*b,b)", "INTEGER_DIVISION_BY_ZERO:0")
}

func checkInvalid(t *testing.T, body, want string) {
	t.Helper()
	src := assignmentTypes + body + "\n}"
	p, r := buildSelectiveFunctions(t, "lib", "", src)
	f, _ := functionByName(p, "choose")
	sort.SliceStable(r.Diagnostics, func(i, j int) bool {
		return r.Diagnostics[i].Origin.Primary.Start < r.Diagnostics[j].Origin.Primary.Start
	})
	var got []string
	for _, d := range r.Diagnostics {
		at := d.Origin.Primary
		got = append(got, d.Code+":"+src[at.Start:at.End])
	}
	if !p.Valid() || strings.Join(got, ";") != want || f.Conditional != nil || f.StraightLine != nil && !f.StraightLine.Unsupported.Valid() {
		t.Fatalf("%s: got %v, want %s; calls=%d", body, r.Formatted, want, len(p.Calls))
	}
}
