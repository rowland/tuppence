package ir

import (
	"slices"
	"strings"
	"testing"
)

func TestInitializerExit(t *testing.T) {
	for _, tc := range []struct {
		body   string
		errors []int
		calls  string
	}{
		{"v = try first(e)\n keep(v)", []int{1}, "first keep"},
		{"v = first(e) || w\n keep(v)", nil, "first keep"},
		{"v = first(e) || o\n v", []int{2}, "first"},
		{"v = first(e) || o\n a = v\n a || w", nil, "first"},
		{"v = first(e) || o\n take(v,w)", nil, "first take"},
		{"v = try first(e) || o\n keep(v)", []int{2}, "first keep"},
		{"v = try first(e)\n a = try second(o)\n both(v,a)", []int{1, 2}, "first second both"},
		{"v = try first(e)\n a = v\n return both(v,a)", []int{1}, "first both"},
		{"v = first(e) || second(o)\n return try v", []int{2}, "first second"},
		{"v = first(e) || second(o)\n a = try v\n keep(a)", []int{2}, "first second keep"},
	} {
		for _, rev := range []bool{false, true} {
			for _, outer := range []string{"Box", "makebox"} {
				t.Run(tc.body+"/"+outer, func(t *testing.T) {
					defs := `base = fn(e:Problem) !Word { e }
first = fn(e:Problem) !Word { base(e) }
second = fn(o:Other) !Word { o }
keep = fn(x:Word) Word { x }
both = fn(x:Word,y:Word) Word { x }
take = fn(x:(Word | Other),w:Word) Word { w }
`
					uses := `fetch = fn(w:Word,e:Problem,o:Other) !Word { ` + tc.body + ` }
run = fx(w:Word,e:Problem,o:Other) { ` + outer + `(fetch(w,e,o)) }
`
					src := defs + uses
					names := "base " + tc.calls + " fetch " + outer
					if rev {
						src = uses + defs
						names = tc.calls + " fetch " + outer + " base"
					}
					p, d := buildSelectiveFunctions(t, "lib", "", exitBase+src)
					if !p.Valid() || len(d.Diagnostics) > 0 {
						t.Fatal(d.Formatted)
					}
					f, _ := functionByName(p, "fetch")
					want := []TypeID{f.Parameters[0].Type}
					for _, i := range tc.errors {
						want = append(want, f.Parameters[i].Type)
					}
					for _, q := range []IndexedProgram{p, p.Query().program} {
						u, _ := q.findType(f.Result)
						var seen []string
						for _, c := range q.Calls {
							seen = append(seen, c.Name)
							if c.Name == outer {
								id, _ := q.resolvedCallResult(c, true)
								product, _ := q.findType(id)
								if c.Arguments[0].Type != f.Result || product.Application == nil || !slices.Equal(product.Application.Arguments, []TypeID{f.Result}) || !q.validGeneratedConstructor(product) {
									t.Fatal("bad product")
								}
							}
							if c.Name == "keep" && c.Arguments[0].Type != want[0] {
								t.Fatal("not narrowed")
							}
						}
						if !slices.Equal(want, u.Elements) || strings.Join(seen, " ") != names || f.StraightLine != nil {
							t.Fatal(want, u.Elements, names, seen)
						}
					}
				})
			}
		}
	}
}
func TestInitializerBoundary(t *testing.T) {
	for _, tc := range []struct {
		result, body, code, span string
		open                     bool
	}{
		{"!Word", "v = first(e) || maybe(w)\n keep(v)", "BODY_CALL_UNRESOLVED", "keep(v)", true},
		{"Word", "v = try first(e)\n keep(v)", "BODY_RESULT_MISMATCH", "first(e)", false},
		{"!Word", "v = first(e) || o\n keep(v)", "BODY_CALL_UNRESOLVED", "keep(v)", true},
		{"!Word", "v = try first(e)\n o", "", "", false},
		{"!Word", "v = try first(e)\n bad", "BODY_RESULT_MISMATCH", "bad", true},
		{"!Word", "v = try cycle(e)\n keep(v)", "", "", true},
		{"!Word", "v = first(e) || cycle(e)\n v", "", "", true},
		{"!Word", "v = w || cycle(e)\n keep(v)", "", "", false},
		{"!Word", "v = try missing\n keep(v)", "BODY_UNDEFINED_IDENTIFIER", "missing", true},
		{"!Word", "v = try fail(e)\n o", "", "", false},
	} {
		src := exitBase + `Bad = type(internal.I64)
first = fn(e:Problem) !Word { e }
maybe = fn(w:Word) !Word { w }
cycle = fn(e:Problem) !Word { cycle(e) }
fail = fn(e:Problem) error { e }
keep = fn(v:Word) Word { v }
fetch = fn(w:Word,e:Problem,o:Other,bad:Bad) ` + tc.result + ` { ` + tc.body + ` }
run = fx(w:Word,e:Problem,o:Other,bad:Bad) { Box(fetch(w,e,o,bad))
 Box(w) }`
		p, d := buildSelectiveFunctions(t, "lib", "", src)
		f, _ := functionByName(p, "fetch")
		u, _ := p.findType(f.Result)
		if !p.Valid() || f.StraightLine != nil || tc.open != p.Types.HasOpenError(u) || !(tc.code == "" && len(d.Diagnostics) == 0 || len(d.Diagnostics) == 1 && d.Diagnostics[0].Code == tc.code) {
			t.Error(tc, d.Formatted, u.Elements)
			continue
		}
		if tc.code != "" {
			s := d.Diagnostics[0].Origin.Primary
			if src[s.Start:s.End] != tc.span {
				t.Error(tc, src[s.Start:s.End])
			}
		}
		if strings.Contains(tc.body, "try fail") && !slices.Equal(u.Elements, []TypeID{f.Parameters[0].Type, f.Parameters[1].Type}) {
			t.Error("unreachable tail", u.Elements)
		}
		if strings.HasSuffix(tc.body, "\n o") && strings.Contains(tc.body, "try first") && !slices.Equal(u.Elements, []TypeID{f.Parameters[0].Type, f.Parameters[1].Type, f.Parameters[2].Type}) {
			t.Error("missing early or final exit", u.Elements)
		}
		if tc.open {
			n := 0
			for _, c := range p.Calls {
				if c.Name == "Box" {
					n++
					if c.Arguments[0].Type != f.Parameters[0].Type {
						t.Error("dependent consumer")
					}
				}
			}
			if n != 1 {
				t.Error("lost sibling", tc)
			}
		}
	}
}
func TestInitializerIdentity(t *testing.T) {
	for _, tc := range []struct {
		body string
		slot int
	}{
		{"v = try first(x)\n keep(v)", 0},
		{"v = try flag(f)\n keep(v)", 1},
		{"v = flag(f) || w\n keep(v)", 2},
		{"v = try maybe(w)\n keep(v)", 2},
		{"v = first(x) || w\n keep(v)", 0},
	} {
		src := exitBase + `Thing = type(internal.I32)
Choice = Word | Thing
@false
Flag = type(internal.I64)
first = fn(x:Choice) !Choice { x }
flag = fn(f:Flag) !Flag { f }
maybe = fn(w:Word) !Word { w }
keep[t] = fn(x:t) t { x }
fetch = fn(x:Choice,f:Flag,w:Word) (Choice | Flag | error) { ` + tc.body + ` }
`
		p, d := buildSelectiveFunctions(t, "lib", "", src)
		f, _ := functionByName(p, "fetch")
		u, _ := p.findType(f.Result)
		if !p.Valid() || len(d.Diagnostics) > 0 || len(p.Calls) != 2 || p.Types.HasOpenError(u) {
			t.Error(tc, d.Formatted, len(p.Calls), u.Elements)
			continue
		}
		if got := p.Calls[1].Arguments[0].Type; got != f.Parameters[tc.slot].Type {
			t.Error(tc, got, f.Parameters[tc.slot].Type)
		}
	}
}
func TestInitializerSibling(t *testing.T) {
	for _, tail := range []string{"bad", "first(e) || bad"} {
		src := exitBase + `Bad = type(internal.I32)
first = fn(e:Problem) !Word { e }
fetch = fn(e:Problem,bad:Bad) !Word {
 v = try missing
 ` + tail + `
}`
		p, d := buildSelectiveFunctions(t, "lib", "", src)
		f, _ := functionByName(p, "fetch")
		u, _ := p.findType(f.Result)
		if !p.Valid() || !p.Types.HasOpenError(u) || len(d.Diagnostics) != 2 || d.Diagnostics[0].Code != "BODY_UNDEFINED_IDENTIFIER" || d.Diagnostics[1].Code != "BODY_RESULT_MISMATCH" {
			t.Error(tail, d.Formatted, u.Elements)
		}
	}
}
