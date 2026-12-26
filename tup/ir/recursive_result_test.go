package ir

import (
	"slices"
	"testing"
)

const recursiveParams = `(w:Word,b:(Word | Problem),e:Problem,o:Other)`
const recursiveArgs = `(w,b,e,o)`

func TestRecursiveResults(t *testing.T) {
	for _, tc := range []struct {
		tail  string
		other bool
	}{
		{"right(w,b,e,o)", true}, {"try right(w,b,e,o)", true}, {"right(w,b,e,o) || w", false},
	} {
		for _, reverse := range []bool{false, true} {
			left := "left = fn" + recursiveParams + " !Word { if b { return e }; " + tc.tail + " }\n"
			right := "right = fn" + recursiveParams + " !Word { if b { return o }; left" + recursiveArgs + " }\n"
			use := "run = fx" + recursiveParams + " { Box(left" + recursiveArgs + "); makebox(right" + recursiveArgs + ") }\n"
			src := exitBase + left + right + use
			if reverse {
				src = exitBase + use + right + left
			}
			p, d := buildSelectiveFunctions(t, "lib", "", src)
			if len(d.Diagnostics) != 0 {
				t.Fatal(d.Formatted)
			}
			for _, q := range []IndexedProgram{p, p.Query().program} {
				for _, name := range []string{"left", "right"} {
					f, _ := functionByName(q, name)
					u, _ := q.findType(f.Result)
					want := []TypeID{f.Parameters[0].Type, f.Parameters[2].Type}
					if name == "right" || tc.other {
						want = append(want, f.Parameters[3].Type)
					}
					if len(u.Elements) != len(want) || slices.ContainsFunc(want, func(id TypeID) bool { return !slices.Contains(u.Elements, id) }) {
						t.Errorf("%s reverse=%t %s: got %v want %v", tc.tail, reverse, name, u.Elements, want)
					}
				}
				count := 0
				for _, c := range q.Calls {
					if c.Name == "Box" || c.Name == "makebox" {
						count++
						id, _ := q.resolvedCallResult(c, true)
						box, _ := q.findType(id)
						if box.Application == nil || !q.validGeneratedConstructor(box) || !q.exactValueType(box.Application.Arguments[0], c.Arguments[0].Type) {
							t.Fatal("bad constructor")
						}
					}
				}
				if count != 2 {
					t.Errorf("got %d consumers", count)
				}
			}
		}
	}
}

func TestRecursiveResultsMultipleEdges(t *testing.T) {
	for _, tc := range []struct {
		tail string
		want int
	}{
		{"right(w,b,e,o)", 3}, {"right(w,b,e,o) || w", 2},
	} {
		src := exitBase + "left = fn(w:Word,b:(Word | Problem),e:Problem,o:Other,c:(Word | Other)) !Word { if b { return left(w,b,e,o,c) }; if c { return e }; " + tc.tail + " }\n" +
			"right = fn" + recursiveParams + " !Word { if b { return o }; left(w,b,e,o,w) }\n"
		p, d := buildSelectiveFunctions(t, "lib", "", src)
		f, _ := functionByName(p, "left")
		u, _ := p.findType(f.Result)
		if len(d.Diagnostics) != 0 || p.Types.HasOpenError(u) || len(u.Elements) != tc.want {
			t.Errorf("%s: %v %v", tc.tail, u.Elements, d.Formatted)
		}
	}
}

func TestRecursiveResultsResume(t *testing.T) {
	for _, seed := range []string{"e", "w"} {
		src := exitBase + "use = fx" + recursiveParams + " { Box(outer(w,b,e,o)) }\n" +
			"outer = fn" + recursiveParams + " !Word { v = try right(w,b,e,o); v }\n" +
			"right = fn" + recursiveParams + " !Word { left(w,b,e,o) }\n" +
			"left = fn" + recursiveParams + " !Word { if b { return right(w,b,e,o) }; " + seed + " }\n"
		p, d := buildSelectiveFunctions(t, "lib", "", src)
		if len(d.Diagnostics) != 0 {
			t.Fatal(d.Formatted)
		}
		for _, name := range []string{"left", "right", "outer"} {
			f, _ := functionByName(p, name)
			u, _ := p.findType(f.Result)
			want := []TypeID{f.Parameters[0].Type}
			if seed == "e" {
				want = append(want, f.Parameters[2].Type)
			}
			if !slices.Equal(u.Elements, want) {
				t.Fatal(name, u.Elements, want)
			}
		}
		if !slices.ContainsFunc(p.Calls, func(c CallExpr) bool { return c.Name == "Box" }) {
			t.Fatal("dependent consumer was not resumed")
		}
	}
}

func TestRecursiveResultsRollback(t *testing.T) {
	src := exitBase + "left = fn" + recursiveParams + " !Word { if b { return e }; right(w,b,e,o) }\n" +
		"right = fn" + recursiveParams + " !Word { if b { return left(w,b,e,o) }; pending(w) }\n" +
		"pending = fn(w:Word) !Word { pending(w) }\n" +
		"use = fx" + recursiveParams + " { makebox(left(w,b,e,o)); Box(w) }\n"
	p, d := buildSelectiveFunctions(t, "lib", "", src)
	if len(expectResultCycle(t, d, "pending").Diagnostics) != 0 {
		t.Fatal(d.Formatted)
	}
	for _, name := range []string{"left", "right", "pending"} {
		f, _ := functionByName(p, name)
		u, _ := p.findType(f.Result)
		if !p.Types.HasOpenError(u) {
			t.Fatal(name, u.Elements)
		}
	}
	n := 0
	for _, c := range p.Calls {
		if c.Name == "makebox" {
			t.Fatal("partially published consumer")
		}
		if c.Name == "Box" {
			n++
		}
	}
	if n != 1 {
		t.Fatal("lost independent sibling")
	}
}
