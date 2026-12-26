package ir

import (
	"slices"
	"strings"
	"testing"
)

func TestGenericConstructorTransfer(t *testing.T) {
	for _, head := range []string{"Box", "Box.new", "Box[Word]"} {
		for _, rev := range []bool{false, true} {
			for _, tc := range []struct {
				body, calls string
				esc         int
			}{
				{"C(try read(e))", "read Box", 1},
				{"C(read(e) || w)", "read Box", 0},
				{"return C(value: try read(e) || o)", "read Box", 2},
				{"v = C(try read(e))\n v", "read Box", 1},
				{"v = try read(e)\n C(v)", "read Box", 1},
				{"id(C(id(try read(e))))", "read id Box id", 1},
				{"id(C(id(try fail(e))))", "fail", 1},
				{"C(try fail(e))", "fail", 1},
				{"id(try C(w))", "Box id", 0},
			} {
				body := strings.ReplaceAll(tc.body, "C(", head+"(")
				t.Run(body, func(t *testing.T) {
					defs := `base = fn(e:Problem) !Word { e }
read = fn(e:Problem) !Word { base(e) }
fail = fn(e:Problem) error { e }
id[t] = fn(x:t) t { x }
`
					use := `fetch = fn(w:Word,e:Problem,o:Other) !Box[Word] { ` + body + ` }
run = fx(w:Word,e:Problem,o:Other) { makebox(fetch(w,e,o)) }
`
					src := defs + use
					names := "base " + tc.calls + " fetch makebox"
					if rev {
						src = use + defs
						names = tc.calls + " fetch makebox base"
					}
					p, d := buildSelectiveFunctions(t, "lib", "", exitBase+src)
					f, _ := functionByName(p, "fetch")
					if tc.calls == "fail" {
						checkNoArgumentValue(t, p, d, strings.Replace(names, " fetch makebox", " fetch", 1))
						return
					}
					if !p.Valid() || len(d.Diagnostics) > 0 || f.StraightLine != nil {
						t.Fatal(d.Formatted)
					}
					for _, q := range []IndexedProgram{p, p.Query().program} {
						u, _ := q.findType(f.Result)
						want := []TypeID{u.Elements[0]}
						if tc.esc > 0 {
							want = append(want, f.Parameters[tc.esc].Type)
						}
						var seen []string
						for _, c := range q.Calls {
							seen = append(seen, c.Name)
							if c.Name == "Box" {
								v, _ := q.findType(c.Constructed)
								if v.Application == nil || !slices.Equal(v.Application.Arguments, []TypeID{f.Parameters[0].Type}) || !q.validGeneratedConstructor(v) || c.Arguments[0].Type != f.Parameters[0].Type || !q.exactValueType(c.Constructed, want[0]) {
									t.Fatal("bad constructor", c)
								}
							}
							if c.Name == "makebox" && c.Arguments[0].Type != f.Result {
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
func TestGenericConstructorProducts(t *testing.T) {
	for _, head := range []string{"Box", "Box.new"} {
		for _, tc := range []struct {
			body, code string
			fields     int
			esc        int
		}{
			{"take(C(try read(e)),w)", "", 1, 1},
			{"take(C(read(e) || o),w)", "", 2, 0},
			{"take(C(try read(e) || o),w)", "", 1, 2},
			{"v = C(read(e) || o)\n take(v,w)", "", 2, 0},
			{"take(C(try fail(e)),w)", "BODY_ARGUMENT_NO_VALUE", 0, -1},
			{"take(C(try cycle(e)),w)", "", 0, -1},
			{"take(C(try missing),w)", "BODY_UNDEFINED_IDENTIFIER", 0, -1},
			{"take(C(bad: try read(e)),w)", "TUPLE_CONSTRUCTOR_ARGUMENTS", 0, -1},
			{"take(Box[Other](try read(e)),w)", "TUPLE_CONSTRUCTOR_ARGUMENTS", 0, -1},
			{"take(Box[Absent](try cycle(e)),w)", "TYPE_NOT_FOUND", 0, -1},
		} {
			body := strings.ReplaceAll(tc.body, "C(", head+"(")
			src := exitBase + `take[t] = fn(x:t,w:Word) Word { w }
fetch = fn(w:Word,e:Problem,o:Other) !Word { ` + body + ` }
read = fn(e:Problem) !Word { base(e) }
base = fn(e:Problem) !Word { e }
cycle = fn(e:Problem) !Word { cycle(e) }
fail = fn(e:Problem) error { e }`
			p, d := buildSelectiveFunctions(t, "lib", "", src)
			d = expectResultCycle(t, d, "cycle")
			f, _ := functionByName(p, "fetch")
			u, _ := p.findType(f.Result)
			if !p.Valid() || p.Types.HasOpenError(u) != (tc.esc < 0) || !(tc.code == "" && len(d.Diagnostics) == 0 || len(d.Diagnostics) == 1 && d.Diagnostics[0].Code == tc.code) {
				t.Error(body, d.Formatted, u.Elements)
				continue
			}
			want := []TypeID{f.Parameters[0].Type}
			if tc.esc > 0 {
				want = append(want, f.Parameters[tc.esc].Type)
			}
			if tc.esc >= 0 && !slices.Equal(u.Elements, want) {
				t.Error(body, u.Elements)
			}
			products, calls := 0, 0
			for _, v := range p.Types {
				if a := v.Application; a != nil && v.DefaultConstructor.Valid() {
					products++
					arg := a.Arguments[0]
					at := a.FirstUse.Primary
					if int(at.Start) != strings.Index(src, head+"(") || src[at.Start:at.End] != "Box" || !p.validGeneratedConstructor(v) {
						t.Error(body, "first use", at)
					}
					if tc.fields == 1 && arg != f.Parameters[0].Type {
						t.Error(body, arg)
					}
					if tc.fields == 2 {
						joined, _ := p.findType(arg)
						if !slices.Equal(joined.Elements, []TypeID{f.Parameters[0].Type, f.Parameters[2].Type}) {
							t.Error(body, joined.Elements)
						}
					}
				}
			}
			for _, c := range p.Calls {
				if c.Name == "Box" {
					calls++
					if c.Arguments[0].FromCall.Valid() {
						t.Error(body, "wrong producer")
					}
				}
			}
			if products != calls || products > 1 || (tc.fields > 0) != (products == 1) {
				t.Error(body, products, calls)
			}
		}
	}
}
func TestGenericConstructorSibling(t *testing.T) {
	for _, head := range []string{"Duo", "Duo.new"} {
		for _, producer := range []string{"base(e)", "later(e)"} {
			src := exitBase + `Duo[a,b] = type(x:a,y:b)
take[t] = fn(x:t,w:Word) Word { w }
fetch = fn(w:Word,e:Problem,o:Other) !Word { take(` + head + `(y: try read(o), x: later(e)),w) }
later = fn(e:Problem) !Word { ` + producer + ` }
base = fn(e:Problem) !Word { e }
read = fn(o:Other) !Word { o }`
			p, d := buildSelectiveFunctions(t, "lib", "", src)
			if producer == "later(e)" {
				d = expectResultCycle(t, d, "later")
			}
			f, _ := functionByName(p, "fetch")
			u, _ := p.findType(f.Result)
			stalled := producer == "later(e)"
			if !p.Valid() || len(d.Diagnostics) > 0 || p.Types.HasOpenError(u) != stalled {
				t.Error(head, producer, d.Formatted, u.Elements)
				continue
			}
			var seen []string
			for _, c := range p.Calls {
				seen = append(seen, c.Name)
				if c.Name == "Duo" {
					v, _ := p.findType(c.Constructed)
					later, _ := functionByName(p, "later")
					if v.Application == nil || !slices.Equal(v.Application.Arguments, []TypeID{later.Result, f.Parameters[0].Type}) || c.Arguments[0].FromCall.Valid() || c.Arguments[1].FromCall != p.Calls[1].ID {
						t.Error(head, producer, c.Arguments, v.Application)
					}
				}
			}
			if stalled && strings.Join(seen, " ") != "read later later" || !stalled && (strings.Join(seen, " ") != "read later Duo take base" || !slices.Equal(u.Elements, []TypeID{f.Parameters[0].Type, f.Parameters[2].Type})) {
				t.Error(head, producer, seen, u.Elements)
			}
		}
	}
}
