package ir

import (
	"slices"
	"testing"
)

func TestTransferExit(t *testing.T) {
	for _, tc := range []struct {
		leaf, body string
		errors     []int
	}{
		{"e", "try fail(w,e)", []int{1}},
		{"e", "fail(w,e) || w", nil},
		{"e", "fail(w,e) || other", []int{2}},
		{"w", "try fail(w,e)", nil},
		{"w", "fail(w,e) || other", nil},
	} {
		for _, outer := range []string{"Box", "makebox"} {
			for _, ret := range []string{"", "return "} {
				for _, rev := range []bool{false, true} {
					leaf := `fail = fn(w: Word,e: Problem) !Word { ` + tc.leaf + ` }
`
					relay := `fetch = fn(w: Word,e: Problem,other: Other) !Word { ` + ret + tc.body + ` }
`
					run := `run = fx(w: Word,e: Problem,other: Other) { ` + outer + `(fetch(w,e,other)) }
`
					src := leaf + relay + run
					if rev {
						src = run + relay + leaf
					}
					t.Run(tc.leaf+"/"+ret+tc.body+"/"+outer, func(t *testing.T) {
						p, d := buildSelectiveFunctions(t, "lib", "", exitBase+src)
						if !p.Valid() || len(d.Diagnostics) != 0 || len(p.Calls) != 3 {
							t.Fatal(d.Formatted, len(p.Calls))
						}
						fn, _ := functionByName(p, "fetch")
						want := []TypeID{fn.Parameters[0].Type}
						for _, i := range tc.errors {
							want = append(want, fn.Parameters[i].Type)
						}
						for _, q := range []IndexedProgram{p, p.Query().program} {
							u, _ := q.findType(fn.Result)
							if u.Kind != TypeUnion || !slices.Equal(u.Elements, want) {
								t.Fatal(u.Elements, want)
							}
							names := []string{}
							for _, c := range q.Calls {
								names = append(names, c.Name)
								if c.Name == outer {
									id, _ := q.resolvedCallResult(c, true)
									b, _ := q.findType(id)
									if b.Application == nil || b.Application.Arguments[0] != fn.Result || !q.validGeneratedConstructor(b) {
										t.Fatal("bad product")
									}
								}
							}
							order := []string{"fail", "fetch", outer}
							if rev {
								order = []string{"fetch", outer, "fail"}
							}
							if !slices.Equal(names, order) {
								t.Fatal(names)
							}
						}
					})
				}
			}
		}
	}
}

func TestTransferTruth(t *testing.T) {
	for _, tc := range []struct{ body, result, bad string }{
		{"fail(f) || w", "!Word", ""},
		{"try fail(f)", "!Word", "fail(f)"},
		{"fail(f) || f", "!Word", "f"},
		{"fail(f) || w", "Word", ""},
		{"try fail(f)", "Flag", ""},
	} {
		src := exitBase + `@false
Flag = type(internal.I64)
fail = fn(f: Flag) !Flag { f }
fetch = fn(w: Word,f: Flag) ` + tc.result + ` { ` + tc.body + ` }
run = fx(w: Word,f: Flag) { Box(fetch(w,f)) }`
		p, d := buildSelectiveFunctions(t, "lib", "", src)
		if !p.Valid() {
			t.Fatal(d.Formatted)
		}
		if tc.bad != "" {
			if len(d.Diagnostics) != 1 || d.Diagnostics[0].Code != "BODY_RESULT_MISMATCH" || len(p.Calls) != 2 {
				t.Error(tc, d.Formatted, len(p.Calls))
				continue
			}
			at := d.Diagnostics[0].Origin.Primary
			if src[at.Start:at.End] != tc.bad {
				t.Error(tc, at)
			}
			continue
		}
		if len(d.Diagnostics) != 0 || len(p.Calls) != 3 {
			t.Error(tc, d.Formatted, len(p.Calls))
		}
	}
}
func TestTransferDependencies(t *testing.T) {
	for _, tc := range []struct {
		body, result, leaf string
		members            []int
		bad                bool
	}{
		{"try relay(w,both)", "!Word", "both", []int{0, 1, 2}, false},
		{"relay(w,both) || other", "!Word", "both", []int{0, 2}, false},
		{"relay(w,both) || both", "!Word", "both", []int{0, 1, 2}, false},
		{"try relay(w,both)", "Word", "both", nil, true},
		{"relay(w,both) || w", "!Word", "leaf(w,both)", nil, false},
		{"try relay(w,both)", "!Word", "leaf(w,both)", nil, false},
	} {
		src := exitBase + `run = fx(w: Word,e: Problem,other: Other,both: (Problem | Other)) { makebox(fetch(w,e,other,both))
 Box(w) }
fetch = fn(w: Word,e: Problem,other: Other,both: (Problem | Other)) ` + tc.result + ` { ` + tc.body + ` }
relay = fn(w: Word,both: (Problem | Other)) !Word { leaf(w,both) }
leaf = fn(w: Word,both: (Problem | Other)) !Word { ` + tc.leaf + ` }`
		p, d := buildSelectiveFunctions(t, "lib", "", src)
		if tc.leaf == "leaf(w,both)" {
			d = expectResultCycle(t, d, "leaf")
		}
		if !p.Valid() {
			t.Fatal(tc, d.Formatted)
		}
		if tc.bad {
			if len(d.Diagnostics) != 1 || d.Diagnostics[0].Code != "BODY_RESULT_MISMATCH" {
				t.Fatal(tc, d.Formatted)
			}
			continue
		}
		if len(d.Diagnostics) != 0 {
			t.Fatal(tc, d.Formatted)
		}
		fn, _ := functionByName(p, "fetch")
		u, _ := p.findType(fn.Result)
		if tc.members == nil {
			if !p.Types.HasOpenError(u) || slices.ContainsFunc(p.Calls, func(c CallExpr) bool { return c.Name == "makebox" }) {
				t.Fatal("premature closure", tc)
			}
			continue
		}
		var want []TypeID
		for _, i := range tc.members {
			want = append(want, fn.Parameters[i].Type)
		}
		if !slices.Equal(u.Elements, want) || len(p.Calls) != 5 {
			t.Error(tc, u.Elements, want, len(p.Calls))
		}
	}
}

func TestTransferNamedUnion(t *testing.T) {
	for _, tc := range []struct {
		annotation, body, result string
		fallback                 bool
	}{
		{"", "try fail(x)", "!Choice", false},
		{"", "return try fail(x)", "!Choice", false},
		{"", "fail(x) || x", "!Choice", false},
		{"", "fail(x) || e", "!Choice", false},
		{"@false\n", "fail(x) || e", "!Choice", true},
		{"@false\n", "fail(x) || w", "!Word", false},
		{"@false\n", "return fail(x) || w", "!Choice", false},
		{"@false\n", "w", "!Choice", false},
	} {
		for _, outer := range []string{"Box", "makebox"} {
			src := exitBase + tc.annotation + `Thing = type(internal.I32)
Choice = Word | Thing
fail = fn(x: Choice) !Choice { x }
fetch = fn(x: Choice,w: Word,e: Problem) ` + tc.result + ` { ` + tc.body + ` }
run = fx(x: Choice,w: Word,e: Problem) { ` + outer + `(fetch(x,w,e)) }`
			p, d := buildSelectiveFunctions(t, "lib", "", src)
			calls := 3
			if tc.body == "w" {
				calls = 2
			}
			if !p.Valid() || len(d.Diagnostics) != 0 || len(p.Calls) != calls {
				t.Error(tc, outer, d.Formatted, len(p.Calls))
				continue
			}
			fn, _ := functionByName(p, "fetch")
			want := []TypeID{fn.Parameters[0].Type}
			if tc.result == "!Word" {
				want[0] = fn.Parameters[1].Type
			}
			if tc.fallback {
				want = append(want, fn.Parameters[2].Type)
			}
			for _, q := range []IndexedProgram{p, p.Query().program} {
				u, _ := q.findType(fn.Result)
				if !slices.Equal(u.Elements, want) || q.Calls[calls-1].Arguments[0].Type != fn.Result {
					t.Error(tc, outer, u.Elements, want)
				}
			}
		}
	}
}

func TestTransferNamedErrorMember(t *testing.T) {
	for _, body := range []string{"try fail(x)", "fail(x) || w", "fail(x) || e", "e"} {
		src := exitBase + `Choice = Word | Problem
fail = fn(x: Choice) !Choice { x }
fetch = fn(x: Choice,w: Word,e: Problem) !Choice { ` + body + ` }
run = fx(x: Choice,w: Word,e: Problem) { Box(fetch(x,w,e)) }`
		p, d := buildSelectiveFunctions(t, "lib", "", src)
		fn, _ := functionByName(p, "fetch")
		u, _ := p.findType(fn.Result)
		if !p.Valid() || len(d.Diagnostics) != 0 || !slices.Equal(u.Elements, []TypeID{fn.Parameters[0].Type}) || p.Calls[len(p.Calls)-1].Name != "Box" {
			t.Error(body, d.Formatted, u.Elements)
		}
	}
}

func TestTransferNil(t *testing.T) {
	for _, tc := range []struct {
		body, result string
		bad          bool
	}{
		{"read(w) || w", "!Word", false},
		{"try read(w)", "!Word", true},
		{"try read(w)", "?Word", false},
		{"try read(w)", "Word", true},
	} {
		src := exitBase + `read = fn(w: Word) ?Word { w }
fetch = fn(w: Word) ` + tc.result + ` { ` + tc.body + ` }`
		p, d := buildSelectiveFunctions(t, "lib", "", src)
		if !p.Valid() || len(p.Calls) != 1 {
			t.Fatal(tc, d.Formatted)
		}
		if tc.bad {
			if len(d.Diagnostics) != 1 || d.Diagnostics[0].Code != "BODY_RESULT_MISMATCH" {
				t.Error(tc, d.Formatted)
			}
			continue
		}
		fn, _ := functionByName(p, "fetch")
		u, _ := p.findType(fn.Result)
		if len(d.Diagnostics) != 0 || p.Types.HasOpenError(u) {
			t.Error(tc, d.Formatted)
		}
	}
}
