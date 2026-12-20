package ir

import (
	"strings"
	"testing"
)

func TestStringLoopOverloadReplay(t *testing.T) {
	for _, prefix := range []bool{false, true} {
		src := strings.Replace(parameterCopyBody(), "out << next", "out << source", 1)
		if prefix {
			src = strings.NewReplacer("ordered, _ =", "cap = n + 1\n    ordered, _ =", "array(Byte, n)", "array(Byte, cap)").Replace(src)
		}
		const overload = "shl = fn(a: []Byte, x: String) []Byte { a }\n"
		for _, tc := range []struct{ decl, projection, code, site string }{
			{overload, "ordered, _", "", ""},
			{"", "ordered, _", "ARRAY_SHIFT_MISMATCH", "out << source"},
			{overload, "_, ordered", "TUPLE_CONSTRUCTOR_ARGUMENTS", "String(ordered)"},
		} {
			input := loopIndexTypes + tc.decl + strings.Replace(src, "ordered, _", tc.projection, 1)
			p, d := buildSelectiveFunctions(t, "lib", "answer: 1\n", input)
			f, ok := functionByName(p, "copy")
			if !ok || !p.Valid() || len(p.Calls) != 0 || f.loop != nil || f.StraightLine != nil {
				t.Error("invalid rollback", p.Dump())
			}
			if tc.code == "" && len(d.Diagnostics) == 0 {
				continue
			}
			start := strings.LastIndex(input, tc.site)
			if len(d.Diagnostics) != 1 || d.Diagnostics[0].Code != tc.code || d.Diagnostics[0].Origin.Primary != (Span{File: 2, Start: uint32(start), End: uint32(start + len(tc.site))}) {
				t.Errorf("prefix=%v case=%+v diagnostics=%v", prefix, tc, d.Formatted)
			}
		}
	}
}
