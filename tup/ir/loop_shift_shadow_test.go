package ir

import (
	"strings"
	"testing"
)

func TestLoopShiftShadowRollback(t *testing.T) {
	const prior = `id = fn(i: Int) Int { i }
keep = fn(i: Int) Int { id(id(i)) }
`
	src := loopIndexTypes + prior + arrayShl + strings.NewReplacer("pos", "shl", "j + 1", "missing(n)").Replace(guardedMixedLoop)
	p, d := buildSelectiveFunctions(t, "lib", "", src)
	f, ok := functionByName(p, "count")
	if !ok || f.loop != nil || f.StraightLine != nil || !p.Valid() || len(d.Diagnostics) != 2 ||
		d.Diagnostics[0].Code != "ARRAY_SHIFT_MISMATCH" || d.Diagnostics[1].Code != "BODY_CALL_UNRESOLVED" {
		t.Fatal(d.Formatted)
	}
	if len(p.Calls) != 2 || len(p.Calls[1].Arguments) != 1 || p.Calls[1].Arguments[0].FromCall != p.Calls[0].ID || int(p.Calls[1].Origin.Primary.Start) != strings.Index(src, "id(id(i))") {
		t.Fatalf("expected only earlier nested calls: %+v", p.Calls)
	}
}

func TestLoopShiftShadowReplay(t *testing.T) {
	for _, form := range loopArrayForms {
		name, expr := form.name, form.expr
		provider := strings.Replace(arrayShl, "shl", name, 1)
		loop := strings.Replace(guardedMixedLoop, "out << b", expr, 1)
		local := strings.ReplaceAll(loop, "pos", name)
		mismatch := "ARRAY_SHIFT_MISMATCH:" + expr
		for _, tc := range []struct{ kind, src, want string }{
			{"local", provider + local, mismatch},
			{"parameter", provider + strings.Replace(loop, "n: Int", "n: Int, "+name+": Int", 1), mismatch},
			{"module", name + " = 1\n" + loop, mismatch},
			{"sibling", provider + strings.Replace(local, "j + 1", "absent", 1), "BODY_UNDEFINED_IDENTIFIER:absent;" + mismatch},
			{"failed head", provider + strings.Replace(loop, "pos =", name+" = absent\n        pos =", 1), "BODY_UNDEFINED_IDENTIFIER:absent"},
			{"unresolved head initializer", provider + strings.Replace(loop, "pos =", name+" = missing(n)\n        pos =", 1), "BODY_CALL_UNRESOLVED:missing(n)"},
			{"missing operand", provider + strings.Replace(local, expr, strings.Replace(expr, "b", "absent", 1), 1), "BODY_UNDEFINED_IDENTIFIER:absent"},
			{"failed operand", provider + strings.Replace(local, "(j + 1,", "out = absent\n        (j + 1,", 1), "BODY_UNDEFINED_IDENTIFIER:absent"},
		} {
			t.Run(expr+"/"+tc.kind, func(t *testing.T) {
				src := loopIndexTypes + tc.src
				p, d := buildSelectiveFunctions(t, "lib", "", src)
				f, found := functionByName(p, "count")
				if _, ok := p.LoopBody(f.ID, f.Result); !found || ok || f.loop != nil || f.StraightLine != nil || !p.Valid() || len(p.Calls) != 0 {
					t.Fatal(d.Formatted, p.Calls)
				}
				var got []string
				for _, diag := range d.Diagnostics {
					at := diag.Origin.Primary
					got = append(got, diag.Code+":"+src[at.Start:at.End])
				}
				if strings.Join(got, ";") != tc.want {
					t.Errorf("got %v, want %s", got, tc.want)
				}
			})
		}
	}
}
