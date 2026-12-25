package ir

import (
	"slices"
	"strings"
	"testing"
)

const branchBase = exitBase + `@bool
Bool = type(internal.BOOL)
true? = fn(b:Bool) Bool { b }
Bad = type(internal.I32)
`

func TestBranchExit(t *testing.T) {
	for _, rev := range []bool{false, true} {
		for _, tc := range []struct {
			body   string
			errors []int
		}{
			{"if b { return e }\n w", []int{2}},
			{"if b { e } else { o }", []int{2, 3}},
			{"if b { return e }\n if c { return o }\n return w", []int{2, 3}},
			{"if b { return second(o) } else if c { first(e) } else { w }", []int{3, 2}},
			{"if b { return first(e) }\n first(e)", []int{2}},
			{"if w { return e }\n cycle(o)", []int{2}},
			{"if e { return cycle(o) }\n w", nil},
			{"if b { first(e) || w } else { try second(o) }", []int{3}},
			{"if b { return first(e) || o }\n w", []int{3}},
			{"v = try first(e)\n if c { return second(o) }\n v", []int{2, 3}},
			{"x = first(e)\n if x { return o }\n w", []int{3}},
			{"if e { o } else { w }", nil},
			{"if b { return e }\n if c { first(e) } else { o }", []int{2, 3}},
			{"if b { return w || cycle(o) }\n w", nil},
			{"if w { return w }\n second(o)", nil},
			{"if b { return w }\n if c { return second(o) }\n first(e)", []int{3, 2}},
		} {
			t.Run(tc.body, func(t *testing.T) {
				defs := `first = fn(e:Problem) !Word { base(e) }
base = fn(e:Problem) !Word { e }
second = fn(o:Other) !Word { o }
cycle = fn(o:Other) !Word { cycle(o) }
`
				use := `fetch = fn(w:Word,b:Bool,e:Problem,o:Other,c:Bool) !Word { ` + tc.body + ` }
run = fx(w:Word,b:Bool,e:Problem,o:Other,c:Bool) { Box(fetch(w,b,e,o,c)) }
`
				src := defs + use
				if rev {
					src = use + defs
				}
				p, d := buildSelectiveFunctions(t, "lib", "", branchBase+src)
				f, _ := functionByName(p, "fetch")
				if !p.Valid() || len(d.Diagnostics) > 0 || f.StraightLine != nil || f.Conditional != nil {
					t.Fatal(d.Formatted)
				}
				want := []TypeID{f.Parameters[0].Type}
				for _, i := range tc.errors {
					want = append(want, f.Parameters[i].Type)
				}
				for _, q := range []IndexedProgram{p, p.Query().program} {
					u, _ := q.findType(f.Result)
					boxes := 0
					for _, call := range q.Calls {
						if call.Name == "Box" && call.Arguments[0].Type == f.Result {
							boxes++
						}
					}
					if !slices.Equal(u.Elements, want) || boxes != 1 {
						t.Error(want, u.Elements, boxes)
					}
				}
			})
		}
	}
}
func TestBranchExitBoundary(t *testing.T) {
	for _, tc := range []struct{ body, code, at string }{
		{"x = cycle(e)\n if b { return bad }\n if x { return e }\n w", "BODY_RESULT_MISMATCH", "bad"},
		{"if missing { return e }\n w", "BODY_UNDEFINED_IDENTIFIER", "missing"},
		{"if b { return bad }\n e", "BODY_RESULT_MISMATCH", "bad"},
		{"if b { return e }\n bad", "BODY_RESULT_MISMATCH", "bad"},
		{"if w { return e }\n wrong(e)", "BODY_CALL_UNRESOLVED", "wrong(e)"},
		{"if e { return missing }\n w", "BODY_UNDEFINED_IDENTIFIER", "missing"},
		{"if b { cycle(e) } else { w }", "", ""},
		{"x = cycle(e)\n if x { return e }\n w", "", ""},
	} {
		src := branchBase + `cycle = fn(e:Problem) !Word { cycle(e) }
wrong = fn(w:Word) Word { w }
fetch = fn(w:Word,b:Bool,e:Problem,bad:Bad) !Word { ` + tc.body + ` }
run = fx(w:Word,b:Bool,e:Problem,bad:Bad) { Box(fetch(w,b,e,bad))
 Box(w) }`
		p, d := buildSelectiveFunctions(t, "lib", "", src)
		f, _ := functionByName(p, "fetch")
		u, _ := p.findType(f.Result)
		if !p.Valid() || !p.Types.HasOpenError(u) || !(tc.code == "" && len(d.Diagnostics) == 0 || len(d.Diagnostics) == 1 && d.Diagnostics[0].Code == tc.code) {
			t.Error(tc, d.Formatted, u.Elements)
			continue
		}
		if tc.code != "" {
			at := d.Diagnostics[0].Origin.Primary
			if strings.TrimSpace(src[at.Start:at.End]) != tc.at {
				t.Error(tc, at)
			}
		}
		var boxes []TypeID
		for _, c := range p.Calls {
			if c.Name == "Box" {
				boxes = append(boxes, c.Arguments[0].Type)
			}
		}
		if !slices.Equal(boxes, []TypeID{f.Parameters[0].Type}) {
			t.Error(tc, boxes)
		}
	}
}
func TestBranchExitBareError(t *testing.T) {
	for _, body := range []string{"if b { return e }\n o", "return if b { e } else { o }", "if b { return e } else { return o }"} {
		src := branchBase + `fetch = fn(b:Bool,e:Problem,o:Other) error { ` + body + ` }
run = fx(b:Bool,e:Problem,o:Other) { makebox(fetch(b,e,o)) }`
		p, d := buildSelectiveFunctions(t, "lib", "", src)
		f, _ := functionByName(p, "fetch")
		u, _ := p.findType(f.Result)
		if !p.Valid() || len(d.Diagnostics) > 0 || !slices.Equal(u.Elements, []TypeID{f.Parameters[1].Type, f.Parameters[2].Type}) || len(p.Calls) != 2 || p.Calls[1].Name != "makebox" || p.Calls[1].Arguments[0].Type != f.Result {
			t.Error(body, d.Formatted, u.Elements, len(p.Calls))
		}
	}
}
