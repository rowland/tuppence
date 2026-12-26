package ir

import (
	"slices"
	"strings"
	"testing"
)

func TestConstructorTransfer(t *testing.T) {
	for _, head := range []string{"Pair", "Pair.new"} {
		for _, rev := range []bool{false, true} {
			for _, tc := range []struct {
				body, calls string
				esc         int
			}{
				{"C(try read(e))", "read new", 1},
				{"C(read(e) || w)", "read new", 0},
				{"return C(x: try read(e) || o)", "read new", 2},
				{"v = C(try read(e))\n v", "read new", 1},
				{"v = C(w)\n try v", "new", 0},
				{"v = C(w)\n a = v\n return try a", "new", 0},
				{"v = C(w)\n x = try v\n x", "new", 0},
				{"v = try read(e)\n C(v)", "read new", 1},
				{"id(C(id(try read(e))))", "read id new id", 1},
				{"id(C(id(try fail(e))))", "fail", 1},
				{"C(try fail(e))", "fail", 1},
				{"id(try C(w))", "new id", 0},
				{"id(e || C(w))", "new id", 0},
			} {
				body := strings.ReplaceAll(tc.body, "C(", head+"(")
				t.Run(body, func(t *testing.T) {
					defs := `base = fn(e:Problem) !Word { e }
read = fn(e:Problem) !Word { base(e) }
fail = fn(e:Problem) error { e }
id[t] = fn(x:t) t { x }
`
					use := `fetch = fn(w:Word,e:Problem,o:Other) !Pair { ` + body + ` }
run = fx(w:Word,e:Problem,o:Other) { Box(fetch(w,e,o)) }
`
					src := defs + use
					names := "base " + tc.calls + " fetch Box"
					if rev {
						src = use + defs
						names = tc.calls + " fetch Box base"
					}
					p, d := buildSelectiveFunctions(t, "lib", "", exitBase+"Pair = type(x:Word)\n"+src)
					f, _ := functionByName(p, "fetch")
					if tc.calls == "fail" {
						checkNoArgumentValue(t, p, d, strings.Replace(names, " fetch Box", " fetch", 1))
						return
					}
					if !p.Valid() || len(d.Diagnostics) > 0 || f.StraightLine != nil {
						t.Fatal(d.Formatted)
					}
					for _, q := range []IndexedProgram{p, p.Query().program} {
						u, _ := q.findType(f.Result)
						pair, ok := q.ResolveTypeName(ScopeID(q.PrimaryModule), "Pair")
						if !ok {
							t.Fatal("Pair not found")
						}
						want := []TypeID{pair}
						if tc.esc > 0 {
							want = append(want, f.Parameters[tc.esc].Type)
						}
						var seen []string
						for _, c := range q.Calls {
							seen = append(seen, c.Name)
							if c.Name == "new" {
								got, _ := q.resolvedCallResult(c, true)
								if got != want[0] || c.Qualifier != "Pair" || c.Shorthand != (head == "Pair") || c.Arguments[0].Type != f.Parameters[0].Type {
									t.Fatal("bad constructor", got, c)
								}
							}
							if c.Name == "Box" && c.Arguments[0].Type != f.Result {
								t.Fatal("wrong product")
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
func TestConstructorTransferBoundary(t *testing.T) {
	for _, head := range []string{"Pair", "Pair.new"} {
		for _, tc := range []struct {
			body, code, span string
			closed           bool
		}{
			{"id(id(w || C(w)))", "", "", true},
			{"C(read(e) || o)", "TUPLE_CONSTRUCTOR_ARGUMENTS", "C(read(e) || o)", false},
			{"C(try cycle(e))", "", "", false},
			{"C(try missing)", "BODY_UNDEFINED_IDENTIFIER", "missing", false},
			{"id(C(try fail(e)))", "BODY_ARGUMENT_NO_VALUE", "try fail(e)", false},
			{"v = try read(e)\n id(C(id(try fail(e))))", "BODY_ARGUMENT_NO_VALUE", "try fail(e)", false},
			{"C(w || wrong(e))", "BODY_CALL_UNRESOLVED", "wrong(e)", false},
			{"C(try read(e))", "BODY_RESULT_MISMATCH", "C(try read(e))", false},
			{"id(id(try Problem()))", "BODY_ARGUMENT_NO_VALUE", "try Problem()", false},
			{"id(id(try Problem.new()))", "BODY_ARGUMENT_NO_VALUE", "try Problem.new()", false},
			{"v = Problem()\n try v", "", "", true},
			{"v = Problem.new()\n try v", "", "", true},
			{"id(try C(*))", "PARSED_CALL_ARGS_UNSUPPORTED", "id(try C(*))", false},
			{"try Unknown.new(missing)", "PARSED_CALL_ARGS_UNSUPPORTED", "Unknown.new(missing)", false},
			{"try Box.new(missing)", "TUPLE_CONSTRUCTOR_ARGUMENTS", "Box", false},
			{"w || Box.new(missing)", "TUPLE_CONSTRUCTOR_ARGUMENTS", "Box", false},
		} {
			body := strings.ReplaceAll(tc.body, "C(", head+"(")
			src := exitBase + `Pair = type(x:Word)
id[t] = fn(x:t) t { x }
read = fn(e:Problem) !Word { e }
fail = fn(e:Problem) error { e }
wrong = fn(w:Word) Word { w }
cycle = fn(e:Problem) !Word { cycle(e) }
fetch = fn(w:Word,e:Problem,o:Other) !Word { ` + body + ` }
run = fx(w:Word,e:Problem,o:Other) { Box(fetch(w,e,o))
 Box(w) }`
			p, d := buildSelectiveFunctions(t, "lib", "", src)
			d = expectResultCycle(t, d, "cycle")
			f, _ := functionByName(p, "fetch")
			u, _ := p.findType(f.Result)
			if !p.Valid() || tc.closed == p.Types.HasOpenError(u) || !(tc.code == "" && len(d.Diagnostics) == 0 || len(d.Diagnostics) == 1 && d.Diagnostics[0].Code == tc.code) {
				t.Error(body, d.Formatted, u.Elements)
				continue
			}
			if tc.code != "" {
				s := d.Diagnostics[0].Origin.Primary
				if src[s.Start:s.End] != strings.ReplaceAll(tc.span, "C(", head+"(") {
					t.Error(body, src[s.Start:s.End])
				}
			}
			if tc.closed {
				want := []TypeID{f.Parameters[0].Type}
				if !strings.Contains(body, "w ||") {
					want = append(want, f.Parameters[1].Type)
				}
				if !slices.Equal(u.Elements, want) {
					t.Error(body, want, u.Elements)
				}
			}
			var dep, sib int
			for _, c := range p.Calls {
				if c.Name == "Box" {
					if c.Arguments[0].Type == f.Result {
						dep++
					} else if c.Arguments[0].Type == f.Parameters[0].Type {
						sib++
					}
				}
			}
			if sib != 1 || tc.closed != (dep == 1) {
				t.Error(body, dep, sib)
			}
		}
	}
}
func TestConstructorTransferSibling(t *testing.T) {
	for _, head := range []string{"Pair", "Pair.new"} {
		for _, producer := range []string{"base(e)", "later(e)"} {
			for _, body := range []string{"C(y: try read(o), x: later(e))", "C(y: try read(o), x: try read(o))"} {
				src := exitBase + `Choice = Word | Problem
Pair = type(x:Choice,y:Word)
fetch = fn(e:Problem,o:Other) !Pair { ` + strings.ReplaceAll(body, "C(", head+"(") + ` }
run = fx(e:Problem,o:Other) { Box(fetch(e,o)) }
later = fn(e:Problem) !Word { ` + producer + ` }
base = fn(e:Problem) !Word { e }
read = fn(o:Other) !Word { o }`
				p, d := buildSelectiveFunctions(t, "lib", "", src)
				if producer == "later(e)" {
					d = expectResultCycle(t, d, "later")
				}
				f, _ := functionByName(p, "fetch")
				u, _ := p.findType(f.Result)
				stalled := producer == "later(e)" && strings.Contains(body, "later")
				if !p.Valid() || len(d.Diagnostics) > 0 || p.Types.HasOpenError(u) != stalled {
					t.Error(head, producer, body, d.Formatted, u.Elements)
					continue
				}
				var box, ctors int
				for _, c := range p.Calls {
					if c.Name == "new" {
						ctors++
						if len(c.Arguments) != 2 || c.Arguments[0].FromCall.Valid() || c.Arguments[1].FromCall.Valid() != strings.Contains(body, "later") {
							t.Error(body, c.Arguments)
						}
					}
					if c.Name == "Box" {
						box++
					}
				}
				if stalled && ctors != 0 || !stalled && (ctors != 1 || box != 1 || len(u.Elements) != 2 || u.Elements[1] != f.Parameters[1].Type) || stalled && box != 0 {
					t.Error(head, producer, body, box, u.Elements)
				}
			}
		}
	}
}
