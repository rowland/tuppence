package ir

import "testing"

func TestArrayShiftReturnShadow(t *testing.T) {
	for _, expr := range []string{"xs << b", "shl(xs,b)", "xs.shl(b)"} {
		for _, tc := range []struct{ decl, param, prefix string }{{"shl = 1\n", "", ""}, {arrayShl, ", shl: Int", ""}, {arrayShl, "", "shl = 1\n"}} {
			src := loopIndexTypes + tc.decl + "relay = fn(xs: []Byte,b: Byte" + tc.param + ") []Byte { " + tc.prefix + expr + " }"
			p, d := buildSelectiveFunctions(t, "lib", "", src)
			if !p.Valid() || len(d.Diagnostics) != 1 || d.Diagnostics[0].Code != "ARRAY_SHIFT_MISMATCH" || len(p.Calls) != 0 {
				t.Errorf("%s %q: %v valid=%v calls=%d", expr, tc, d.Formatted, p.Valid(), len(p.Calls))
			}
		}
	}
}
