package ir

import (
	"strings"
	"testing"
)

func TestStructuralReturn(t *testing.T) {
	const base = loopIndexTypes + `Pair = type(left: Int, right: Int)
Twin = type(left: Int, right: Int)
Alias = Pair
wrong = fn(x: Int) Byte { 0 }
makepair = fn(x: Int) Pair { (x,x) }
keep[t] = fn(x: t) t { x }
`
	const loop = `s, _ = for total, i = (n,n); i > 0 { (total,i - 1) }
 `
	for _, ret := range []string{"", "return "} {
		for _, tc := range []struct {
			params, result, prefix, expr string
			bad                          bool
		}{
			{"n: Int", "String", loop, "s", true},
			{"n: Int", "String", loop, "wrong(s)", true},
			{"n: Int", "String", loop, "wrong(n)", true},
			{"n: Int", "Pair", loop, "makepair(s)", false},
			{"n: Int", "Twin", loop, "makepair(s)", true},
			{"n: Int", "Twin", "", "makepair(n)", true},
			{"n: Int", "Alias", "", "makepair(n)", false},
			{"x: Pair", "Twin", "", "x", true},
			{"x: Pair", "Alias", "", "x", false},
			{"x: Pair", "Int", "", "keep(x)", true},
			{"x: Pair", "Pair", "", "keep(x)", false},
			{"n: Int", "Twin", "a = makepair(n)\n b = a\n ", "b", true},
			{"n: Int", "Alias", "a = makepair(n)\n b = a\n ", "b", false},
			{"n: Int", "Pair", "if n > 0 { return makepair(n) }\n ", "n", true},
			{"n: Int", "Pair", "if n > 0 { return makepair(n) }\n ", "makepair(n)", false},
		} {
			body := tc.prefix + ret + tc.expr
			src := base + "check = fn(" + tc.params + ") " + tc.result + " {\n " + body + "\n}"
			p, d := buildSelectiveFunctions(t, "lib", "", src)
			fn, ok := functionByName(p, "check")
			if !ok || !p.Valid() {
				t.Fatal(d.Formatted)
			}
			if !tc.bad {
				if len(d.Diagnostics) != 0 {
					t.Errorf("%s -> %s: %v", body, tc.result, d.Formatted)
				}
				continue
			}
			if len(d.Diagnostics) != 1 || d.Diagnostics[0].Code != "BODY_RESULT_MISMATCH" || int(d.Diagnostics[0].Origin.Primary.Start) != strings.LastIndex(src, tc.expr) || fn.StraightLine != nil || fn.Conditional != nil || fn.loop != nil {
				t.Errorf("%s -> %s: %v", body, tc.result, d.Formatted)
			}
		}
	}
}

func TestAnonymousReturnIdentity(t *testing.T) {
	for _, tc := range []struct {
		result string
		bad    bool
	}{
		{"(left: Int, right: Int)", false},
		{"(right: Int, left: Int)", true},
		{"(Int, Int)", true},
		{"Pair", true},
	} {
		src := loopTypes + `Pair = type(left: Int, right: Int)
makepair = fn(x: Int) (left: Int, right: Int) { (x,x) }
check = fn(n: Int) ` + tc.result + ` { makepair(n) }`
		p, d := buildSelectiveFunctions(t, "lib", "", src)
		a, _ := functionByName(p, "makepair")
		b, _ := functionByName(p, "check")
		if !p.Valid() || !a.Result.Valid() || !b.Result.Valid() || tc.bad && (len(d.Diagnostics) != 1 || d.Diagnostics[0].Code != "BODY_RESULT_MISMATCH") || !tc.bad && len(d.Diagnostics) != 0 {
			t.Errorf("%s: %d/%d %v", tc.result, a.Result, b.Result, d.Formatted)
		}
	}
}
func TestImportedStructuralReturn(t *testing.T) {
	const lib = `Word: type(internal.I64)
produce: fn(n: Word) (left: Word, right: Word) { (n,n) }
`
	for _, result := range []string{"(left: Word, right: Word)", "(right: Word, left: Word)"} {
		src := `(Word) = import("lib")
(produce) = import("lib")
check = fn(n: Word) ` + result + ` { produce(n) }`
		p, d := buildSelectiveFunctions(t, "lib", lib, src)
		want := strings.HasPrefix(result, "(right:")
		if !p.Valid() || want && (len(d.Diagnostics) != 1 || d.Diagnostics[0].Code != "BODY_RESULT_MISMATCH") || !want && len(d.Diagnostics) != 0 {
			t.Errorf("%s: %v", result, d.Formatted)
		}
	}
}
func TestNestedStructuralReturn(t *testing.T) {
	const lib = `Word: type(internal.I64)
produce: fn(n: Word) (x: (Word, Word), y: []Word) { produce(n) }`
	for _, tc := range []struct {
		result string
		bad    bool
	}{
		{"(x: (Word, Word), y: []Word)", false},
		{"(x: (a: Word, b: Word), y: []Word)", true},
		{"(x: (Word, Word), y: []Other)", true},
	} {
		src := `(Word) = import("lib")
(produce) = import("lib")
Other = type(internal.I64)
check = fn(n: Word) ` + tc.result + ` { produce(n) }`
		p, d := buildSelectiveFunctions(t, "lib", lib, src)
		if !p.Valid() || tc.bad && (len(d.Diagnostics) != 1 || d.Diagnostics[0].Code != "BODY_RESULT_MISMATCH") || !tc.bad && len(d.Diagnostics) != 0 {
			t.Errorf("%s: %v", tc.result, d.Formatted)
		}
	}
}
func TestNilableTupleMemberReturn(t *testing.T) {
	const lib = `Word: type(internal.I64)
produce: fn(n: Word) (x: ?Word, y: Word) { produce(n) }`
	const src = `(Word) = import("lib")
(produce) = import("lib")
check = fn(n: Word) (x: ?Word, y: Word) { produce(n) }`
	p, d := buildSelectiveFunctions(t, "lib", lib, src)
	if !p.Valid() || len(d.Diagnostics) != 0 {
		t.Fatal(d.Formatted)
	}
}
