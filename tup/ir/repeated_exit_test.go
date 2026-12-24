package ir

import "testing"

func TestRepeatedExitReads(t *testing.T) {
	for _, first := range []string{"Box", "makebox"} {
		for _, second := range []string{"Box", "makebox"} {
			for _, result := range []string{"error", "!Word", "Word"} {
				for _, alias := range []bool{false, true} {
					binding := "a = fetch(w)"
					if alias {
						binding = "b = fetch(w)\n a = b"
					}
					src := exitBase + `run = fx(w: Word) { ` + binding + `
 ` + first + `(a)
 ` + second + `(a) }
fetch = fn(w: Word) ` + result + ` { w }`
					p, d := buildSelectiveFunctions(t, "lib", "", src)
					if !p.Valid() || len(p.Calls) == 0 || p.Calls[0].Name != "fetch" {
						t.Fatal(d.Formatted)
					}
					if result == "error" {
						if len(d.Diagnostics) != 1 || d.Diagnostics[0].Code != "BODY_RESULT_MISMATCH" || len(p.Calls) != 1 {
							t.Error(first, second, result, alias, d.Formatted, len(p.Calls))
						}
						continue
					}
					if len(d.Diagnostics) != 0 || len(p.Calls) != 3 || p.Calls[1].Name != first || p.Calls[2].Name != second {
						t.Error(first, second, result, alias, d.Formatted, len(p.Calls))
						continue
					}
					fn, _ := functionByName(p, "fetch")
					for _, c := range p.Calls[1:] {
						if len(c.Arguments) != 1 || c.Arguments[0].Type != fn.Result || len(p.FindCallCandidates(c)) != 1 {
							t.Error("lost producer type", first, second, result, alias)
						}
					}
				}
			}
		}
	}
}
