package ir

import "testing"

func TestNormalizedUnion(t *testing.T) {
	for _, tc := range [][2]string{{"?t", "(Nil | Word)"}, {"!t", "Word | error"}} {
		t.Run(tc[0], func(t *testing.T) {
			src := `Word = type(internal.I64)
Nil = type()
makeit[t] = fn(x: t) ` + tc[0] + ` { x }
run = fn(x: Word) ` + tc[1] + ` { makeit(x) }`
			p, d := buildSelectiveFunctions(t, "lib", "", src)
			if !p.Valid() || len(d.Diagnostics) != 0 || len(p.Calls) != 1 {
				t.Fatal(d.Formatted)
			}
			run, _ := functionByName(p, "run")
			fn, _ := functionByName(p, "makeit")
			open, _ := p.findType(fn.Result)
			for _, v := range []IndexedProgram{p, p.Query().program} {
				id, _ := v.resolvedCallResult(p.Calls[0], true)
				u, _ := v.findType(id)
				want := 2
				if tc[0] == "!t" {
					want = 1
				}
				if open.Kind != TypeUnion || len(open.Elements) != want || u.Kind != TypeUnion || len(u.Elements) != want || u.Elements[0] != run.Parameters[0].Type || want == 2 && u.Elements[1] != open.Elements[1] || !v.exactValueType(id, run.Result) {
					t.Fatalf("not the same union: %v %v", open.Elements, u.Elements)
				}
				if u.SwitchRequiresElse(u.Elements[:1]) != (want == 2) {
					t.Fatal("incorrect residual alternatives")
				}
			}
		})
	}
}

func TestNormalizedUnionSets(t *testing.T) {
	const src = `Word = type(internal.I64)
Nil = type()
other = fn(x: Word) (Word | Nil) { x }
maybe[t] = fn(x:t) ?t {x}
run = fn(x:Word) ?Word {maybe(other(x))}`
	p, d := buildSelectiveFunctions(t, "lib", "", src)
	if !p.Valid() || len(d.Diagnostics) != 0 || len(p.Calls) != 2 {
		t.Fatal(d.Formatted)
	}
	f, _ := functionByName(p, "other")
	id, _ := p.resolvedCallResult(p.Calls[1], true)
	if u, _ := p.findType(id); len(u.Elements) != 2 || !p.exactValueType(id, f.Result) || !p.exactValueType(f.Result, id) {
		t.Fatal("duplicate nested alternatives changed identity", id, f.Result)
	}
}
