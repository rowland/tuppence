package ir

import (
	"slices"
	"strings"
	"testing"
)

func TestNestedTransferTerminalControl(t *testing.T) {
	for _, body := range []string{"w || Pair.new(w)", "v = w || Pair.new(w)\n v", "x = Pair.new(w)\n w || Pair.new(w)"} {
		src := exitBase + `Pair = type(x:Word)
fetch = fn(w:Word,e:Problem) !Word { ` + body + ` }
run = fx(w:Word,e:Problem) { Box(fetch(w,e)) }`
		p, d := buildSelectiveFunctions(t, "lib", "", src)
		f, _ := functionByName(p, "fetch")
		u, _ := p.findType(f.Result)
		if !p.Valid() || len(d.Diagnostics) != 0 || !slices.Equal(u.Elements, []TypeID{f.Parameters[0].Type}) || len(p.Calls) == 0 || p.Calls[len(p.Calls)-1].Name != "Box" {
			t.Error(body, d.Formatted, u.Elements)
		}
	}
}

func TestNestedTransfer(t *testing.T) {
	for _, depth := range []int{2, 4, 16, 64} {
		for _, generic := range []bool{false, true} {
			for _, rev := range []bool{false, true} {
				for _, tc := range []struct {
					prefix, arg, tail string
					esc               int
					stop              bool
				}{
					{"", "try read(e)", "", 1, false},
					{"x = try read(e)\n ", "try read(e)", "", 1, false},
					{"x = try read(e)\n return ", "read(e) || w", "", 1, false},
					{"v = ", "try read(e) || o", "\n v", 2, false},
					{"", "read(e) || w", "", 0, false},
					{"", "try fail(e)", "", 1, true},
				} {
					defs := `base = fn(e:Problem) !Word { e }
read = fn(e:Problem) !Word { base(e) }
fail = fn(e:Problem) error { e }
`
					if generic {
						defs += "keep[t] = fn(x:t) t { x }\n"
					} else {
						defs += "keep = fn(x:Word) Word { x }\n"
					}
					body := tc.prefix + strings.Repeat("keep(", depth) + tc.arg + strings.Repeat(")", depth) + tc.tail
					use := `fetch = fn(w:Word,e:Problem,o:Other) !Word { ` + body + ` }
run = fx(w:Word,e:Problem,o:Other) { Box(fetch(w,e,o)) }
`
					src := defs + use
					if rev {
						src = use + defs
					}
					p, d := buildSelectiveFunctions(t, "lib", "", exitBase+src)
					f, _ := functionByName(p, "fetch")
					if tc.stop {
						expected := "base fail fetch"
						if rev {
							expected = "fail fetch base"
						}
						checkNoArgumentValue(t, p, d, expected)
						continue
					}
					if !p.Valid() || len(d.Diagnostics) != 0 || f.StraightLine != nil {
						t.Fatal(body, d.Formatted)
					}
					want := []TypeID{f.Parameters[0].Type}
					if tc.esc != 0 {
						want = append(want, f.Parameters[tc.esc].Type)
					}
					for _, q := range []IndexedProgram{p, p.Query().program} {
						var prev ExprID
						var n, reads, products int
						u, _ := q.findType(f.Result)
						for _, c := range q.Calls {
							switch c.Name {
							case "keep":
								n++
								a := c.Arguments[0]
								if a.Type != want[0] || a.FromCall != prev || len(q.FindCallCandidates(c)) != 1 {
									t.Fatal(body, n, a, prev)
								}
								prev = c.ID
							case "read", "fail":
								reads++
							case "Box":
								products++
								if c.Arguments[0].Type != f.Result {
									t.Fatal("product")
								}
							}
						}
						if !slices.Equal(want, u.Elements) || products != 1 || reads != strings.Count(body, "read(")+strings.Count(body, "fail(") || n != depth {
							t.Fatal(body, want, u.Elements, products, reads, n)
						}
					}
				}
			}
		}
	}
}
func TestNestedTransferOrder(t *testing.T) {
	for _, tc := range []struct {
		body, calls string
		errors      []int
	}{
		{"both(y: id(try next(o)), x: id(try read(e)))", "next id read id both", []int{2, 1}},
		{"both(id(read(e) || w), id(try next(o)))", "read id next id both", []int{2}},
		{"both(id(try fail(e)), id(try next(o)))", "fail next id", []int{1}},
		{"both(id(try read(e)), id(try fail(e)))", "read id fail", []int{1}},
		{"id(id(read(e) || o))", "read id id", []int{2}},
		{"v = try read(e)\n id(id(v))", "read id id", []int{1}},
		{"v = id(try read(e))\n id(v)", "read id id", []int{1}},
		{"v = id(id(try read(e)))\n id(v)", "read id id id", []int{1}},
	} {
		src := exitBase + `read = fn(e:Problem) !Word { e }
next = fn(o:Other) !Word { o }
fail = fn(e:Problem) error { e }
id[t] = fn(x:t) t { x }
both = fn(x:Word,y:Word) Word { x }
fetch = fn(w:Word,e:Problem,o:Other) !Word { ` + tc.body + ` }
run = fx(w:Word,e:Problem,o:Other) { makebox(fetch(w,e,o)) }`
		p, d := buildSelectiveFunctions(t, "lib", "", src)
		f, _ := functionByName(p, "fetch")
		u, _ := p.findType(f.Result)
		want := []TypeID{f.Parameters[0].Type}
		for _, i := range tc.errors {
			want = append(want, f.Parameters[i].Type)
		}
		var names []string
		for _, c := range p.Calls {
			names = append(names, c.Name)
		}
		if strings.Contains(tc.body, "try fail(") {
			if !p.Valid() || !p.Types.HasOpenError(u) || len(d.Diagnostics) != 1 || d.Diagnostics[0].Code != "BODY_ARGUMENT_NO_VALUE" || strings.Join(names, " ") != tc.calls+" fetch" {
				t.Error(tc.body, d.Formatted, names)
			}
			continue
		}
		if !p.Valid() || len(d.Diagnostics) > 0 || !slices.Equal(want, u.Elements) || strings.Join(names, " ") != tc.calls+" fetch makebox" {
			t.Error(tc.body, d.Formatted, want, u.Elements, names)
		}
	}
}
func TestNestedTransferDelayedMiddle(t *testing.T) {
	for _, producer := range []string{"source(w)", "middle(w)"} {
		for _, binding := range []bool{false, true} {
			body := "id(middle(try read(e)))"
			if binding {
				body = "v = middle(try read(e))\n id(v)"
			}
			src := exitBase + `fetch = fn(w:Word,e:Problem) !Word { ` + body + ` }
run = fx(w:Word,e:Problem) { Box(fetch(w,e)) }
id[t] = fn(x:t) t { x }
middle = fn(w:Word) !Word { ` + producer + ` }
source = fn(w:Word) !Word { w }
read = fn(e:Problem) !Word { e }`
			p, d := buildSelectiveFunctions(t, "lib", "", src)
			f, _ := functionByName(p, "fetch")
			m, _ := functionByName(p, "middle")
			u, _ := p.findType(f.Result)
			stalled := producer == "middle(w)"
			if stalled {
				d = expectResultCycle(t, d, "middle")
			}
			if !p.Valid() || len(d.Diagnostics) > 0 || p.Types.HasOpenError(u) != stalled {
				t.Error(body, producer, d.Formatted, u.Elements)
				continue
			}
			var ids, boxes int
			for _, c := range p.Calls {
				switch c.Name {
				case "id":
					ids++
					if c.Arguments[0].Type != m.Result {
						t.Error("lost singleton identity")
					}
				case "Box":
					boxes++
				}
			}
			if stalled && (ids != 0 || boxes != 0) || !stalled && (ids != 1 || boxes != 1 || !slices.Equal(u.Elements, []TypeID{f.Parameters[0].Type, f.Parameters[1].Type})) {
				t.Error(body, producer, ids, boxes, u.Elements)
			}
		}
	}
}
