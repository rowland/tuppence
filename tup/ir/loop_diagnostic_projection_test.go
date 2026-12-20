package ir

import (
	"strings"
	"testing"
)

func TestLoopDiagnosticProjectionReplay(t *testing.T) {
	const missing = "BODY_CALL_UNRESOLVED:missing(j)"
	const absent = "BODY_UNDEFINED_IDENTIFIER:absent"
	const invalid = "TUPLE_CONSTRUCTOR_ARGUMENTS:String(result)"
	for _, tc := range []struct{ step, projection, want string }{
		{"missing(j), out << b", "_, result", missing},
		{"add(j), out << b", "_, result", "BODY_CALL_UNRESOLVED:add(j)"},
		{"j + 1, out << absent", "_, result", absent},
		{"j + 1, absent << b", "_, result", absent},
		{"missing(j), out << absent", "_, result", absent + ";" + missing},
		{"j + 1, absent << missing(j)", "_, result", absent + ";" + missing},
		{"missing(j), out << absent", "result, _", absent + ";" + invalid + ";" + missing},
	} {
		t.Run(tc.step+"/"+tc.projection, func(t *testing.T) {
			src := loopIndexTypes + strings.NewReplacer("j + 1, out << b", tc.step, "_, result", tc.projection).Replace(forwardCopy)
			p, r := buildSelectiveFunctions(t, "lib", "answer: 1\n", src)
			var got []string
			for _, diag := range r.Diagnostics {
				at := diag.Origin.Primary
				got = append(got, diag.Code+":"+src[at.Start:at.End])
			}
			if strings.Join(got, ";") != tc.want {
				t.Errorf("got %v, want %s", got, tc.want)
			}
			f, ok := functionByName(p, "copy")
			if !ok || !p.Valid() || f.loop != nil || f.StraightLine != nil || len(p.Calls) != 0 {
				t.Error("invalid rollback", p.Dump())
			}
		})
	}
}
