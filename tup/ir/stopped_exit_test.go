package ir

import (
	"testing"
)

func TestInitializerStopped(t *testing.T) {
	for _, tc := range []struct {
		tail, code, span string
		keep             bool
	}{
		{"try missing", "BODY_UNDEFINED_IDENTIFIER", "missing", false},
		{"try cycle(e)", "", "", false},
		{"b = cycle(e)\n w", "", "", false},
		{"b = try cycle(e)\n w", "", "", false},
		{"b = cycle(e) || w\n w", "", "", false},
		{"b = try cycle(e)\n keep(o)", "BODY_CALL_UNRESOLVED", "keep(o)", true},
		{"b = try late(o)\n keep(b)", "BODY_CALL_UNRESOLVED", "keep(b)", true},
		{"w || keep(w)", "", "", true},
		{"return w || keep(o)", "BODY_CALL_UNRESOLVED", "keep(o)", true},
		{"keep(o)", "BODY_CALL_UNRESOLVED", "keep(o)", true},
		{"b = missing\n w", "BODY_UNDEFINED_IDENTIFIER", "missing", false},
		{"b = try o\n o", "BODY_INITIALIZER_NO_VALUE", "try o", false},
		{"b = w || o\n keep(b)", "", "", true},
		{"b = e || o\n keep(b)", "BODY_CALL_UNRESOLVED", "keep(b)", true},
	} {
		for _, outer := range []string{"Box", "makebox"} {
			src := exitBase + `keep = fn(v:Word) Word { v }
run = fx(w:Word,e:Problem,o:Other) { ` + outer + `(fetch(w,e,o))
 Box(w) }
fetch = fn(w:Word,e:Problem,o:Other) !Word { a = try fail(e)
 ` + tc.tail + ` }
fail = fn(e:Problem) error { e }
cycle = fn(e:Problem) !Word { cycle(e) }
Bad = type(internal.I32)
late = fn(o:Other) !Bad { base(o) }
base = fn(o:Other) !Bad { o }`
			p, d := buildSelectiveFunctions(t, "lib", "", src)
			d = expectResultCycle(t, d, "cycle")
			f, _ := functionByName(p, "fetch")
			u, _ := p.findType(f.Result)
			if !p.Valid() || f.StraightLine != nil || !p.Types.HasOpenError(u) || len(d.Diagnostics) == 0 || d.Diagnostics[0].Code != "BODY_INITIALIZER_NO_VALUE" {
				t.Fatal(tc, d.Formatted)
			}
			if tc.code != "" && len(d.Diagnostics) == 2 {
				at := d.Diagnostics[1].Origin.Primary
				if d.Diagnostics[1].Code != tc.code || src[at.Start:at.End] != tc.span {
					t.Error(tc, d.Formatted)
				}
			} else if tc.code != "" || len(d.Diagnostics) != 1 {
				t.Error(tc, d.Formatted)
			}
			var calls, dependent, sibling int
			for _, c := range p.Calls {
				switch c.Name {
				case "keep":
					calls++
				case "makebox", "Box":
					if c.Arguments[0].Type == f.Result {
						dependent++
					} else if c.Arguments[0].Type == f.Parameters[0].Type {
						sibling++
					}
				}
			}
			if (calls == 1) != tc.keep || calls > 1 || sibling != 1 || dependent != 0 {
				t.Error(tc, outer, calls, dependent, sibling)
			}
		}
	}
}
