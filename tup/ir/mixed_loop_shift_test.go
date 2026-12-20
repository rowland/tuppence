package ir

import (
	"strings"
	"testing"

	"github.com/rowland/tuppence/tup/ast"
	"github.com/rowland/tuppence/tup/parse"
	"github.com/rowland/tuppence/tup/source"
)

const guardedShiftLoop = arrayShl + guardedMixedLoop
const guardedMixedLoop = `count = fn(n: Int) Int {
    text = "AB"
    i, _ = for j, out = (0, array(Byte, 1)); j < n {
        pos = j + 0
        b = text[pos] || { return -7 }
        (j + 1, out << b)
    }
    i
}
`

func TestMixedLoopReservationBinding(t *testing.T) {
	for result, body := range []string{guardedShiftLoop, forwardCopy} {
		for _, tc := range []struct {
			prefix, name string
			slot, source int
		}{
			{`text = "AB"`, "n", 1, 2},
			{"text = \"AB\"\n    cap = n + 0", "cap", 3, 2},
			{"cap = n + 0\n    text = \"AB\"", "cap", 2, 3},
			{"tmp = n + 0\n    text = \"AB\"\n    cap = tmp + 1", "cap", 4, 3},
			{"text = \"AB\"\n    n = n + 0", "n", 3, 2},
			{"text = \"AB\"\n    j = n + 0", "j", 3, 2},
		} {
			src := loopIndexTypes + strings.NewReplacer(`text = "AB"`, tc.prefix, "Byte, 1", "Byte, "+tc.name, "count =", "copy =").Replace(body)
			p, d := buildSelectiveFunctions(t, "lib", "answer: 1\n", src)
			f, _ := functionByName(p, "copy")
			l, ok := p.LoopBody(f.ID, f.Parameters[0].Type)
			if !ok || !p.Valid() || len(d.Diagnostics) != 0 {
				t.Errorf("%s: %v", src, d.Formatted)
				continue
			}
			op := l.Initial[1].Operations[0]
			if op.Reserve == nil || op.Reserve.Capacity.Type != l.Integer || len(op.Uses) != 1 ||
				l.Locals[1].Value.Operations[0].Uses[0].Parameter != tc.source ||
				(l.Construction != nil) != (body == forwardCopy) || l.Result != result {
				t.Fatal(p.Dump())
			}
			u := op.Uses[0]
			if u.Name != tc.name || u.Parameter != tc.slot || src[u.Origin.Start:u.Origin.End] != tc.name || u.Origin != op.Reserve.Capacity.Origin.Primary {
				t.Fatal(tc, u)
			}
			op.Uses[0].Parameter = 0
			if !p.Valid() {
				t.Fatal("query aliases capacity")
			}
			if tc.name == "cap" {
				ref := &f.loop.Initial[1].Operations[0].Uses[0]
				ref.Name, ref.Parameter = "n", 1
				if _, ok := p.LoopBody(f.ID, l.Integer); ok || p.Valid() {
					t.Fatal("retargeted capacity")
				}
			}
		}
	}
}

func TestStringLoopReservationParameters(t *testing.T) {
	src := strings.NewReplacer("n: Int", "n: Int, m: Int", "Byte, 2", "Byte, m").Replace(reverseCopy)
	p, d := buildSelectiveFunctions(t, "lib", "answer: 1\n", loopIndexTypes+src)
	f, _ := functionByName(p, "copy")
	l, ok := p.LoopBody(f.ID, f.Parameters[0].Type)
	if !ok || !p.Valid() || len(d.Diagnostics) != 0 || l.Initial[0].Operations[0].Uses[0].Parameter != 2 {
		t.Fatal(d.Formatted)
	}
	u := &f.loop.Initial[0].Operations[0].Uses[0]
	u.Name, u.Parameter = "n", 1
	if _, ok := p.LoopBody(f.ID, l.Integer); ok || p.Valid() {
		t.Fatal("accepted same-length, same-type retarget")
	}
}

func TestStringLoopReservationRollback(t *testing.T) {
	base := strings.NewReplacer(`text = "AB"`, "text = \"AB\"\n    cap = n + 0", "Byte, 1", "Byte, cap").Replace(forwardCopy)
	for _, tc := range [][2]string{
		{"Byte, cap", "Byte, text"}, {"Byte, cap", "Byte, missing"}, {"Byte, cap", "Byte, j"},
		{"cap = n + 0", "cap = 1"}, {"cap =", "cap = mut"}, {"cap = n", "cap = later"},
		{"Byte, cap", "Twin, cap"}, {"j + 1", "j + absent"}, {"cap =", "result ="},
	} {
		src := loopIndexTypes + "Twin = type(internal.U8)\n" + strings.Replace(base, tc[0], tc[1], 1)
		p, d := buildSelectiveFunctions(t, "lib", "answer: 1\n", src)
		f, ok := functionByName(p, "copy")
		if !ok || !p.Valid() || f.loop != nil || len(p.Calls) != 0 || len(d.Diagnostics) == 0 {
			t.Errorf("%v loop=%v calls=%d %v", tc, f.loop != nil, len(p.Calls), d.Formatted)
		}
	}
}

func TestMixedLoopGuarded(t *testing.T) {
	for _, src := range []string{guardedMixedLoop, "Octet = Byte\n" + strings.NewReplacer("Byte", "Octet", "out", "buf", "b = text", "item = text", "<< b", "<< item").Replace(guardedMixedLoop)} {
		p, d := buildSelectiveFunctions(t, "lib", "answer: 1\n", loopIndexTypes+arrayShl+src)
		provider, found := functionByName(p, "shl")
		f, _ := functionByName(p, "count")
		l, ok := p.LoopBody(f.ID, f.Result)
		if !ok || len(d.Diagnostics) != 0 || !p.Valid() || len(p.Calls) != 3 || l.Result != 0 {
			t.Fatal("no guarded shift", d.Formatted)
		}
		x, s := l.Locals[1].Value.Operations[0], l.Step[1].Operations[0]
		if x.Index == nil || x.Index.Fallback.Result != f.Result || x.Uses[1].Parameter != 5 ||
			s.Shift == nil || !found || s.Shift.Callee != provider.ID || s.Shift.Element != x.Result || s.Shift.Operator != "shl" ||
			s.Result != l.Initial[1].Operations[0].Result || len(s.Uses) != 2 || s.Uses[0].Parameter != 4 ||
			s.Uses[1].Parameter != 6 || l.Step[0].Operations[0].Uses[0].Parameter != 3 {
			t.Fatal(p.Dump())
		}
		s.Shift.Left.Start++
		if !p.Valid() {
			t.Fatal("detached shift aliases snapshot")
		}
	}
}

func TestMixedLoopArrayShiftOverload(t *testing.T) {
	for name, decl := range map[string]string{
		"inline": "shl = fn(a: []Byte, x: Byte) []Byte { a }\n",
		"alias":  "Bytes = []Byte\nshl = fn(a: Bytes, x: Byte) Bytes { a }\n",
	} {
		t.Run(name, func(t *testing.T) {
			p, d := buildSelectiveFunctions(t, "lib", "answer: 1\n", loopIndexTypes+decl+guardedMixedLoop)
			f, _ := functionByName(p, "count")
			fn, _ := functionByName(p, "shl")
			l, ok := p.LoopBody(f.ID, f.Result)
			if !ok || !p.Valid() || len(d.Diagnostics) != 0 {
				t.Fatalf("missing checked loop for shift %d returning %d: %v", fn.ID, fn.Result, d.Formatted)
			}
			s := l.Step[1].Operations[0].Shift
			if s == nil || s.Callee == 0 || s.Callee != fn.ID || s.Result != fn.Result {
				t.Fatalf("lost selected overload: %+v", s)
			}
			op := &f.loop.Step[1].Operations[0]
			op.Shift.Callee = 0
			if _, ok := p.LoopBody(f.ID, f.Result); ok || p.Valid() {
				t.Fatal("selected overload replaced by built-in shift")
			}
			op.Shift.Callee = fn.ID
			op.Result, op.Shift.Result = s.Input, s.Input
			if _, ok := p.LoopBody(f.ID, f.Result); ok || p.Valid() {
				t.Fatal("accepted a result other than the selected signature's")
			}
		})
	}
}

func TestMixedLoopShiftProvenance(t *testing.T) {
	src := strings.NewReplacer("i, _", "i, _, _", "j, out =", "j, out, alt =",
		"array(Byte, 1)", "array(Byte, 1), array(Byte, 2)", "out << b", "alt << b, out").Replace(guardedShiftLoop)
	p, d := buildSelectiveFunctions(t, "lib", "answer: 1\n", loopIndexTypes+src)
	f, _ := functionByName(p, "count")
	if f.loop == nil || !p.Valid() || len(d.Diagnostics) != 0 {
		t.Fatal(d.Formatted)
	}
	left := &f.loop.Step[1].Operations[0].Uses[0]
	if left.Parameter != 5 || f.loop.Step[2].Operations[0].Uses[0].Parameter != 4 {
		t.Fatal("not simultaneous")
	}
	left.Name, left.Parameter = "out", 4
	if _, ok := p.LoopBody(f.ID, f.Result); ok || p.Valid() {
		t.Fatal("shift retargeted to a same-type sibling")
	}
}

func TestMixedLoopReject(t *testing.T) {
	for _, tc := range []struct{ from, to string }{
		{"array(Byte", "array(Other"}, {"out << b", "out << pos"}, {"out << b", "out"},
		{"pos", "shl"}, {"out", "shl"}, {"pos", "index"}, {"b = text", "out = text"},
		{"j + 1", "j + int(b)"}, {"j + 1", "j + missing"}, {"i, _", "_, i"},
		{arrayShl, "shl = 1\n"},
		{arrayShl, "shl = fn(a: []Byte, x: Byte) Int { 1 }\n"},
		{arrayShl, "shl = fn(a: []Byte, x: Byte) []Other { array(Other, 1) }\n"},
		{arrayShl, "shl = fx(a: []Byte, x: Byte) []Byte { a }\n"},
	} {
		t.Run(tc.to, func(t *testing.T) {
			src := loopIndexTypes + "Other = type(internal.U8)\n" + strings.ReplaceAll(guardedShiftLoop, tc.from, tc.to)
			p, d := buildSelectiveFunctions(t, "lib", "answer: 1\n", src)
			f, ok := functionByName(p, "count")
			if !ok || !p.Valid() || f.loop != nil || f.StraightLine != nil || len(p.Calls) != 0 {
				t.Fatal("failed rollback", ok, d.Formatted)
			}
		})
	}
}

func TestMixedLoopCorrupt(t *testing.T) {
	for name, mutate := range map[string]func(*CheckedReservation, *BodyOperation){
		"capacity":    func(a *CheckedReservation, s *BodyOperation) { a.Capacity.Text = "9" },
		"constructor": func(a *CheckedReservation, s *BodyOperation) { a.Capacity.Constructor = 0 },
		"element":     func(a *CheckedReservation, s *BodyOperation) { a.Element = "Twin" },
		"site":        func(a *CheckedReservation, s *BodyOperation) { a.Site.Start++ },
		"callee":      func(a *CheckedReservation, s *BodyOperation) { s.Shift.Callee = s.Shift.Owner },
		"scope":       func(a *CheckedReservation, s *BodyOperation) { s.Shift.Scope = 0 },
		"left":        func(a *CheckedReservation, s *BodyOperation) { s.Uses[0].Parameter = 3 },
		"right":       func(a *CheckedReservation, s *BodyOperation) { s.Uses[1].Parameter = 5 },
		"span":        func(a *CheckedReservation, s *BodyOperation) { s.Shift.Right.Start++ },
		"payload":     func(a *CheckedReservation, s *BodyOperation) { s.Shift.Element = a.Capacity.Type },
		"variant":     func(a *CheckedReservation, s *BodyOperation) { s.Reserve = a },
	} {
		t.Run(name, func(t *testing.T) {
			p, _ := buildSelectiveFunctions(t, "lib", "answer: 1\n", loopIndexTypes+"Twin = Byte\n"+guardedShiftLoop)
			f, _ := functionByName(p, "count")
			if f.loop == nil {
				t.Fatal("no loop")
			}
			mutate(f.loop.Initial[1].Operations[0].Reserve, &f.loop.Step[1].Operations[0])
			if _, ok := p.LoopBody(f.ID, f.Result); ok || p.Valid() {
				t.Fatal("forgery accepted")
			}
		})
	}
}

func TestMixedLoopStale(t *testing.T) {
	for _, body := range []string{mixedLoop, guardedMixedLoop + arrayShl} {
		src := loopIndexTypes + body
		for _, token := range []string{"Byte, ", "2)", "1)", "out, j -", "out <<", "<<", "b)"} {
			i := strings.Index(body, token)
			if i < 0 {
				continue
			}
			s := source.NewSource([]byte(src), "main.tup")
			m, err := parse.Module(s, ast.NewModule("main"))
			if err != nil {
				t.Fatal(err)
			}
			s.Contents[len(loopIndexTypes)+i] = 'z'
			p, _, invalid := BuildIndexedProgramWithParsedModulesReport([]string{"main.tup"}, CompilationTarget{OS: "linux", Architecture: "amd64", PrimaryPath: "main"}, PrologConfig{}, map[ModuleID]*ast.Module{1: m}, map[FileID]*source.Source{1: s})
			f, ok := functionByName(p, "count")
			if !ok || len(invalid) != 0 || !p.Valid() || f.loop != nil || len(p.Calls) != 0 {
				t.Errorf("stale %q published", token)
			}
		}
	}
}
