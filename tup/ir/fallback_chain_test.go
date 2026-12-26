package ir

import (
	"slices"
	"strings"
	"testing"
)

func TestFallbackChain(t *testing.T) {
	for _, tc := range []struct {
		body, first string
		other       bool
		calls       string
	}{
		{"first(w,e) || last(o)", "e", true, "first last"},
		{"first(w,e) || last(o)", "w", false, "first last"},
		{"first(w,e) || last(o) || w", "e", false, "first last"},
		{"first(w,e) || e || last(o)", "e", true, "first last"},
		{"first(w,e) || try last(o)", "e", true, "first last"},
		{"try first(w,e) || last(o)", "e", true, "first last"},
		{"a = first(w,e)\n b = a\n b || last(o)", "e", true, "first last"},
		{"a = last(o)\n first(w,e) || a", "e", true, "last first"},
		{"a = first(w,e)\n a || a || last(o)", "e", true, "first last"},
		{"first(w,e) || first(w,e) || last(o)", "e", true, "first first last"},
	} {
		for _, outer := range []string{"Box", "makebox"} {
			for _, rev := range []bool{false, true} {
				for _, ret := range []string{"", "return "} {
					t.Run(outer+"/"+ret+tc.body, func(t *testing.T) {
						defs := `first = fn(w: Word,e: Problem) !Word { ` + tc.first + ` }
last = fn(o: Other) error { o }
`
						i := strings.LastIndex(tc.body, "\n") + 1
						fetch := `fetch = fn(w: Word,e: Problem,o: Other) !Word { ` + tc.body[:i] + ret + tc.body[i:] + ` }
`
						caller := `run = fx(w: Word,e: Problem,o: Other) { ` + outer + `(fetch(w,e,o)) }
`
						src := defs + fetch + caller
						names := tc.calls + " fetch " + outer
						if rev {
							src = caller + fetch + defs
							names = "fetch " + outer + " " + tc.calls
						}
						p, d := buildSelectiveFunctions(t, "lib", "", exitBase+src)
						if !p.Valid() || len(d.Diagnostics) != 0 {
							t.Fatal(d.Formatted)
						}
						f, _ := functionByName(p, "fetch")
						want := []TypeID{f.Parameters[0].Type}
						if tc.other {
							want = append(want, f.Parameters[2].Type)
						}
						for _, q := range []IndexedProgram{p, p.Query().program} {
							u, _ := q.findType(f.Result)
							var seen []string
							for _, c := range q.Calls {
								seen = append(seen, c.Name)
								if c.Name == outer {
									id, _ := q.resolvedCallResult(c, true)
									b, _ := q.findType(id)
									if b.Application == nil || b.Application.Arguments[0] != f.Result || !q.validGeneratedConstructor(b) {
										t.Fatal("bad product")
									}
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
}
func TestFallbackReadiness(t *testing.T) {
	for _, tc := range []struct {
		left, right   string
		closed, other bool
	}{
		{"e", "o", true, true},
		{"e", "right(o)", false, false},
		{"w", "right(o)", true, false},
		{"left(w,e)", "o", false, false},
	} {
		for _, alias := range []bool{false, true} {
			body := "left(w,e) || right(o)"
			if alias {
				body = "a = left(w,e)\n b = right(o)\n a || b"
			}
			src := exitBase + `run = fx(w: Word,e: Problem,o: Other) { Box(fetch(w,e,o))
 Box(w) }
fetch = fn(w: Word,e: Problem,o: Other) !Word { ` + body + ` }
left = fn(w: Word,e: Problem) !Word { base(w,e) }
right = fn(o: Other) error { mid(o) }
mid = fn(o: Other) error { leaf(o) }
base = fn(w: Word,e: Problem) !Word { ` + tc.left + ` }
leaf = fn(o: Other) error { ` + tc.right + ` }`
			p, d := buildSelectiveFunctions(t, "lib", "", src)
			var chain string
			switch {
			case tc.right == "right(o)":
				chain = "right -> mid -> leaf -> right"
			case tc.left == "left(w,e)":
				chain = "left -> base -> left"
			}
			if !p.Valid() || (chain == "" && len(d.Diagnostics) != 0) ||
				(chain != "" && (len(d.Diagnostics) != 1 || d.Diagnostics[0].Code != "RESULT_INFERENCE_CYCLE" || !strings.Contains(d.Diagnostics[0].Message, chain))) {
				t.Fatal(tc, d.Formatted)
			}
			f, _ := functionByName(p, "fetch")
			u, _ := p.findType(f.Result)
			if tc.closed == p.Types.HasOpenError(u) || tc.other != slices.Contains(u.Elements, f.Parameters[2].Type) {
				t.Error(tc, alias, u.Elements)
			}
			var sibling, dependent int
			for _, c := range p.Calls {
				if c.Name == "Box" {
					switch c.Arguments[0].Type {
					case f.Result:
						dependent++
					case f.Parameters[0].Type:
						sibling++
					}
				}
			}
			if sibling != 1 || tc.closed != (dependent == 1) {
				t.Fatal(tc, alias, sibling, dependent)
			}
		}
	}
}

func TestFallbackRejected(t *testing.T) {
	for _, tc := range []struct{ body, code, span string }{
		{"first(e) || last(w)", "BODY_RESULT_MISMATCH", "w"},
		{"first(e) || missing", "BODY_UNDEFINED_IDENTIFIER", "missing"},
		{"first(e) || last[Missing](w)", "TYPE_NOT_FOUND", "Missing"},
	} {
		src := exitBase + `first = fn(e:Problem) !Word { e }
fetch = fn(w: Word,e: Problem) !Word { ` + tc.body + ` }
run = fx(w:Word,e:Problem) { Box(fetch(w,e))
 Box(w) }
`
		if tc.code == "BODY_RESULT_MISMATCH" {
			src += `last = fn(w:Word) error { w }`
		} else {
			src += `last[t] = fn(w:t) t { w }`
		}
		p, d := buildSelectiveFunctions(t, "lib", "", src)
		if !p.Valid() || len(d.Diagnostics) != 1 || d.Diagnostics[0].Code != tc.code {
			t.Error(tc, d.Formatted)
			continue
		}
		at := d.Diagnostics[0].Origin.Primary
		if src[at.Start:at.End] != tc.span {
			t.Error(d.Formatted)
		}
		f, _ := functionByName(p, "fetch")
		for _, u := range p.Types {
			if u.Application != nil && u.Application.Arguments[0] == f.Result {
				t.Error("published failed dependency")
			}
		}
	}
}
func TestFallbackFinalValue(t *testing.T) {
	for _, tc := range []struct{ body, leaf, span string }{
		{"first(e) || last(w)", "!Word { w }", "last(w)"},
		{"first(e) || try last(w)", "!Word { w }", ""},
		{"first(e) || last(w)", "error { w }", "w"},
	} {
		src := exitBase + `first = fn(e: Problem) !Word { e }
fetch = fn(w: Word,e: Problem) Word { ` + tc.body + ` }
last = fn(w: Word) ` + tc.leaf
		p, d := buildSelectiveFunctions(t, "lib", "", src)
		if !p.Valid() || len(p.Calls) != 2 {
			t.Fatal(tc, d.Formatted)
		}
		if tc.span == "" && len(d.Diagnostics) == 0 {
			continue
		}
		if len(d.Diagnostics) != 1 || d.Diagnostics[0].Code != "BODY_RESULT_MISMATCH" {
			t.Error(tc, d.Formatted)
			continue
		}
		at := d.Diagnostics[0].Origin.Primary
		if src[at.Start:at.End] != tc.span {
			t.Error(tc, d.Formatted)
		}
	}
}
