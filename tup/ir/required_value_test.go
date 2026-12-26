package ir

import (
	"slices"
	"strings"
	"testing"
)

func TestRequiredValue(t *testing.T) {
	for _, tc := range []struct{ body, span, code string }{
		{"x = if b { return w } else { return e }\n x", "if b { return w } else { return e }", "BODY_INITIALIZER_NO_VALUE"},
		{"x = if w { return e }\n w", "if w { return e }", "BODY_INITIALIZER_NO_VALUE"},
		{"x = if b { try e } else { return w }\n w", "if b { try e } else { return w }", "BODY_INITIALIZER_NO_VALUE"},
		{"x = try fail(e)\n keep(x)", "try fail(e)", "BODY_INITIALIZER_NO_VALUE"},
		{"x = try e || e\n w", "try e || e", "BODY_INITIALIZER_NO_VALUE"},
		{"if b { x = try e\n w } else { w }", "try e", "BODY_INITIALIZER_NO_VALUE"},
		{"keep(try fail(e))", "try fail(e)", "BODY_ARGUMENT_NO_VALUE"},
		{"keep(try e || e)", "try e || e", "BODY_ARGUMENT_NO_VALUE"},
		{"keep(if b { x = try e\n w } else { return w })", "try e", "BODY_INITIALIZER_NO_VALUE"},
		{"x = if b { keep(try fail(e)) } else { return w }\n w", "try fail(e)", "BODY_ARGUMENT_NO_VALUE"},
		{"keep(if b { try fail(e) } else { return e })", "if b { try fail(e) } else { return e }", "BODY_ARGUMENT_NO_VALUE"},
		{"keep(try cycle(e))", "", "pending"},
		{"x = if b { return missing } else { return e }\n w", "missing", "BODY_UNDEFINED_IDENTIFIER"},
		{"keep(if b { return try missing } else { return e })", "missing", "BODY_UNDEFINED_IDENTIFIER"},
		{"x = if b { return try cycle(e) } else { return e }\n w", "", "pending"},
		{"keep(if b { return cycle(e) } else { return e })", "", "pending"},
		{"keep(if b { return w || cycle(e) } else { return e })", "if b { return w || cycle(e) } else { return e }", "BODY_ARGUMENT_NO_VALUE"},
		{"x = if b { return try read(e) } else { return e }\n w", "if b { return try read(e) } else { return e }", "BODY_INITIALIZER_NO_VALUE"},
		{"x = try cycle(e)\n w", "", "pending"},
		{"if b { return w } else { return e }", "", ""},
		{"x = if b { try e } else { w }\n keep(x)", "", ""},
		{"try fail(e)", "", ""},
		{"keep(try read(e))", "", ""},
		{"x = try read(e)\n keep(x)", "", ""},
	} {
		t.Run(tc.body, func(t *testing.T) {
			src := branchBase + `keep = fn(x:Word) Word { x }
fetch = fn(w:Word,b:Bool,e:Problem) !Word { ` + tc.body + ` }
run = fx(w:Word,b:Bool,e:Problem){Box(fetch(w,b,e))}
fail = fn(e:Problem) error { e }
read = fn(e:Problem) !Word { e }
cycle = fn(e:Problem) !Word { cycle(e) }`
			p, d := buildSelectiveFunctions(t, "lib", "", src)
			d = expectResultCycle(t, d, "cycle")
			f, _ := functionByName(p, "fetch")
			u, _ := p.findType(f.Result)
			if !p.Valid() || p.Types.HasOpenError(u) != (tc.code != "") {
				t.Error(u.Elements, d.Formatted)
			}
			if tc.span != "" {
				if len(d.Diagnostics) != 1 || d.Diagnostics[0].Code != tc.code || d.Diagnostics[0].Severity != SeverityError {
					t.Fatal(d.Formatted)
				}
				at := d.Diagnostics[0].Origin.Primary
				if strings.TrimSpace(src[at.Start:at.End]) != tc.span {
					t.Error(src[at.Start:at.End])
				}
			} else if len(d.Diagnostics) != 0 {
				t.Fatal(d.Formatted)
			}
			if tc.code == "" && !slices.Equal(u.Elements, []TypeID{f.Parameters[0].Type, f.Parameters[2].Type}) {
				t.Error(u.Elements)
			}
			for _, c := range p.Calls {
				if tc.code != "" && (c.Name == "Box" || c.Name == "keep") {
					t.Error(c.Name)
				}
			}
		})
	}
}
func TestBranchNoInitializerValue(t *testing.T) {
	for _, tc := range []struct {
		body  string
		count int
	}{
		{"x = if w { return e }\n cycle(o)", 1},
		{"x = if b { return o } else { try e }\n y = if b { cycle(o) } else { w }\n y", 1},
		{"x = if b { return e } else { return o }\n w", 1},
		{"if b { x = try e\n o } else { w }", 1},
		{"if b { x = try e\n w } else { x = try o\n w }", 2},
		{"if b { stop = try e\n x = try cycle(o)\n y = x\n a = e || w || y\n keep(a) } else { w }", 1},
		{"if b { stop = try e\n x = try cycle(o)\n a = x\n a } else { w }", 1},
	} {
		for _, rev := range []bool{false, true} {
			defs := `keep = fn(x:Word) Word { x }
cycle = fn(o:Other) !Word { cycle(o) }
`
			use := `fetch = fn(w:Word,b:Bool,e:Problem,o:Other,c:Bool) !Word { ` + tc.body + ` }
run = fx(w:Word,b:Bool,e:Problem,o:Other,c:Bool) { Box(fetch(w,b,e,o,c)) }
`
			src := defs + use
			if rev {
				src = use + defs
			}
			p, d := buildSelectiveFunctions(t, "lib", "", branchBase+src)
			d = expectResultCycle(t, d, "cycle")
			f, _ := functionByName(p, "fetch")
			u, _ := p.findType(f.Result)
			if !p.Valid() || !p.Types.HasOpenError(u) || len(d.Diagnostics) != tc.count {
				t.Fatal(tc.body, d.Formatted, u.Elements)
			}
			for _, d := range d.Diagnostics {
				if d.Code != "BODY_INITIALIZER_NO_VALUE" {
					t.Fatal(d)
				}
			}
			for _, c := range p.Calls {
				if c.Name == "Box" {
					t.Fatal(c)
				}
			}
		}
	}
}

func checkNoArgumentValue(t *testing.T, p IndexedProgram, d DiagnosticReport, wantCalls string) {
	t.Helper()
	f, _ := functionByName(p, "fetch")
	u, _ := p.findType(f.Result)
	if !p.Valid() || !p.Types.HasOpenError(u) || len(d.Diagnostics) != 1 || d.Diagnostics[0].Code != "BODY_ARGUMENT_NO_VALUE" || f.StraightLine != nil {
		t.Fatal(d.Formatted, u.Elements)
	}
	for _, q := range []IndexedProgram{p, p.Query().program} {
		var calls []string
		for _, c := range q.Calls {
			calls = append(calls, c.Name)
		}
		if strings.Join(calls, " ") != wantCalls {
			t.Fatal(calls, wantCalls)
		}
	}
}
