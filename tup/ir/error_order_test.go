package ir

import "testing"

func TestErrorExitDiagnosticOrder(t *testing.T) {
	src := exitBase + `run = fx(w: Word) { makebox[Missing](w) }
relay = fn(w: Word) !Word { makebox[Absent](w) }`
	p, d := buildSelectiveFunctions(t, "lib", "", src)
	if !p.Valid() || len(p.Diagnostics) != 2 {
		t.Fatal(d.Formatted)
	}
	for i, want := range []string{"Missing", "Absent"} {
		diag := p.Diagnostics[i]
		s := diag.Origin.Primary
		t.Log(diag.Code, s, src[s.Start:s.End])
		if diag.Code != "TYPE_NOT_FOUND" || src[s.Start:s.End] != want {
			t.Errorf("diagnostic %d: want %s", i, want)
		}
	}
}

func TestErrorExitFirstUseOrder(t *testing.T) {
	for _, first := range []string{"Box(w)", "makebox(w)"} {
		t.Run(first, func(t *testing.T) {
			src := exitBase + `run = fx(w: Word) { ` + first + ` }
relay = fn(w: Word) !Word { makebox(w) }`
			p, d := buildSelectiveFunctions(t, "lib", "", src)
			if !p.Valid() || len(p.Diagnostics) != 1 || p.Diagnostics[0].Code != "BODY_RESULT_MISMATCH" || len(p.Calls) != 2 {
				t.Fatal(d.Formatted, len(p.Calls))
			}
			a, b := p.Calls[0].Origin.Primary, p.Calls[1].Origin.Primary
			t.Log(p.Diagnostics[0].Code, p.Diagnostics[0].Origin.Primary, "calls", a, b)
			if a.Start >= b.Start || src[a.Start:a.End] != first || src[b.Start:b.End] != "makebox(w)" || p.Diagnostics[0].Origin.Primary != b {
				t.Error("calls out of order")
			}
			relay, _ := functionByName(p, "relay")
			for _, v := range p.Types {
				if v.Application != nil && v.DefaultConstructor.Valid() && v.Application.Arguments[0] == relay.Parameters[0].Type {
					got := v.Application.FirstUse.Primary
					t.Log("FirstUse", got)
					want := a
					if first == "Box(w)" {
						want.End = want.Start + 3 // Constructor head, not the entire call.
					}
					if got != want || got.Start >= b.Start {
						t.Error("wrong first use")
					}
					return
				}
			}
			t.Fatal("missing Box[Word]")
		})
	}
}
