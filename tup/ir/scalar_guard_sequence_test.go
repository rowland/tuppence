package ir

import (
	"strings"
	"testing"
)

const guardSequenceTypes = computedGuardTypes + `gt? = fn(a: Int, b: Int) Bool { internal.gt?(a.0, b.0) }
`

func TestScalarGuardSequence(t *testing.T) {
	p := buildParsedSignatureTestProgram(t, guardSequenceTypes+`check = fn(x: Int, base: Int) Int {
 if base < 2 || base > 16 { return -1 }
 zero = x - x
 if x == zero { return 1 }
 0
}`)
	if !p.Valid() || p.Functions[5].Conditional == nil || len(p.Calls) != 4 || strings.Count(p.Dump(), "guard_return=") != 2 {
		t.Fatalf("missing guard sequence: calls=%d diagnostics=%v", len(p.Calls), p.Diagnostics)
	}
}

const sequenceSource = guardSequenceTypes + `check = fn(x: Int) Int {
 first = x - x
 if x < 2 { return 1 }
 second = sub(first, x)
 third = second - first
 if x == third && second < first { return second }
 if x < first { return third }
 first
}`

func TestScalarGuardSequenceLinks(t *testing.T) {
	for name, mutate := range map[string]func(*CheckedConditional){
		"overlap":            func(c *CheckedConditional) { c.Origin.End = c.Next.Prefix[0].Definition.Start },
		"adjacent":           func(c *CheckedConditional) { c.Next.Origin.End = c.Next.Next.Origin.Start },
		"scope":              func(c *CheckedConditional) { c.Next.Scope++ },
		"owner":              func(c *CheckedConditional) { c.Next.Owner++ },
		"intermediate false": func(c *CheckedConditional) { c.False = c.Next.Next.False },
		"prefix plan":        func(c *CheckedConditional) { c.Next.Prefix[0].Plan.Function++ },
		"future":             func(c *CheckedConditional) { c.Condition.Uses[0].Definition = 2 },
		"right":              func(c *CheckedConditional) { c.Next.Right.Uses[1].Definition = 3 },
		"tail":               func(c *CheckedConditional) { c.Next.Next.False.Uses[0].Definition = 2 },
		"guard":              func(c *CheckedConditional) { c.Next.GuardReturn = Span{} },
	} {
		t.Run(name, func(t *testing.T) {
			p := buildParsedSignatureTestProgram(t, sequenceSource)
			c := p.Functions[5].Conditional
			if !p.Valid() ||
				c == nil ||
				c.Next == nil ||
				c.Next.Next == nil ||
				c.Next.Next.Next != nil ||
				len(c.Prefix) != 1 ||
				len(c.Next.Prefix) != 2 ||
				len(c.Next.Next.Prefix) != 0 ||
				c.Next.Prefix[0].Uses[0].Definition != 1 ||
				c.Next.Prefix[1].Uses[0].Definition != 2 ||
				c.Next.Condition.Uses[1].Definition != 3 ||
				c.Next.Right.Uses[1].Definition != 1 ||
				c.Next.True.Uses[0].Definition != 2 ||
				c.Next.Next.True.Uses[0].Definition != 3 ||
				c.Next.Next.False.Uses[0].Definition != 1 {
				t.Fatal("missing cumulative links")
			}
			mutate(c)
			if p.Valid() {
				t.Fatal("accepted malformed sequence")
			}
		})
	}
}

func TestScalarGuardSequenceCycle(t *testing.T) {
	p := buildParsedSignatureTestProgram(t, sequenceSource)
	c := p.Functions[5].Conditional
	c.Next.Next.False = BodyOperation{}
	c.Next.Next.Next = c.Next
	if p.Valid() || len(p.Dump()) == 0 {
		t.Fatal("invalid cycle")
	}
}

func TestScalarGuardSequenceEffects(t *testing.T) {
	types := strings.NewReplacer("lt? = fn", "lt? = fx", "sub = fn", "sub = fx", "eq? = fn", "eq? = fx").Replace(guardSequenceTypes)
	const body = `check = fn(x: Int) Int {
 if x < 1 { return 1 }
 zero = x - x
 if x == zero && x < 3 { return 2 }
 0
}`
	for _, src := range []string{types + body, types + strings.Replace(body, "return 1", "return missing()", 1)} {
		p, r := buildSelectiveFunctions(t, "lib", `Word: type(internal.I64)`, src)
		f := p.Functions[5]
		want := []string{"x < 1", "x - x", "x == zero", "x < 3"}
		if !p.Valid() || f.Conditional != nil || f.StraightLine != nil || len(p.Calls) != 0 || len(r.Diagnostics) != len(want) {
			t.Fatalf("partial sequence or lost effects: %v", r.Diagnostics)
		}
		for i, d := range r.Diagnostics {
			at := d.Origin.Primary
			if d.Code != "BODY_EFFECT" || src[at.Start:at.End] != want[i] {
				t.Fatal(d)
			}
		}
	}
	p := buildParsedSignatureTestProgram(t, types+strings.Replace(body, "check = fn", "check = fx", 1))
	c := p.Functions[5].Conditional
	if !p.Valid() || c == nil || c.Condition.Effect != Effectful || c.Next.Prefix[0].Effect != Effectful || c.Next.Condition.Effect != Effectful || c.Next.Right.Effect != Effectful {
		t.Fatal("missing fx plans")
	}
}

func TestScalarGuardSequenceRejectedBindings(t *testing.T) {
	fx := strings.Replace(guardSequenceTypes, "eq? = fn", "eq? = fx", 1)
	for _, tc := range []struct {
		name, types, prefix, extra, code, site string
		calls                                  int
	}{
		{"effect", fx, "", "", "BODY_EFFECT", "x == x", 0},
		{"unused", guardSequenceTypes, "", " c = sub(b, x)\n", "BODY_UNUSED_BINDING", "c", 0},
		{"initial prefix", fx, " prior = sub(x, x)\n", "", "BODY_EFFECT", "x == x", 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			src := tc.types + `check = fn(x: Int) Int {
` + tc.prefix + ` if x < 0 { return 1 }
 a = sub(x, x)
 b = sub(a, x)
` + tc.extra + ` if x == x { return b }
 a
}`
			p, r := buildSelectiveFunctions(t, "lib", `Word: type(internal.I64)`, src)
			f := p.Functions[5]
			if !p.Valid() || f.Conditional != nil || f.StraightLine != nil || len(p.Calls) != tc.calls || len(r.Diagnostics) != 1 {
				t.Fatalf("calls=%d diagnostics=%v", len(p.Calls), r.Diagnostics)
			}
			d := r.Diagnostics[0]
			at := d.Origin.Primary
			if d.Code != tc.code || src[at.Start:at.End] != tc.site {
				t.Fatalf("%s at %q", d.Code, src[at.Start:at.End])
			}
		})
	}
}

func TestScalarGuardSequenceMixedRejection(t *testing.T) {
	type diagnostic struct{ code, site string }
	effect := diagnostic{"BODY_EFFECT", "x == x"}
	badTail := diagnostic{"PARSED_CALL_ARGS_UNSUPPORTED", "sub(missing,x)"}
	fx := strings.Replace(guardSequenceTypes, "eq? = fn", "eq? = fx", 1)
	for _, tc := range []struct {
		name, types, arm, tail string
		want                   []diagnostic
	}{
		{"arm", fx, "missing()", "a", []diagnostic{effect}},
		{"tail", fx, "1", badTail.site, []diagnostic{effect, badTail}},
		{"pure tail", guardSequenceTypes, "1", badTail.site, []diagnostic{badTail}},
		{"computed tail", fx, "missing()", "sub(b,x)", []diagnostic{effect}},
		{"selector", fx, "1", "sub[Bool](b,x)", []diagnostic{effect, {"OVERLOAD_CALL_UNRESOLVED", "sub[Bool](b,x)"}}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			src := tc.types + `choose = fn(x: Int) Int {
 if x < 0 { return ` + tc.arm + ` }
 a = sub(x,x)
 b = sub(a,x)
 if x == x { return b }
 ` + tc.tail + `
}`
			p, r := buildSelectiveFunctions(t, "lib", `Word: type(internal.I64)`, src)
			f := p.Functions[5]
			if !p.Valid() || f.Conditional != nil || f.StraightLine != nil || len(p.Calls) != 0 || len(r.Diagnostics) != len(tc.want) {
				t.Fatalf("calls=%d diagnostics=%v", len(p.Calls), r.Diagnostics)
			}
			for i, want := range tc.want {
				d := r.Diagnostics[i]
				start := strings.LastIndex(src, want.site)
				if d.Code != want.code || d.Origin.Primary != (Span{File: 2, Start: uint32(start), End: uint32(start + len(want.site))}) {
					t.Fatalf("got %v, want %s at %q", d, want.code, want.site)
				}
			}
		})
	}
}

func TestScalarGuardArrayFallthrough(t *testing.T) {
	type diagnostic struct{ code, site string }
	mismatch := diagnostic{"ARRAY_TYPE_MISMATCH", "arr()"}
	const adjacent = " if x == x { return 0 }\n"
	const intervening = " a = sub(x,x)\n if x == x { return a }\n"
	for _, tc := range []struct {
		name, rest, tail string
		want             []diagnostic
	}{
		{"single", "", "arr()", []diagnostic{mismatch}},
		{"adjacent", adjacent, "arr()", []diagnostic{mismatch}},
		{"intervening", intervening, "return arr()", []diagnostic{mismatch}},
		{"combined", " a = sub[Bool](x,x)\n" + adjacent, "arr()", []diagnostic{{"OVERLOAD_CALL_UNRESOLVED", "sub[Bool](x,x)"}, {"BODY_EFFECT", "x == x"}, mismatch}},
	} {
		for _, order := range []string{"declared", "forward"} {
			t.Run(tc.name+"/"+order, func(t *testing.T) {
				src := guardSequenceTypes
				if tc.name == "combined" {
					src = strings.Replace(src, "eq? = fn", "eq? = fx", 1)
				}
				if order == "declared" {
					src += "arr = fn() []Int { [1,2] }\n"
				}
				src += "choose = fn(x: Int) Int {\n if x < 0 { return 1 }\n" + tc.rest + " " + tc.tail + "\n}\n"
				if order == "forward" {
					src += "arr = fn() _ { [1,2] }\n"
				}
				p, r := buildSelectiveFunctions(t, "lib", `Word: type(internal.I64)`, src)
				f, ok := functionByName(p, "choose")
				if !ok || !p.Valid() || f.Conditional != nil || f.StraightLine != nil || f.ArrayReturn != nil || len(p.Calls) != 0 || len(r.Diagnostics) != len(tc.want) {
					t.Fatalf("valid=%v calls=%d diagnostics=%v", p.Valid(), len(p.Calls), r.Diagnostics)
				}
				for i, want := range tc.want {
					d := r.Diagnostics[i]
					start := strings.LastIndex(src, want.site)
					if d.Code != want.code || d.Origin.Primary != (Span{File: 2, Start: uint32(start), End: uint32(start + len(want.site))}) {
						t.Fatalf("got %v, want %s at %q", d, want.code, want.site)
					}
				}
			})
		}
	}
}

func TestScalarGuardBoundArray(t *testing.T) {
	const arm = "array guard does not match the function result type"
	const tail = "bound array does not match the result type"
	for _, tc := range []struct {
		name, bindings, result, last, site, message string
	}{
		{"arm", "a = arr()", "a", "1", "a", arm},
		{"tail", "a = arr()", "1", "a", "arr()", tail},
		{"adjacent", "a = arr()\n if x == x { return x }", "1", "return a", "arr()", tail},
		{"consumer", "a = arr()\n b = consume(a)", "b", "1", "", ""},
		{"tail consumer", "a = arr()", "1", "consume(a)", "", ""},
		{"computed", "y = sub(x,x)\n a = make(y)\n z = sub(y,x)", "z", "a", "make(y)", tail},
	} {
		t.Run(tc.name, func(t *testing.T) {
			src := guardSequenceTypes + `arr = fn() []Int { [1,2] }
make = fn(n: Int) []Int { [1,2] }
consume = fn(items: []Int) Int { 42 }
choose = fn(x: Int) Int {
 if x < 1 { return 0 }
 ` + tc.bindings + `
 if x < 2 { return ` + tc.result + ` }
 ` + tc.last + `
}`
			p, r := buildSelectiveFunctions(t, "lib", `Word: type(internal.I64)`, src)
			f, ok := functionByName(p, "choose")
			if !ok || !p.Valid() || f.Conditional != nil || f.StraightLine != nil || f.ArrayReturn != nil || f.ReturnedArray != 0 || len(f.ArrayLocals) != 0 || len(p.Calls) != 0 {
				t.Fatalf("invalid rollback: %s", p.Dump())
			}
			if tc.site == "" {
				if len(r.Diagnostics) != 0 {
					t.Fatal(r.Diagnostics)
				}
				return
			}
			start := strings.LastIndex(src, tc.site)
			want := Span{File: 2, Start: uint32(start), End: uint32(start + len(tc.site))}
			if len(r.Diagnostics) != 1 || r.Diagnostics[0].Code != "ARRAY_TYPE_MISMATCH" || r.Diagnostics[0].Message != tc.message || r.Diagnostics[0].Origin.Primary != want {
				t.Fatalf("got %v, want array mismatch at %v", r.Diagnostics, want)
			}
		})
	}
}

func TestScalarGuardDeferredArrayFallthrough(t *testing.T) {
	// The bad argument prevents forward inference from publishing arr's
	// result. Only the ordinary body pass establishes it at source().
	src := guardSequenceTypes + `choose = fn(x: Int) Int {
 if x < 0 { return 1 }
 arr()
}
arr = fn() _ {
 sub(missing,1)
 source()
}
source = fn() []Int { [1,2] }`
	p, r := buildSelectiveFunctions(t, "lib", `Word: type(internal.I64)`, src)
	f, _ := functionByName(p, "choose")
	arr, _ := functionByName(p, "arr")
	if f.Conditional != nil || f.StraightLine != nil || f.ArrayReturn != nil || arr.ArrayReturn == nil || len(p.Calls) != 1 || p.Calls[0].Name != "source" || len(r.Diagnostics) != 2 {
		t.Fatalf("calls=%v arr=%v diagnostics=%v", p.Calls, arr.ArrayReturn, r.Diagnostics)
	}
	for i, want := range []struct{ code, site string }{{"PARSED_CALL_ARGS_UNSUPPORTED", "sub(missing,1)"}, {"ARRAY_TYPE_MISMATCH", "arr()"}} {
		d := r.Diagnostics[i]
		start := strings.Index(src, want.site)
		if d.Code != want.code || d.Origin.Primary != (Span{File: 2, Start: uint32(start), End: uint32(start + len(want.site))}) {
			t.Fatalf("got %v, want %s at %q", d, want.code, want.site)
		}
	}
}

func TestScalarGuardArrayResult(t *testing.T) {
	for _, rest := range []string{"", "a = sub(x,x); if x == a { return a }; "} {
		src := guardSequenceTypes + `Small = type(internal.I8)
choose = fn(x: Int) Int {
 if x < 0 { return Small[1] }
 ` + rest + `0
}`
		p, r := buildSelectiveFunctions(t, "lib", `Word: type(internal.I64)`, src)
		if !p.Valid() || len(p.Calls) != 0 || len(r.Diagnostics) != 1 || r.Diagnostics[0].Code != "ARRAY_TYPE_MISMATCH" {
			t.Fatalf("%s: %v", rest, r.Diagnostics)
		}
	}
}

func TestGuardBindingEnvironment(t *testing.T) {
	const prefix = `choose = fn(x: Int) Int {
 if x < 0 { return 1 }
 a = sub(x,x)
 b = sub(a,x)
 `
	const suffix = `
 if x == x { return c }
 a
}`
	good := buildParsedSignatureTestProgram(t, guardSequenceTypes+prefix+`c = sub[Int](b,x)`+suffix)
	g := good.Functions[5].Conditional
	if !good.Valid() || g == nil || g.Next == nil || len(g.Next.Prefix) != 3 || g.Next.Prefix[1].Uses[0].Definition != 1 || g.Next.Prefix[2].Uses[0].Definition != 2 {
		t.Fatal("lost producer identity")
	}
	fx := strings.Replace(guardSequenceTypes, "lt? = fn", "lt? = fx", 1)
	for _, tc := range []struct {
		name, types, body string
		calls             int
		want              []string
	}{
		{"initial", fx, `choose = fn(x: Int) Int {
 a = sub(x,x)
 if x < 0 { return missing() }
 if x == x { return a }
 sub(a,x)
}`, 1, []string{"BODY_EFFECT:x < 0"}},
		{"later", fx, prefix + `c = sub[Bool](b,x)` + suffix, 0, []string{"BODY_EFFECT:x < 0", "OVERLOAD_CALL_UNRESOLVED:sub[Bool](b,x)"}},
		{"selector only", guardSequenceTypes, prefix + `c = sub[Bool](b,x)` + suffix, 0, []string{"OVERLOAD_CALL_UNRESOLVED:sub[Bool](b,x)"}},
		{"independent suffix", fx, prefix + `c = sub[Bool](b,x)
 d = sub(a,x)
 if d < x { return b }
 sub[Bool](d,x)
}`, 0, []string{"BODY_EFFECT:x < 0", "OVERLOAD_CALL_UNRESOLVED:sub[Bool](b,x)", "BODY_EFFECT:d < x", "OVERLOAD_CALL_UNRESOLVED:sub[Bool](d,x)"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			src := tc.types + tc.body
			p, r := buildSelectiveFunctions(t, "lib", `Word: type(internal.I64)`, src)
			var got []string
			for _, diag := range r.Diagnostics {
				at := diag.Origin.Primary
				got = append(got, diag.Code+":"+src[at.Start:at.End])
			}
			f := p.Functions[5]
			if !p.Valid() || f.Conditional != nil || f.StraightLine != nil || len(p.Calls) != tc.calls || strings.Join(got, ";") != strings.Join(tc.want, ";") {
				t.Fatalf("calls=%d, got %v; want %v", len(p.Calls), got, tc.want)
			}
		})
	}
}

func TestScalarGuardSequenceUnsupportedTail(t *testing.T) {
	src := strings.Replace(guardSequenceTypes, "eq? = fn", "eq? = fx", 1) + `check = fn(x: Int) Int {
 if x < 0 { return 1 }
 if x == x { return x }
 sub(missing, x)
}`
	p, r := buildSelectiveFunctions(t, "lib", `Word: type(internal.I64)`, src)
	if !p.Valid() || len(p.Calls) != 0 || len(r.Diagnostics) != 2 || r.Diagnostics[0].Code != "BODY_EFFECT" || r.Diagnostics[1].Code != "PARSED_CALL_ARGS_UNSUPPORTED" {
		t.Fatalf("calls=%d diagnostics=%v", len(p.Calls), r.Diagnostics)
	}
}

func TestScalarGuardSequenceMustEndWithGuard(t *testing.T) {
	p := buildParsedSignatureTestProgram(t, conditionalTypes+`choose = fn(x: Int) Int {
 if x < 2 { return 1 }
 if x < 3 { return 2 }
        0
}`)
	c := p.Functions[2].Conditional
	if !p.Valid() || c == nil || c.Next == nil {
		t.Fatal("missing adjacent guards")
	}
	c.Next.GuardReturn = Span{}
	c.Next.Origin.End = c.Next.False.Origin.End + 1
	if p.Valid() {
		t.Fatal("accepted terminal if/else in guard chain")
	}
}

func TestScalarGuardSequencePrefixEffects(t *testing.T) {
	src := strings.Replace(guardSequenceTypes, "sub = fn", "sub = fx", 1) + `check = fn(x: Int) Int {
 a = x - x
 b = a - x
 if x < 2 { return a }
 if x < b { return b }
 0
}`
	p, r := buildSelectiveFunctions(t, "lib", `Word: type(internal.I64)`, src)
	if !p.Valid() || p.Functions[5].Conditional != nil || len(r.Diagnostics) != 2 {
		t.Fatalf("lost prefix effects: %v", r.Diagnostics)
	}
	for i, want := range []string{"x - x", "a - x"} {
		d := r.Diagnostics[i]
		at := d.Origin.Primary
		if d.Code != "BODY_EFFECT" || src[at.Start:at.End] != want {
			t.Fatal(d)
		}
	}
}
