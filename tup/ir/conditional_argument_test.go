package ir

import (
	"slices"
	"strings"
	"testing"
)

func TestConditionalArgument(t *testing.T) {
	for _, tc := range []struct {
		body, calls string
		errors      []int
	}{
		{"keep(if b { w } else { return e })", "keep", []int{2}},
		{"keep(if b { return first(e) } else { w })", "first keep", []int{2}},
		{"keep(if b { try first(e) } else { return o })", "first keep", []int{2, 3}},
		{"keep(if b { x = try first(e)\n x } else { w })", "first keep", []int{2}},
		{"v = keep(if b { w } else { return e })\n v", "keep", []int{2}},
		{"keep(keep(if b { return o } else { w }))", "keep keep", []int{3}},
		{"both(y: if b { return o } else { w }, x: try first(e))", "first both", []int{3, 2}},
		{"both(try first(e), if b { return o } else { w })", "first both", []int{2, 3}},
		{"allow(if b { w },w)", "allow", nil},
		{"allow(if b { return e },w)", "allow", []int{2}},
		{"keep(if w { w })", "keep", nil},
		{"keep(if b { keep(if c { w } else { return e }) } else { return o })", "keep keep", []int{2, 3}},
		{"both(if b { return e } else { w }, if c { return o } else { w })", "both", []int{2, 3}},
		{"if e { keep(if b { return o } else { w }) } else { w }", "keep", nil},
		{"x = try first(e)\n keep(if b { x } else { return o })", "first keep", []int{2, 3}},

		{"keep(if b { first(e) || w } else { w })", "first keep", nil},
		{"keep(if b { if c { return e }\n w } else { return o })", "keep", []int{2, 3}},
		{"if b { keep(if c { w } else { return o }) } else { e }", "keep", []int{3, 2}},
		{"x = if b { w } else { return e }\n keep(if c { x } else { return o })", "keep", []int{2, 3}},
	} {
		for _, generic := range []bool{false, true} {
			for _, rev := range []bool{false, true} {
				t.Run(tc.body, func(t *testing.T) {
					defs := `first = fn(e:Problem) !Word { e }
both = fn(x:Word,y:Word) Word { x }
allow = fn(x:?Word,y:Word) Word { y }
`
					if generic {
						defs += "keep[t] = fn(x:t) t { x }\n"
					} else {
						defs += "keep = fn(x:Word) Word { x }\n"
					}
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
						var seen []string
						for i, c := range q.Calls {
							seen = append(seen, c.Name)
							if c.Name == "keep" || c.Name == "both" {
								for _, a := range c.Arguments {
									if a.Type != want[0] || a.FromCall.Valid() && !(i > 0 && q.Calls[i-1].Name == "keep" && a.FromCall == q.Calls[i-1].ID) {
										t.Fatal(a)
									}
								}
							}
							if c.Name == "Box" && c.Arguments[0].Type != f.Result {
								t.Fatal(c)
							}
						}
						if !slices.Equal(want, u.Elements) || !slices.Equal(seen, strings.Fields(tc.calls+" fetch Box")) {
							t.Fatal(want, u.Elements, seen)
						}
					}
				})
			}
		}
	}
}

func TestConditionalArgumentBoundary(t *testing.T) {
	for _, tc := range []struct{ body, code, span string }{
		{"keep(if b { w })", "BODY_CALL_UNRESOLVED", "keep(if b { w })"},
		{"keep(if b { w } else { e })", "BODY_CALL_UNRESOLVED", "keep(if b { w } else { e })"},
		{"keep(if b { w } else { return bad })", "BODY_RESULT_MISMATCH", "bad"},
		{"keep(if b { w } else { cycle(e) })", "", ""},
		{"keep(if b { return cycle(e) } else { w })", "", ""},
		{"keep(if b { missing } else { w })", "BODY_UNDEFINED_IDENTIFIER", "missing"},
		{"keep(if w { w } else { missing })", "BODY_UNDEFINED_IDENTIFIER", "missing"},
		{"both(if b { x = w\n x } else { w },x)", "PARSED_CALL_ARGS_UNSUPPORTED", "both(if b { x = w\n x } else { w },x)"},
		{"v = if b { x = w\n x } else { w }\n both(v,x)", "PARSED_CALL_ARGS_UNSUPPORTED", "both(v,x)"},
		{"both(if b { return e } else { w },if b { cycle(e) } else { w })", "", ""},
		{"both(if b { w } else { return e },if b { w } else { missing })", "BODY_UNDEFINED_IDENTIFIER", "missing"},
	} {
		src := branchBase + `keep = fn(x:Word) Word { x }
both = fn(x:Word,y:Word) Word { x }
cycle = fn(e:Problem) !Word { cycle(e) }
fetch = fn(b:Bool,w:Word,e:Problem,bad:Bad) !Word { ` + tc.body + ` }
run = fx(b:Bool,w:Word,e:Problem,bad:Bad){ Box(fetch(b,w,e,bad)) }`
		p, d := buildSelectiveFunctions(t, "lib", "", src)
		d = expectResultCycle(t, d, "cycle")
		f, _ := functionByName(p, "fetch")
		u, _ := p.findType(f.Result)
		if !p.Valid() || !p.Types.HasOpenError(u) || !(tc.code == "" && len(d.Diagnostics) == 0 || len(d.Diagnostics) == 1 && d.Diagnostics[0].Code == tc.code) {
			t.Error(tc, d.Formatted, u.Elements)
			continue
		}
		if tc.code != "" {
			at := d.Diagnostics[0].Origin.Primary
			if strings.TrimSpace(src[at.Start:at.End]) != tc.span {
				t.Error(tc, src[at.Start:at.End])
			}
		}
		for _, c := range p.Calls {
			if c.Name == "Box" {
				t.Error(tc, c)
			}
		}
	}
}
func TestConditionalArgumentParity(t *testing.T) {
	for _, tc := range []struct {
		expr    string
		members []int
		escapes bool
	}{
		{"if b { w } else { e }", []int{0, 2}, false},
		{"if b { w } else { return e }", []int{0}, true},
		{"if b { w }", []int{0, -1}, false},
		{"if b { return e }", []int{-1}, true},
	} {
		for _, consumer := range []string{"observe", "Box", "Box.new"} {
			for _, bound := range []bool{false, true} {
				prefix, arg := "", tc.expr
				if bound {
					prefix = "x = " + arg + "\n "
					arg = "x"
				}
				body := prefix + "take(" + consumer + "(" + arg + "),w)"
				src := branchBase + `observe[t] = fn(x:t) t { x }
take[t] = fn(x:t,y:Word) Word { y }
fetch = fn(w:Word,b:Bool,e:Problem) !Word { ` + body + ` }
run = fx(w:Word,b:Bool,e:Problem) { makebox(fetch(w,b,e)) }`
				p, d := buildSelectiveFunctions(t, "lib", "", src)
				f, _ := functionByName(p, "fetch")
				want := []TypeID{f.Parameters[0].Type}
				if tc.escapes {
					want = append(want, f.Parameters[2].Type)
				}
				for _, q := range []IndexedProgram{p, p.Query().program} {
					u, _ := q.findType(f.Result)
					count := 4
					if !q.Valid() || len(d.Diagnostics) != 0 || !slices.Equal(u.Elements, want) || len(q.Calls) != count {
						t.Error(tc, body, d.Formatted, u.Elements, len(q.Calls))
						continue
					}

					c := q.Calls[0]
					a := c.Arguments[0]
					if a.FromCall.Valid() || q.Calls[1].Arguments[0].FromCall != c.ID {
						t.Error(body, c)
					}
					ids := []TypeID{a.Type}
					if len(tc.members) > 1 {
						v, _ := q.findType(a.Type)
						ids = v.Elements
					}
					if len(ids) != len(tc.members) {
						t.Error(body, ids)
						continue
					}
					for i, k := range tc.members {
						v, _ := q.findType(ids[i])
						if k < 0 && v.Kind != TypeImplicitNil || k >= 0 && ids[i] != f.Parameters[k].Type {
							t.Error(body, ids)
						}
					}
					if consumer != "observe" {
						v, _ := q.findType(c.Constructed)
						if v.Application == nil || !slices.Equal(v.Application.Arguments, []TypeID{a.Type}) {
							t.Error(body, c)
						}
					}
				}
			}
		}
	}
}

func TestConditionalArgumentNoValue(t *testing.T) {
	for _, tc := range []struct{ call, expr, sibling string }{
		{"keep(@)", "if b { return e } else { return w }", ""},
		{"keep(@)", "if w { return e }", ""},
		{"keep(@)", "if b { return bad } else { return e }", "BODY_RESULT_MISMATCH"},
		{"keep(@)", "if b { return e } else { try e }", ""},
		{"keep(@)", "if b { return e } else { return first(e) }", ""},
		{"v = keep(@)\n w", "if b { return e } else { return w }", ""},
		{"keep(keep(@))", "if b { return e } else { return w }", ""},
		{"keep(if b { keep(@) } else { w })", "if b { return e } else { return w }", ""},
		{"identity(@)", "if b { return e } else { return w }", ""},
		{"Box(@)", "if b { return e } else { return w }", ""},
		{"Box.new(@)", "if b { return e } else { return w }", ""},
		{"both(@,keep(e))", "if b { return e } else { return w }", "BODY_CALL_UNRESOLVED"},
		{"both(@,missing)", "if b { return e } else { return w }", "BODY_UNDEFINED_IDENTIFIER"},
		{"both(@,try first(e))", "if b { return e } else { return w }", ""},
	} {
		body := strings.Replace(tc.call, "@", tc.expr, 1)
		src := branchBase + `keep = fn(x:Word) Word { x }
identity[t] = fn(x:t) t { x }
both = fn(x:Word,y:Word) Word { x }
first = fn(e:Problem) !Word { e }
fetch = fn(b:Bool,w:Word,e:Problem,bad:Bad) !Word { ` + body + ` }
run = fx(b:Bool,w:Word,e:Problem,bad:Bad){ makebox(fetch(b,w,e,bad)) }`
		p, d := buildSelectiveFunctions(t, "lib", "", src)
		f, _ := functionByName(p, "fetch")
		u, _ := p.findType(f.Result)
		var got []string
		for _, diag := range d.Diagnostics {
			got = append(got, diag.Code)
			if diag.Code == "BODY_ARGUMENT_NO_VALUE" {
				at := diag.Origin.Primary
				if strings.TrimSpace(src[at.Start:at.End]) != tc.expr || diag.Severity != SeverityError {
					t.Error(body, at, src[at.Start:at.End])
				}
			}
		}
		if !p.Valid() || !p.Types.HasOpenError(u) || !slices.Equal(got, strings.Fields("BODY_ARGUMENT_NO_VALUE "+tc.sibling)) {
			t.Error(body, d.Formatted, u.Elements)
		}
		for _, c := range p.Calls {
			if c.Name != "first" && c.Name != "fetch" && !(tc.sibling != "" && c.Name == "keep") {
				t.Error(body, c.Name)
			}
		}
	}
}
