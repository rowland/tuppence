package ir

import (
	"strings"
	"testing"
)

func TestMixedLoopShiftDiagnostic(t *testing.T) {
	for _, body := range []string{reverseCopy, parameterCopy()} {
		for _, prefix := range []bool{false, true} {
			for _, integer := range []bool{false, true} {
				src := loopIndexTypes + body
				if prefix {
					src = strings.NewReplacer("ordered, _", "cap = n + 1\n    ordered, _", "Byte, 2", "Byte, cap", "Byte, n", "Byte, cap").Replace(src)
				}
				if integer {
					src = strings.NewReplacer(") String {\n    ", ") Int {\n    ", "ordered, _", "_, count", `return "!"`, "return -1", "String(ordered)", "count").Replace(src)
				}
				for _, rhs := range []string{"source", "n", "missing"} {
					shift := "out << " + rhs
					input := strings.Replace(src, "out << next", shift, 1)
					p, r := buildSelectiveFunctions(t, "lib", "answer: 1\n", input)
					f, ok := functionByName(p, "copy")
					code, site := "ARRAY_SHIFT_MISMATCH", shift
					if rhs == "missing" {
						code, site = "BODY_UNDEFINED_IDENTIFIER", rhs
					}
					start := strings.LastIndex(input, site)
					if len(r.Diagnostics) != 1 || r.Diagnostics[0].Code != code || r.Diagnostics[0].Origin.Primary != (Span{File: 2, Start: uint32(start), End: uint32(start + len(site))}) {
						t.Errorf("%s: want %s at %s, got %v", input[len(loopIndexTypes):], code, site, r.Formatted)
					}
					if !ok || !p.Valid() || f.loop != nil || f.StraightLine != nil || len(p.Calls) != 0 {
						t.Error("invalid rollback", p.Dump())
					}
				}
			}
		}
	}
}

func TestMixedLoopShiftMaskedParameter(t *testing.T) {
	src := loopIndexTypes + strings.Replace(forwardCopy, "(j + 1, out << b)", "n = absent\n        (j + 1, out << n)", 1)
	p, r := buildSelectiveFunctions(t, "lib", "answer: 1\n", src)
	if !p.Valid() || len(r.Diagnostics) != 1 || r.Diagnostics[0].Code != "BODY_UNDEFINED_IDENTIFIER" {
		t.Fatal(r.Formatted)
	}
}

func TestMixedLoopShiftApplicableOverload(t *testing.T) {
	src := loopIndexTypes + "shl = fn(a: []Byte, x: String) []Byte { a }\n" + strings.Replace(forwardCopyBody, "out << b", "out << text", 1)
	p, r := buildSelectiveFunctions(t, "lib", "answer: 1\n", src)
	if !p.Valid() || len(r.Diagnostics) != 0 {
		t.Fatal(r.Formatted)
	}
}

func TestLoopDiagnosticProjectionReplay(t *testing.T) {
	const missing = "BODY_CALL_UNRESOLVED:missing(j)"
	const absent = "BODY_UNDEFINED_IDENTIFIER:absent"
	const invalid = "TUPLE_CONSTRUCTOR_ARGUMENTS:String(result)"
	const shift = "ARRAY_SHIFT_MISMATCH:out << text"
	for _, tc := range []struct{ step, projection, want string }{
		{"missing(j), out << text", "result, _", shift + ";" + invalid + ";" + missing},
		{"j + absent, out << text", "_, result", absent + ";" + shift},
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
