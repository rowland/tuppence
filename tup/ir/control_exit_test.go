package ir

import (
	"slices"
	"testing"
)

func TestControlExitComposition(t *testing.T) {
	const prefix = guardSequenceTypes + `Other = type(internal.U8)
wrong = fn(x: Int) Other { 0 }
check = fn(n: Int) Int {
 if n < 0 { return n }
 `
	for _, ret := range []string{"", "return "} {
		for _, tc := range []struct {
			tail string
			want []string
		}{
			{`if n > 1 { wrong(n) } else { n }`, []string{"BODY_RESULT_MISMATCH:wrong(n)"}},
			{`if n > 1 { missing } else { wrong(n) }`, []string{"BODY_UNDEFINED_IDENTIFIER:missing", "BODY_RESULT_MISMATCH:wrong(n)"}},
			{`if n > 1 { n } else { n }`, nil},
		} {
			src := prefix + ret + tc.tail + "\n}"
			p, d := buildSelectiveFunctions(t, "lib", "", src)
			f, ok := functionByName(p, "check")
			if !p.Valid() || !ok || f.Conditional != nil || f.loop != nil || f.StraightLine != nil {
				t.Fatalf("%s%s: invalid snapshot or unexpected body: %v", ret, tc.tail, d.Formatted)
			}
			var got []string
			for _, diag := range d.Diagnostics {
				at := diag.Origin.Primary
				got = append(got, diag.Code+":"+src[at.Start:at.End])
			}
			if !slices.Equal(got, tc.want) {
				t.Errorf("%s%s: got %v want %v", ret, tc.tail, got, tc.want)
			}
		}
	}
}
