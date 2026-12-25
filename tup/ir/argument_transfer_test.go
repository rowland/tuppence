package ir

import (
	"slices"
	"strings"
	"testing"
)

func TestArgumentTransfer(t *testing.T) {
	for _, tc := range []struct {
		body, calls string
		errors      []int
	}{
		{"keep(read(e) || w)", "read keep", nil},
		{"keep(try read(e))", "read keep", []int{1}},
		{"return keep(try read(e) || o)", "read keep", []int{2}},
		{"v = keep(try read(e))\n v", "read keep", []int{1}},
		{"v = read(e)\n keep(v || w)", "read keep", nil},
		{"both(try read(e), try next(o))", "read next both", []int{1, 2}},
		{"both(y: try next(o), x: try read(e))", "next read both", []int{2, 1}},
		{"accept(read(e) || o,w)", "read accept", nil},
		{"keep(w || cycle(e))", "cycle keep", nil},
		{"keep(try fail(e))", "fail", []int{1}},
	} {
		for _, rev := range []bool{false, true} {
			for _, generic := range []bool{false, true} {
				t.Run(tc.body, func(t *testing.T) {
					defs := `base = fn(e:Problem) !Word { e }
read = fn(e:Problem) !Word { base(e) }
next = fn(o:Other) !Word { o }
fail = fn(e:Problem) error { e }
cycle = fn(e:Problem) !Word { cycle(e) }
both = fn(x:Word,y:Word) Word { x }
accept = fn(x:(Word | Other),w:Word) Word { w }
`
					if generic {
						defs += "keep[t] = fn(x:t) t { x }\n"
					} else {
						defs += "keep = fn(x:Word) Word { x }\n"
					}
					use := `fetch = fn(w:Word,e:Problem,o:Other) !Word { ` + tc.body + ` }
run = fx(w:Word,e:Problem,o:Other) { Box(fetch(w,e,o)) }
`
					src := defs + use
					names := "base cycle " + tc.calls + " fetch Box"
					if rev {
						src = use + defs
						names = tc.calls + " fetch Box base cycle"
					}
					p, d := buildSelectiveFunctions(t, "lib", "", exitBase+src)
					f, _ := functionByName(p, "fetch")
					if !p.Valid() || len(d.Diagnostics) != 0 || f.StraightLine != nil {
						t.Fatal(d.Formatted)
					}
					want := []TypeID{f.Parameters[0].Type}
					for _, i := range tc.errors {
						want = append(want, f.Parameters[i].Type)
					}
					for _, q := range []IndexedProgram{p, p.Query().program} {
						var seen []string
						u, _ := q.findType(f.Result)
						for _, c := range q.Calls {
							seen = append(seen, c.Name)
							if c.Name == "keep" || c.Name == "both" {
								for _, a := range c.Arguments {
									if a.Type != want[0] || a.FromCall.Valid() {
										t.Fatal("bad argument", a)
									}
								}
								if len(q.FindCallCandidates(c)) != 1 {
									t.Fatal("unselected")
								}
							}
							if c.Name == "Box" && c.Arguments[0].Type != f.Result {
								t.Fatal("product")
							}
						}
						if !slices.Equal(want, u.Elements) || strings.Join(seen, " ") != names {
							t.Fatal(want, u.Elements, names, seen)
						}
					}
				})
			}
		}
	}
}
func TestArgumentTransferBoundary(t *testing.T) {
	for _, tc := range []struct{ result, body, code, span string }{
		{"Word", "keep(try read(e))", "BODY_RESULT_MISMATCH", "read(e)"},
		{"!Word", "keep(read(e) || o)", "BODY_CALL_UNRESOLVED", "keep(read(e) || o)"},
		{"!Word", "keep(read(e) || maybe(w))", "BODY_CALL_UNRESOLVED", "keep(read(e) || maybe(w))"},
		{"!Word", "keep(read(e) || missing)", "BODY_UNDEFINED_IDENTIFIER", "missing"},
		{"!Word", "keep(w || wrong(e))", "BODY_CALL_UNRESOLVED", "wrong(e)"},
		{"!Word", "keep(try cycle(e))", "", ""},
		{"!Word", "both(try fail(e), missing)", "BODY_UNDEFINED_IDENTIFIER", "missing"},
		{"!Word", "keep[Absent](try cycle(e))", "TYPE_NOT_FOUND", "Absent"},
		{"!Word", "v = keep(try cycle(e))\n w", "", ""},
		{"!Word", "keep(w || trace(w))", "BODY_EFFECT", "trace(w)"},
		{"!Word", "keep(keep(read(e) || o))", "BODY_CALL_UNRESOLVED", "keep(read(e) || o)"},
		{"!Word", "keep(keep(try cycle(e)))", "", ""},
		{"!Word", "keep(keep(try missing))", "BODY_UNDEFINED_IDENTIFIER", "missing"},
		{"!Word", "keep(keep(keep(read(e) || o)))", "BODY_CALL_UNRESOLVED", "keep(read(e) || o)"},
		{"!Word", "keep[Absent](keep(try cycle(e)))", "TYPE_NOT_FOUND", "Absent"},
		{"!Word", "both(keep(try fail(e)),keep(try missing))", "BODY_UNDEFINED_IDENTIFIER", "missing"},
		{"!Word", "both(keep(try read(e)), 0)", "PARSED_CALL_ARGS_UNSUPPORTED", "keep(try read(e))"},
		{"!Word", "x = try read(e)\n both(keep(try read(e)), 0)", "PARSED_CALL_ARGS_UNSUPPORTED", "keep(try read(e))"},
		{"!Word", "id(Pair(id(try fail(e))))", "PARSED_CALL_ARGS_UNSUPPORTED", "id(try fail(e))"},
		{"!Word", "missing || Pair.new(w)", "BODY_UNDEFINED_IDENTIFIER", "missing"},
		{"!Word", "w || wrong(e) || Pair.new(w)", "BODY_CALL_UNRESOLVED", "wrong(e)"},
		{"!Word", "w || Pair.new(w) || wrong(e)", "BODY_CALL_UNRESOLVED", "wrong(e)"},
		{"!Word", "id(id(w || Pair(w)))", "PARSED_CALL_ARGS_UNSUPPORTED", "id(w || Pair(w))"},
		{"!Word", "id(id(w || Pair.new(w)))", "PARSED_CALL_ARGS_UNSUPPORTED", "id(w || Pair.new(w))"},
		{"!Word", "id(id(try Pair(w)))", "PARSED_CALL_ARGS_UNSUPPORTED", "id(try Pair(w))"},
		{"!Word", "id(id(try Pair.new(w)))", "PARSED_CALL_ARGS_UNSUPPORTED", "id(try Pair.new(w))"},
		{"!Word", "id(id(try Problem()))", "PARSED_CALL_ARGS_UNSUPPORTED", "id(try Problem())"},
		{"!Word", "id(id(try Problem.new()))", "PARSED_CALL_ARGS_UNSUPPORTED", "id(try Problem.new())"},
		{"!Word", "id(Pair.new(id(try fail(e))))", "PARSED_CALL_ARGS_UNSUPPORTED", "id(try fail(e))"},
		{"!Word", "x = try read(e)\n id(Pair(id(try fail(e))))", "PARSED_CALL_ARGS_UNSUPPORTED", "id(try fail(e))"},
		{"!Word", "x = try read(e)\n id(Pair.new(id(try fail(e))))", "PARSED_CALL_ARGS_UNSUPPORTED", "id(try fail(e))"},
	} {
		src := exitBase + `read = fn(e:Problem) !Word { e }
Pair = type(x:Word)
id[t] = fn(x:t) t { x }
fail = fn(e:Problem) error { e }
cycle = fn(e:Problem) !Word { cycle(e) }
maybe = fn(w:Word) !Word { w }
keep = fn(v:Word) Word { v }
both = fn(x:Word,y:Word) Word { x }
wrong = fn(x:Word) Word { x }
trace = fx(x:Word) Word { x }
fetch = fn(w:Word,e:Problem,o:Other) ` + tc.result + ` { ` + tc.body + ` }
run = fx(w:Word,e:Problem,o:Other) { Box(fetch(w,e,o))
 Box(w) }`
		p, d := buildSelectiveFunctions(t, "lib", "", src)
		f, _ := functionByName(p, "fetch")
		u, _ := p.findType(f.Result)
		if !p.Valid() || f.StraightLine != nil || tc.result == "!Word" && !p.Types.HasOpenError(u) || !(tc.code == "" && len(d.Diagnostics) == 0 || len(d.Diagnostics) == 1 && d.Diagnostics[0].Code == tc.code) {
			t.Error(tc, d.Formatted, u.Elements)
			continue
		}
		if tc.code != "" {
			s := d.Diagnostics[0].Origin.Primary
			if src[s.Start:s.End] != tc.span {
				t.Error(tc, src[s.Start:s.End])
			}
		}
		if tc.result == "!Word" {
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
func TestArgumentTransferParity(t *testing.T) {
	for _, arg := range []string{"read(e) || w", "try read(e)", "read(e) || o"} {
		for _, named := range []bool{false, true} {
			for _, head := range []string{"choose", "identity"} {
				body := head + "(" + arg + ")"
				if named {
					body = "v = " + arg + "\n " + head + "(v)"
				}
				src := exitBase + `choose[Word,Word] = fn(v:Word) Word { v }
Choice = Word | Other
choose[Other,Choice] = fn(v:Choice) Other { Other() }
identity[t] = fn(x:t) t { x }
read = fn(e:Problem) !Word { e }
fetch = fn(w:Word,e:Problem,o:Other) !Word { ` + body + ` }
run = fx(w:Word,e:Problem,o:Other) { makebox(fetch(w,e,o)) }
`
				p, d := buildSelectiveFunctions(t, "lib", "", src)
				if !p.Valid() || len(d.Diagnostics) > 0 {
					t.Fatal(body, d.Formatted)
				}
				f, _ := functionByName(p, "fetch")
				u, _ := p.findType(f.Result)
				word := f.Parameters[0].Type
				other := f.Parameters[2].Type
				want := []TypeID{word}
				switch arg {
				case "try read(e)":
					want = append(want, f.Parameters[1].Type)
				case "read(e) || o":
					want = append(want, other)
				}
				if !slices.Equal(want, u.Elements) {
					t.Error(body, want, u.Elements)
				}
				var calls []string
				for _, c := range p.Calls {
					calls = append(calls, c.Name)
					if c.Name != head {
						continue
					}
					got, _ := p.resolvedCallResult(c, true)
					expected := word
					if arg == "read(e) || o" {
						expected = other
						if head == "identity" {
							expected = c.Arguments[0].Type
							v, _ := p.findType(expected)
							if !slices.Equal(v.Elements, want) {
								t.Error(body, v.Elements)
							}
						}
					}
					if !got.Valid() || got != expected {
						t.Error(body, got, expected)
					}
				}
				if strings.Join(calls, " ") != "new read "+head+" fetch makebox" {
					t.Error(body, calls)
				}
			}
		}
	}
}
