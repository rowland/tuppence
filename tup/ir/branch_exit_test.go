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
			{"x = if b { w }\n x || w", nil},
			{"x = if b { return e }\n x || w", []int{2}},
			{"x = if b { try first(e) }\n x || w", []int{2}},
			{"x = if b { return e } else if c { return o }\n x || w", []int{2, 3}},
			{"x = if e { cycle(o) }\n x || w", nil},
			{"x = if w { w }\n keep(x)", nil},
			{"x = if b { w } else if w { w }\n keep(x)", nil},
			{"x = if b { if c { return e } }\n x || w", []int{2}},
			{"if b { x = if c { w }\n return x || w }\n o", []int{3}},
			{"x = if b { e }\n try x || o", []int{3}},
			{"x = if w { return e }\n cycle(o)", []int{2}},
			{"x = if b { return e } else if c { o } else { w }\n x || w", []int{2}},
			{"x = if b { try e } else { w }\n keep(x)", []int{2}},
			{"x = if b { w || cycle(o) } else { w }\n keep(x)", nil},
			{"x = if b { w } else { e }\n if x { return o }\n w", []int{3}},
			{"x = if b { w } else { e }\n y = try x\n keep(y)", []int{2}},
			{"x = if b { y = if c { return e } else { w }\n y } else { return o }\n keep(x)", []int{2, 3}},
			{"if e { x = if b { v = try cycle(o)\n v } else { w }\n w } else { w }", nil},
			{"if e { t = try cycle(o)\n x = if b { y = t\n y } else { w }\n x } else { w }", nil},
			{"if e { t = try cycle(o)\n x = if b { y = t\n w || y } else { w }\n keep(x) } else { w }", nil},
			{"if e { x = if b { return o } else { w }\n keep(x) } else { w }", nil},
			{"x = if b { return o } else { try e }\n y = if b { cycle(o) } else { w }\n y", []int{3, 2}},
			{"x = if b { w } else { return o }\n if c { return e }\n x", []int{3, 2}},
			{"v = try first(e)\n x = if b { v } else { return o }\n keep(x)", []int{2, 3}},
			{"if b { x = if c { w } else { return o }\n return x }\n e", []int{3, 2}},
			{"x = if b { if c { e } else { o } } else { w }\n x || w", nil},
			{"x = if b { return if c { e } else { o } } else { w }\n keep(x)", []int{2, 3}},
			{"x = if b { w } else { w }\n keep(x)", nil},
			{"x = if b { w } else { w }\n z = x\n keep(z)", nil},
			{"x = if b { w } else { e }\n x || w", nil},
			{"x = if b { w } else { return e }\n x || w", []int{2}},
			{"x = if b { w } else { return e }\n keep(x)", []int{2}},
			{"x = if b { return e } else { return o }\n w", []int{2, 3}},
			{"x = if b { try first(e) } else { o }\n x || w", []int{2}},
			{"x = if b { first(e) } else { w }\n try x", []int{2}},
			{"x = if b { first(e) } else { w }\n x || w", nil},
			{"x = if b { if c { return e }\n w } else { v = try second(o)\n v }\n keep(x)", []int{2, 3}},
			{"if b { x = if c { return o } else { w }\n keep(x) } else { e }", []int{3, 2}},
			{"x = if w { w } else { cycle(o) }\n keep(x)", nil},
			{"x = if b { e } else { o }\n y = if c { return x } else { w }\n keep(y)", []int{2, 3}},
			{"if b { if c { e } else { o } } else { w }", []int{2, 3}},
			{"if b { if c { return e } }\n o", []int{2, 3}},
			{"if b { if c { return e } else { return o } }\n w", []int{2, 3}},
			{"if b { x = first(e)\n return x }\n o", []int{2, 3}},
			{"if b { x = try first(e)\n if c { x } else { o } } else { w }", []int{2, 3}},
			{"if b { e } else { x = try second(o)\n x }", []int{2, 3}},
			{"if b { x = try e\n o } else { w }", []int{2}},
			{"if b { x = try e\n w } else { x = try o\n w }", []int{2, 3}},
			{"if e { x = try cycle(o)\n x } else { w }", nil},
			{"if e { x = try cycle(o)\n a = x\n a } else { w }", nil},
			{"if e { x = try cycle(o)\n a = x || w\n z = a\n z } else { w }", nil},
			{"if e { x = try cycle(o)\n a = w || x\n keep(a) } else { w }", nil},
			{"if e { x = try cycle(o)\n a = w || cycle(o)\n keep(a) } else { w }", nil},
			{"if b { stop = try e\n x = try cycle(o)\n y = x\n a = e || w || y\n keep(a) } else { w }", []int{2}},
			{"if b { stop = try e\n x = try cycle(o)\n a = x\n a } else { w }", []int{2}},
			{"if e { x = try cycle(o)\n x || w } else { w }", nil},
			{"if e { x = try cycle(o)\n if x { return o }\n w } else { w }", nil},
			{"if b { x = first(e)\n if c { return x }\n v = try second(o)\n v } else { w }", []int{2, 3}},
			{"if b { w = o\n return w }\n w", []int{3}},
			{"if b { x = try first(e)\n return keep(x) } else { x = try second(o)\n keep(x) }", []int{2, 3}},
			{"if b { x = first(e)\n if x { return o }\n x || w } else { w }", []int{3}},
			{"x = e\n if b { x = o\n return x }\n x", []int{3, 2}},
			{"x = e\n if b { x = first(x)\n a = x\n return a }\n x", []int{2}},
			{"if b { x = o\n if c { x = first(e)\n return x }\n x } else { w }", []int{2, 3}},
			{"if b { x = try first(e)\n return keep(x) }\n w", []int{2}},
			{"if b { x = first(e) || o\n return x }\n w", []int{3}},
			{"if b { x = e\n return x }\n if c { x = o\n return x }\n w", []int{2, 3}},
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
				defs := `keep = fn(x:Word) Word { x }
first = fn(e:Problem) !Word { base(e) }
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
		{"if b { x = e\n return x }\n x", "BODY_UNDEFINED_IDENTIFIER", "x"},
		{"if b { x = w\n x = e\n return x }\n w", "BODY_DUPLICATE_BINDING", "x"},
		{"if b { x = e\n return x } else { x }", "BODY_UNDEFINED_IDENTIFIER", "x"},
		{"if b { x = bad\n if w { return x }\n e } else { w }", "BODY_RESULT_MISMATCH", "x"},
		{"if b { x = cycle(e)\n x } else { w }", "", ""},
		{"x = if b { w }\n wrong(x)", "BODY_CALL_UNRESOLVED", "wrong(x)"},
		{"x = if b { return e }\n x", "BODY_RESULT_MISMATCH", "x"},
		{"x = if b { cycle(e) }\n x || w", "", ""},
		{"x = if b { return bad }\n x || w", "BODY_RESULT_MISMATCH", "bad"},
		{"x = if e { missing }\n x || w", "BODY_UNDEFINED_IDENTIFIER", "missing"},
		{"x = if b { e } else { w }\n if b { return bad }\n x", "BODY_RESULT_MISMATCH", "bad"},
		{"x = if b { return e } else { return w }\n wrong(e)", "BODY_CALL_UNRESOLVED", "wrong(e)"},
		{"x = if b { w } else { cycle(e) }\n w", "", ""},
		{"x = if b { w } else { return cycle(e) }\n x", "", ""},
		{"if e { t = try cycle(e)\n x = if b { y = t\n y } else { w }\n take(x) } else { w }", "", ""},
		{"if e { t = try cycle(e)\n x = if b { y = t\n w || y } else { w }\n take(x) } else { w }", "BODY_CALL_UNRESOLVED", "take(x)"},
		{"if e { t = try cycle(e)\n x = if b { y = t\n take(y) } else { w }\n w } else { w }", "", ""},
		{"if e { x = if b { w } else { w }\n take(x) } else { w }", "BODY_CALL_UNRESOLVED", "take(x)"},
		{"x = if b { return e } else { return w }\n y = if b { w } else { w }\n take(y)", "BODY_CALL_UNRESOLVED", "take(y)"},
		{"if e { x = if b { cycle(e) } else { w }\n take(x) } else { w }", "", ""},
		{"x = if b { w } else { w }\n x = w\n x", "BODY_DUPLICATE_BINDING", "x"},
		{"x = if b { x } else { w }\n x", "BODY_UNDEFINED_IDENTIFIER", "x"},
		{"x = if b { w } else { e }\n wrong(x)", "BODY_CALL_UNRESOLVED", "wrong(x)"},
		{"x = if b { w } else { return bad }\n w", "BODY_RESULT_MISMATCH", "bad"},
		{"x = if b { w } else { cycle(e) }\n x", "", ""},
		{"x = if w { w } else { missing }\n x", "BODY_UNDEFINED_IDENTIFIER", "missing"},
		{"if e { x = try cycle(e)\n a = x\n wrong(a) } else { w }", "", ""},
		{"if e { x = try cycle(e)\n a = x || w\n z = a\n wrong(z) } else { w }", "", ""},
		{"if e { x = try cycle(e)\n a = w || x\n take(a) } else { w }", "BODY_CALL_UNRESOLVED", "take(a)"},
		{"if e { x = try cycle(e)\n a = w || cycle(e)\n take(a) } else { w }", "BODY_CALL_UNRESOLVED", "take(a)"},
		{"if e { x = try cycle(e)\n a = e || x\n take(a) } else { w }", "", ""},
		{"if b { x = try e\n wrong(e) } else { w }", "BODY_CALL_UNRESOLVED", "wrong(e)"},
		{"if b { x = missing\n return x }\n w", "BODY_UNDEFINED_IDENTIFIER", "missing"},
		{"if b { return bad }\n e", "BODY_RESULT_MISMATCH", "bad"},
		{"if b { return e }\n bad", "BODY_RESULT_MISMATCH", "bad"},
		{"if w { return e }\n wrong(e)", "BODY_CALL_UNRESOLVED", "wrong(e)"},
		{"if e { return missing }\n w", "BODY_UNDEFINED_IDENTIFIER", "missing"},
		{"if b { cycle(e) } else { w }", "", ""},
		{"x = cycle(e)\n if x { return e }\n w", "", ""},
	} {
		src := branchBase + `cycle = fn(e:Problem) !Word { cycle(e) }
wrong = fn(w:Word) Word { w }
take = fn(e:Problem) Problem { e }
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
func TestBranchExitDepth(t *testing.T) {
	for _, depth := range []int{2, 8, 64} {
		body := strings.Repeat("if w { x = keep(x)\n ", depth) + "x" + strings.Repeat(" } else { o }", depth)
		src := branchBase + `keep[t] = fn(v:t) t { v }
fetch = fn(w:Word,x:Problem,o:Other) !Word { ` + body + ` }
run = fx(w:Word,x:Problem,o:Other) { makebox(fetch(w,x,o)) }`
		p, d := buildSelectiveFunctions(t, "lib", "", src)
		f, _ := functionByName(p, "fetch")
		u, _ := p.findType(f.Result)
		if !p.Valid() || len(d.Diagnostics) > 0 || !slices.Equal(u.Elements, []TypeID{f.Parameters[0].Type, f.Parameters[1].Type}) || len(p.Calls) != depth+2 {
			t.Fatal(depth, d.Formatted, u.Elements, len(p.Calls))
		}
		for _, c := range p.Calls[:depth] {
			if c.Name != "keep" || c.Arguments[0].Type != f.Parameters[1].Type {
				t.Fatal(depth, c)
			}
		}
	}
}
func TestBranchExitImplicitNil(t *testing.T) {
	for _, core := range []string{"", "@false\nNil = type()\n"} {
		for _, tc := range []struct {
			expr, kind string
			escapes    bool
		}{
			{"if b { w }", "union", false},
			{"if b { return e }", "nil", true},
			{"if e { w }", "nil", false},
			{"if w { w }", "word", false},
			{"if b { if c { w } }", "union", false},
			{"if b { w } else if c { return e }", "union", true},
		} {
			src := branchBase + core + `observe[t] = fn(x:t) t { x }
fetch = fn(b:Bool,c:Bool,w:Word,e:Problem) !Word {
 x = ` + tc.expr + `
 observe(x) || w
}
run = fx(b:Bool,c:Bool,w:Word,e:Problem){ Box(fetch(b,c,w,e)) }`
			p, d := buildSelectiveFunctions(t, "lib", "", src)
			f, _ := functionByName(p, "fetch")
			w, e := f.Parameters[2].Type, f.Parameters[3].Type
			if !p.Valid() || len(d.Diagnostics) != 0 || len(p.Calls) != 3 || p.Calls[0].Name != "observe" || p.Calls[2].Name != "Box" {
				t.Error(core, tc, d.Formatted, len(p.Calls))
				continue
			}
			for _, q := range []IndexedProgram{p, p.Query().program} {
				u, _ := q.findType(f.Result)
				want := []TypeID{w}
				if tc.escapes {
					want = append(want, e)
				}
				if !slices.Equal(u.Elements, want) {
					t.Error(tc, u.Elements)
				}
				id := q.Calls[0].Arguments[0].Type
				if tc.kind == "word" {
					if id != w {
						t.Error(tc, id)
					}
					continue
				}
				if tc.kind == "union" {
					v, _ := q.findType(id)
					if v.Kind != TypeUnion || len(v.Elements) != 2 || v.Elements[0] != w {
						t.Error(tc, v.Elements)
						continue
					}
					id = v.Elements[1]
				}
				v, _ := q.findType(id)
				nilID, _ := q.ResolveTypeName(ScopeID(q.PrimaryModule), "Nil")
				truth, ok := q.PlanTruthTest(id)
				if !ok || truth.Mode != TruthFalse || core == "" && v.Kind != TypeImplicitNil || core != "" && id != nilID {
					t.Error(tc, core, id, v.Kind, nilID)
				}
			}
		}
	}
}
func TestBranchExitNilableSignature(t *testing.T) {
	for _, lib := range []string{"", "@false\nNil: type()\n"} {
		imports := ""
		if lib != "" {
			imports = "(Nil) = import(\"lib\")\n"
		}
		src := imports + branchBase + `take = fn(x:?Word,w:Word) Word { w }
fetch = fn(b:Bool,w:Word) !Word {
 x = if b { w }
 y = if b { x }
 take(y,w)
}
run = fx(b:Bool,w:Word) { Box(fetch(b,w)) }`
		p, d := buildSelectiveFunctions(t, "lib", lib, src)
		f, _ := functionByName(p, "fetch")
		take, _ := functionByName(p, "take")
		u, _ := p.findType(f.Result)
		if !p.Valid() || len(d.Diagnostics) != 0 || len(p.Calls) != 3 || !slices.Equal(u.Elements, []TypeID{f.Parameters[1].Type}) {
			t.Error(lib, d.Formatted, u.Elements, len(p.Calls))
			continue
		}
		for _, q := range []IndexedProgram{p, p.Query().program} {
			actual := q.Calls[0].Arguments[0].Type
			formal := take.Parameters[0].Type
			if !q.exactValueType(actual, formal) {
				t.Error(lib, actual, formal)
			}
			var implicit int
			for _, v := range q.Types {
				if v.Kind == TypeImplicitNil {
					implicit++
				}
			}
			if lib == "" && implicit != 1 || lib != "" && implicit != 0 {
				t.Error(lib, implicit)
			}
		}
	}
}
