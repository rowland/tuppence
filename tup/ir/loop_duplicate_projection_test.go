package ir

import (
	"strings"
	"testing"
)

func TestLoopDiagnosticRepeatedProjection(t *testing.T) {
	const duplicate = "BODY_DUPLICATE_BINDING:"
	const late = ";BODY_CALL_UNRESOLVED:late(n)"
	for _, tc := range []struct{ fn, body, target, initial, want string }{
		{"copy", reverseCopy, "ordered", "n", duplicate + "ordered;TUPLE_CONSTRUCTOR_ARGUMENTS:String(ordered)"},
		{"flip", dependentLoop, "reversed", "n", duplicate + "reversed;TUPLE_CONSTRUCTOR_ARGUMENTS:String(reversed)" + late},
		{"flip", dependentLoop, "reversed", "digits", duplicate + "reversed;TUPLE_CONSTRUCTOR_ARGUMENTS:String(reversed)" + late},
		{"flip", dependentLoop, "reversed", "absent", "BODY_UNDEFINED_IDENTIFIER:absent;" + duplicate + "reversed" + late},
	} {
		t.Run(tc.target+"/"+tc.initial, func(t *testing.T) {
			lhs := tc.target + ", " + tc.target
			replace := []string{"ordered, _", lhs}
			if tc.fn == "flip" {
				replace = []string{"reversed, count", lhs, "cap), count", "cap), n", "out << next, i", "out << next, late(n)"}
			}
			body := strings.NewReplacer(replace...).Replace(tc.body)
			src := loopIndexTypes + strings.Replace(body, lhs, tc.target+" = mut "+tc.initial+"\n    "+lhs, 1)
			p, d := buildSelectiveFunctions(t, "lib", "answer: 1\n", src)
			var got []string
			for _, diag := range d.Diagnostics {
				at := diag.Origin.Primary
				got = append(got, diag.Code+":"+src[at.Start:at.End])
				if diag.Code == "BODY_DUPLICATE_BINDING" && int(at.Start) != strings.Index(src, lhs)+len(tc.target)+2 {
					t.Errorf("duplicate not on second target: %v", at)
				}
			}
			if strings.Join(got, ";") != tc.want {
				t.Errorf("got %v, want %s", got, tc.want)
			}
			f, ok := functionByName(p, tc.fn)
			if !ok || !p.Valid() || f.loop != nil || f.StraightLine != nil || len(p.Calls) != 0 {
				t.Error("invalid rollback", p.Dump())
			}
		})
	}
}
