package ir

import (
	"slices"
	"strings"
	"testing"
)

func TestControlNominalReturn(t *testing.T) {
	const loop = `s, _ = for total, i = (n,n); i > 0 { (total,i - 1) }
 `
	for _, tc := range []struct {
		name, body string
		want       []string
	}{
		{"discarded branches", `if n < 0 { wrong(n) } else { wrong(n) }
 n`, nil},
		{"guard", `if n < 0 { return wrong(n) }
 n`, []string{"wrong(n)"}},
		{"fallthrough", `if n < 0 { return n }
 wrong(n)`, []string{"wrong(n)"}},
		{"both", `if n < 0 { return wrong(n) }
 return keep(wrong(n))`, []string{"wrong(n)", "keep(wrong(n))"}},
		{"branch", `if n < 0 { keep(wrong(n)) } else { wrong(n) }`, []string{"keep(wrong(n))", "wrong(n)"}},
		{"local", `if n < 0 {
 a = wrong(n)
 b = a
 return b
 }
 n`, []string{"b"}},
		{"loop", loop + `wrong(n)`, []string{"wrong(n)"}},
		{"explicit loop", loop + `return keep(wrong(n))`, []string{"keep(wrong(n))"}},
		{"loop local", `a = wrong(n)
 b = a
 ` + loop + `b`, []string{"b"}},
		{"matching guard", `if n < 0 { return keep(n) }
 keep(n)`, nil},
		{"matching loop", loop + `keep(n)`, nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			src := guardSequenceTypes + `Other = type(internal.U8)
wrong = fn(x: Int) Other { 0 }
keep[a] = fn(x: a) a { x }
check = fn(n: Int) Int {
 ` + tc.body + `
}`
			p, d := buildSelectiveFunctions(t, "lib", "", src)
			fn, ok := functionByName(p, "check")
			if !p.Valid() || !ok {
				t.Fatal(d.Formatted)
			}
			var got []string
			for _, diag := range d.Diagnostics {
				at := diag.Origin.Primary
				if diag.Code != "BODY_RESULT_MISMATCH" || int(at.Start) < strings.Index(src, "check =") {
					t.Fatal(d.Formatted)
				}
				got = append(got, src[at.Start:at.End])
			}
			if !slices.Equal(got, tc.want) {
				t.Fatalf("got %v want %v", got, tc.want)
			}
			if len(got) > 0 && (fn.StraightLine != nil || fn.Conditional != nil || fn.loop != nil || len(p.Calls) != 0) {
				t.Fatalf("leaked plan or %d calls", len(p.Calls))
			}
		})
	}
}
func TestControlNominalReturnWidth(t *testing.T) {
	const loop = `s, _ = for total, i = (n,n); i > 0 { (total,i - 1) }
 `
	for _, tc := range []struct{ name, result, body, want string }{
		{"guard", "Other", `if n < 0 { return n }
 wrong(n)`, "n"},
		{"fallthrough", "Other", `if n < 0 { return wrong(n) }
 return keep(n)`, "keep(n)"},
		{"projection", "Other", loop + `s`, "s"},
		{"projected argument", "Int", loop + `wrong(s)`, "wrong(s)"},
		{"matching projection call", "Other", loop + `wrong(s)`, ""},
		{"matching guard", "Other", `if n < 0 { return wrong(n) }
 wrong(n)`, ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			src := guardSequenceTypes + `Other = type(internal.U8)
wrong = fn(x: Int) Other { 0 }
keep[a] = fn(x: a) a { x }
check = fn(n: Int) ` + tc.result + ` {
 ` + tc.body + `
}`
			p, d := buildSelectiveFunctions(t, "lib", "", src)
			fn, ok := functionByName(p, "check")
			if !p.Valid() || !ok || fn.loop != nil || fn.Conditional != nil {
				t.Fatal(d.Formatted)
			}
			if tc.want == "" {
				if len(d.Diagnostics) != 0 {
					t.Fatal(d.Formatted)
				}
				return
			}
			if len(d.Diagnostics) != 1 || d.Diagnostics[0].Code != "BODY_RESULT_MISMATCH" {
				t.Fatal(d.Formatted)
			}
			at := d.Diagnostics[0].Origin.Primary
			if src[at.Start:at.End] != tc.want {
				t.Fatal(d.Formatted)
			}
		})
	}
}
func TestGuardReturnPrefix(t *testing.T) {
	for _, tc := range []struct {
		body string
		want []string
	}{
		{`a = wrong(n)
 if n < 0 { a } else { n }`, []string{"BODY_RESULT_MISMATCH:a"}},
		{`a = keep(wrong(n))
 if n < 0 { return a }
 a`, []string{"BODY_RESULT_MISMATCH:a", "BODY_RESULT_MISMATCH:a"}},
		{`if n < 0 { return n }
 y = wrong(n)
 y`, []string{"BODY_RESULT_MISMATCH:y"}},
		{`if n < 0 { return touch(n) }
 missing`, []string{"BODY_EFFECT:touch(n)", "BODY_RESULT_MISMATCH:touch(n)", "BODY_UNDEFINED_IDENTIFIER:missing"}},
		{`if n < 0 { return missing }
 wrong(n)`, []string{"BODY_UNDEFINED_IDENTIFIER:missing", "BODY_RESULT_MISMATCH:wrong(n)"}},
		{`s, _ = for total, i = (n,n); i > 0 { (total,i - 1) }
 return touch(s)`, []string{"BODY_EFFECT:touch(s)", "BODY_RESULT_MISMATCH:touch(s)"}},
	} {
		src := guardSequenceTypes + `Other = type(internal.U8)
wrong = fn(x: Int) Other { 0 }
touch = fx(x: Int) Other { 0 }
keep[a] = fn(x: a) a { x }
check = fn(n: Int) Int {
 ` + tc.body + `
}`
		p, d := buildSelectiveFunctions(t, "lib", "", src)
		f, ok := functionByName(p, "check")
		if !p.Valid() || !ok || f.Conditional != nil || f.loop != nil || f.StraightLine != nil {
			t.Fatal(d.Formatted)
		}
		var got []string
		for _, diag := range d.Diagnostics {
			at := diag.Origin.Primary
			got = append(got, diag.Code+":"+src[at.Start:at.End])
		}
		if !slices.Equal(got, tc.want) {
			t.Errorf("%s: got %v want %v", tc.body, got, tc.want)
		}
	}
}
