package ir

import (
	"strings"
	"testing"
)

func TestResultCycle(t *testing.T) {
	for _, body := range []string{"fetch(w)", "return fetch(w)", "try fetch(w)", "next(w)"} {
		def := "fetch = fn(w:Word) !Word { " + body + " }\n"
		if body == "next(w)" {
			def += "next = fn(w:Word) !Word { fetch(w) }\n"
		}
		use := `relay = fn(w:Word) !Word { fetch(w) }
run = fx(w:Word) { Box(relay(w)); makebox(fetch(w)); Box(w) }
`
		for _, reverse := range []bool{false, true} {
			src := exitBase + def + use
			if reverse {
				src = exitBase + use + def
			}
			p, d := buildSelectiveFunctions(t, "lib", "", src)
			if len(d.Diagnostics) != 1 || d.Diagnostics[0].Code != "RESULT_INFERENCE_CYCLE" {
				t.Errorf("%s: %v", body, d.Formatted)
				continue
			}
			diag := d.Diagnostics[0]
			at := diag.Origin.Primary
			if diag.Severity != SeverityError || !strings.Contains(diag.Message, "fetch") || !strings.Contains(diag.Message, "explicit") || strings.TrimSpace(src[at.Start:at.End]) != strings.TrimPrefix(strings.TrimPrefix(body, "return "), "try ") {
				t.Error(d.Formatted)
			}
			for _, q := range []IndexedProgram{p, p.Query().program} {
				f, _ := functionByName(q, "fetch")
				u, _ := q.findType(f.Result)
				if !q.Types.HasOpenError(u) {
					t.Fatal("invented closed result")
				}
				n := 0
				for _, c := range q.Calls {
					if c.Name == "makebox" {
						t.Fatal("published blocked consumer")
					}
					if c.Name == "Box" {
						n++
					}
				}
				if n != 1 {
					t.Fatal("lost sibling or accepted dependent constructor", n)
				}
				for _, v := range q.Types {
					if v.Application != nil && v.DefaultConstructor.Valid() && v.Application.Arguments[0] != f.Parameters[0].Type {
						t.Fatal("published provisional product")
					}
				}
			}
		}
	}
}

// Existing pending-operand matrices use a deliberately ungrounded producer.
// Require its primary diagnostic, then check the original consumer diagnostics
// independently, preserving their order and the complete program snapshot.
func expectResultCycle(t *testing.T, d DiagnosticReport, name string) DiagnosticReport {
	t.Helper()
	var other DiagnosticReport
	n := 0
	for i, diag := range d.Diagnostics {
		if diag.Code == "RESULT_INFERENCE_CYCLE" && diag.Severity == SeverityError && strings.Contains(diag.Message, name+" -> "+name) {
			n++
			continue
		}
		other.Diagnostics = append(other.Diagnostics, diag)
		other.Formatted = append(other.Formatted, d.Formatted[i])
	}
	if n != 1 {
		t.Fatalf("expected one cycle at %s: %v", name, d.Formatted)
	}
	return other
}

func TestResultCycleControls(t *testing.T) {
	for _, def := range []string{
		"Status = Word | Problem\nfetch = fn(w:Word) Status { fetch(w) }",
		"Bool = type(internal.BOOL)\nfetch = fn(w:Word,b:Bool,e:Problem) !Word { if b { return e }; fetch(w,b,e) }",
		"fetch = fn(w:Word) !Word { fetch(w) || w }",
	} {
		_, d := buildSelectiveFunctions(t, "lib", "", exitBase+def)
		if len(d.Diagnostics) != 0 {
			t.Error(def, d.Formatted)
		}
	}
	src := exitBase + `first = fn(w:Word) !Word { second(w) }
second = fn(w:Word) !Word { first(w) }
third = fn(w:Word) !Word { third(w) }
invalid = fn(w:Word) error { w }`
	_, d := buildSelectiveFunctions(t, "lib", "", src)
	if len(d.Diagnostics) != 3 || !strings.Contains(d.Diagnostics[0].Message, "first -> second -> first") || !strings.Contains(d.Diagnostics[1].Message, "third -> third") || d.Diagnostics[2].Code != "BODY_RESULT_MISMATCH" {
		t.Fatal(d.Formatted)
	}
}
func TestResultCycleRestart(t *testing.T) {
	const decls = exitBase + `Bool = type(internal.BOOL)
fetch = fn(w: Word, e: Problem, b: Bool) !Word { `
	const uses = ` }
run = fx(w: Word, e: Problem, b: Bool) {
    Box(fetch(w,e,b))
    makebox(fetch(w,e,b))
}`
	for _, tc := range []struct {
		body    string
		members int
	}{
		{"fetch(w,e,b)", 0}, {"w", 1}, {"e", 2}, {"if b { return e }; w", 2},
	} {
		p, d := buildSelectiveFunctions(t, "lib", "", decls+tc.body+uses)
		f, _ := functionByName(p, "fetch")
		u, _ := p.findType(f.Result)
		if tc.members == 0 {
			d = expectResultCycle(t, d, "fetch")
			if !p.Types.HasOpenError(u) || len(p.Calls) != 3 {
				t.Fatal(p.Dump())
			}
			for _, c := range p.Calls {
				if c.Name != "fetch" {
					t.Fatal(c.Name)
				}
			}
		} else if p.Types.HasOpenError(u) || len(u.Elements) != tc.members || len(p.Calls) != 4 || p.Calls[1].Name != "Box" || p.Calls[3].Name != "makebox" {
			t.Fatal(p.Dump())
		}
		if len(d.Diagnostics) != 0 {
			t.Fatal(d.Formatted)
		}
	}
}
