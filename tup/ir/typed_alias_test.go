package ir

import "testing"

func TestTypedAliasSource(t *testing.T) {
	p, d := buildSelectiveFunctions(t, "lib", "", `Int = type(internal.I64)
id = fn(x: Int) Int { x }
run = fn(x: Int, y: Int) Int {
 a = x
 b = id(a)
 c = b
 d = c
 d
}`)
	f, _ := functionByName(p, "run")
	b := f.StraightLine
	if !p.Valid() || len(d.Diagnostics) != 0 || b == nil || len(b.Operations) != 5 {
		t.Fatalf("%v: %+v", d.Formatted, b)
	}
	for i, op := range b.Operations {
		if len(op.Uses) != 1 || op.Uses[0].Definition != i || op.Result != f.Result {
			t.Fatal(op)
		}
	}
	for _, i := range []int{0, 3} {
		u := &b.Operations[i].Uses[0]
		old := *u
		if i == 0 {
			u.Parameter, u.Name = 2, "y"
		} else {
			u.Definition, u.Name = 2, "b"
		}
		if p.Valid() {
			t.Errorf("accepted changed alias source %d", i)
		}
		*u = old
	}
}
func TestTypedAliasDiagnostics(t *testing.T) {
	for _, tc := range []struct{ body, code, site string }{
		{"b = y\n id(b)", "BODY_DUPLICATE_BINDING", "b"},
		{"id(a)", "BODY_UNUSED_BINDING", "b"},
		{"other(b)", "BODY_CALL_UNRESOLVED", "other(b)"},
	} {
		t.Run(tc.code, func(t *testing.T) {
			src := `Int = type(internal.I64)
Other = type(internal.I64)
id = fn(x: Int) Int { x }
other = fn(y: Other) Int { 1 }
run = fn(x: Int, y: Other) Int {
 a = id(x)
 b = a
 ` + tc.body + `
}`
			p, d := buildSelectiveFunctions(t, "lib", "", src)
			f, ok := functionByName(p, "run")
			if !ok || !p.Valid() || len(d.Diagnostics) != 1 || d.Diagnostics[0].Code != tc.code || f.StraightLine != nil && len(f.StraightLine.Operations) != 0 {
				t.Fatalf("%v body=%+v", d.Formatted, f.StraightLine)
			}
			at := d.Diagnostics[0].Origin.Primary
			if src[at.Start:at.End] != tc.site {
				t.Fatal(d.Formatted, src[at.Start:at.End])
			}
		})
	}
}
