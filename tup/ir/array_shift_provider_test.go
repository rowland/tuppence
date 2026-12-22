package ir

import (
	"strings"
	"testing"
)

func TestArrayShiftRequiresProvider(t *testing.T) {
	const types = `Int = type(internal.I64)
Byte = type(internal.U8)
take = fn(items: []Byte) Byte { 0 }
`
	const provider = "shl = fn(xs: []Byte, x: Byte) []Byte { xs }\n"
	for _, tc := range []struct{ name, decl, extra string }{
		{"no prolog", "", ""},
		{"inapplicable", "shl = fn(xs: []Byte, x: Int) []Byte { xs }\n", ""},
		{"hidden", provider, ", shl: Int"},
		{"declared", provider, ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			src := types + tc.decl + "sample = fn(b: Byte" + tc.extra + ") Byte { take(array(Byte, 1) << b) }\n"
			p, d := buildSelectiveFunctions(t, "lib", "", src)
			if tc.name != "declared" {
				if len(d.Diagnostics) != 1 || d.Diagnostics[0].Code != "ARRAY_SHIFT_MISMATCH" || len(p.Calls) != 0 {
					t.Fatalf("diagnostics=%v calls=%d", d.Formatted, len(p.Calls))
				}
				if at := d.Diagnostics[0].Origin.Primary; src[at.Start:at.End] != "array(Byte, 1) << b" {
					t.Fatal(at)
				}
				return
			}
			fn, ok := functionByName(p, "shl")
			if !ok || len(d.Diagnostics) != 0 || len(p.Calls) != 1 {
				t.Fatal(d.Formatted, p.Calls)
			}
			s := p.Calls[0].Arguments[0].Array.Init.Shift
			if s == nil || s.Callee != fn.ID || s.Result != fn.Result || s.written {
				t.Fatal(s)
			}
			s.Callee = 0
			if p.Valid() {
				t.Fatal("accepted missing provider")
			}
		})
	}
}

func TestArrayShiftReturnProvider(t *testing.T) {
	for _, form := range loopArrayForms {
		for _, ret := range []string{"", "return "} {
			for _, left := range []string{"xs", "array(Byte, 1)", "local"} {
				written := !strings.Contains(form.expr, "<<") && !strings.Contains(form.expr, ">>")
				if left != "xs" && written {
					continue
				}
				expr := strings.Replace(form.expr, "out", left, 1)
				prefix := ""
				if left == "local" {
					prefix = "local = array(Byte, 1)\n"
				}
				t.Run(ret+expr, func(t *testing.T) {
					decl := strings.Replace(arrayShl, "shl", form.name, 1)
					wrong := form.name + " = fn(xs: []Byte, n: Int) []Byte { xs }\n"
					for _, provider := range []string{"", wrong, decl} {
						src := loopIndexTypes + provider + "relay = fn(xs: []Byte, b: Byte) []Byte { " + prefix + ret + expr + " }"
						p, d := buildSelectiveFunctions(t, "lib", "", src)
						f, ok := functionByName(p, "relay")
						if !ok || !p.Valid() {
							t.Fatal(d.Formatted)
						}
						if provider == decl {
							if len(d.Diagnostics) != 0 {
								t.Fatal(d.Formatted)
							}
							if left == "xs" {
								target, _ := functionByName(p, form.name)
								if f.ArrayReturn == nil || len(p.Calls) != 1 || f.ArrayReturn.Call != p.Calls[0].ID {
									t.Fatal("lost call return", f.ArrayReturn)
								}
								if strings.Contains(expr, ".") != (p.Calls[0].Receiver == "xs") {
									t.Fatal("lost receiver")
								}
								if ids := p.FindCallCandidates(p.Calls[0]); len(ids) != 1 || ids[0] != target.ID {
									t.Fatal(ids)
								}
							}
							continue
						}
						if form.name == "push" {
							// A missing name is distinct from a visible overload requiring Int instead of Byte.
							if f.ArrayReturn != nil || len(p.Calls) != 1 || len(p.FindCallCandidates(p.Calls[0])) != 0 {
								t.Fatal("expected ordinary unresolved call", d.Formatted, p.Calls)
							}
							if provider == wrong {
								if len(d.Diagnostics) != 1 || d.Diagnostics[0].Code != "BODY_CALL_UNRESOLVED" || d.Diagnostics[0].Origin.Primary != p.Calls[0].Origin.Primary {
									t.Fatal(d.Formatted)
								}
							} else if len(d.Diagnostics) != 0 {
								t.Fatal(d.Formatted)
							}
							continue
						}
						if len(d.Diagnostics) != 1 || d.Diagnostics[0].Code != "ARRAY_SHIFT_MISMATCH" || f.ArrayReturn != nil || f.BodyArray != nil || len(p.Calls) != 0 {
							t.Errorf("missing provider: %v", d.Formatted)
							continue
						}
						if at := d.Diagnostics[0].Origin.Primary; at.File != 2 || src[at.Start:at.End] != expr {
							t.Fatal(at)
						}
					}
				})
			}
		}
	}
}

func TestArrayShiftReturnEvidence(t *testing.T) {
	for _, form := range loopArrayForms {
		expr := strings.Replace(form.expr, "out", "xs", 1)
		t.Run(expr, func(t *testing.T) {
			src := loopIndexTypes + form.name + " = fn(xs: []Byte, x: Byte) []Byte { xs }\n" +
				"relay = fn(xs: []Byte, b: Byte, c: Byte, ys: []Byte) []Byte { " + expr + " }"
			p, d := buildSelectiveFunctions(t, "lib", "", src)
			fn, _ := functionByName(p, "relay")
			target, _ := functionByName(p, form.name)
			if !p.Valid() || len(d.Diagnostics) != 0 || len(p.Calls) != 1 || fn.ArrayReturn == nil {
				t.Fatal(d.Formatted, p.Dump())
			}
			call := p.Calls[0]
			s := call.arrayShift
			text := func(at Span) string { return src[at.Start:at.End] }
			if s == nil || s.Owner != fn.ID || s.Callee != target.ID || s.Result != target.Result ||
				s.written != strings.Contains(expr, "(") || s.receiver != strings.Contains(expr, ".") ||
				text(fn.ArrayReturn.Site) != expr || text(s.Left) != "xs" || text(s.Right) != "b" || s.Slot != 1 {
				t.Fatal(s)
			}
			for name, forge := range map[string]func(*ArrayShift){
				"owner":         func(s *ArrayShift) { s.Owner = target.ID },
				"callee":        func(s *ArrayShift) { s.Callee = fn.ID },
				"operand":       func(s *ArrayShift) { s.Slot, s.Parameter = 2, "c" },
				"site":          func(s *ArrayShift) { s.Left.Start++ },
				"receiver":      func(s *ArrayShift) { s.receiver = !s.receiver },
				"syntax":        func(s *ArrayShift) { s.written = !s.written },
				"right sibling": func(s *ArrayShift) { s.Slot, s.Parameter, s.parameter = 2, "c", "c" },
			} {
				bad := *s
				forge(&bad)
				p.Calls[0].arrayShift = &bad
				if p.Valid() {
					t.Errorf("accepted forged %s", name)
				}
			}
			p.Calls[0].arrayShift = nil
			if p.Valid() {
				t.Error("accepted erased evidence")
			}
			p.Calls[0].arrayShift = s
			s.leftName, s.Input = "ys", fn.Parameters[3].Type
			p.Calls[0].Arguments[0].Type = s.Input
			if p.Valid() {
				t.Error("accepted sibling array")
			}
		})
	}
}

func TestArrayShiftReturnBlocked(t *testing.T) {
	for _, form := range loopArrayForms {
		if form.name == "push" {
			continue
		}
		expr := strings.Replace(form.expr, "out", "xs", 1)
		provider := strings.Replace(arrayShl, "shl", form.name, 1)
		for _, tc := range []struct{ name, extra, prefix, code, site string }{
			{"parameter", ", " + form.name + ": Int", "", "ARRAY_SHIFT_MISMATCH", expr},
			{"local", "", form.name + " = b\n", "ARRAY_SHIFT_MISMATCH", expr},
			{"failed", "", "b = absent\n", "BODY_UNDEFINED_IDENTIFIER", "absent"},
		} {
			t.Run(expr+"/"+tc.name, func(t *testing.T) {
				params := "xs: []Byte, b: Byte"
				if tc.name == "failed" {
					params = "xs: []Byte"
				}
				src := loopIndexTypes + provider + "relay = fn(" + params + tc.extra + ") []Byte { " + tc.prefix + expr + " }"
				p, d := buildSelectiveFunctions(t, "lib", "", src)
				fn, ok := functionByName(p, "relay")
				if !ok || !p.Valid() || len(p.Calls) != 0 || fn.ArrayReturn != nil || len(d.Diagnostics) != 1 || d.Diagnostics[0].Code != tc.code {
					t.Fatal(d.Formatted, len(p.Calls), fn.ArrayReturn)
				}
				if at := d.Diagnostics[0].Origin.Primary; src[at.Start:at.End] != tc.site {
					t.Fatal(at)
				}
			})
		}
	}
}

func TestArrayShiftReturnRecovery(t *testing.T) {
	const src = loopIndexTypes + `keep = fn(xs: []Byte, b: Byte) []Byte { xs }
relay = fn(xs: []Byte, b: Byte) []Byte {
    local = keep(xs, b)
    return local >> b
}
good = fn(xs: []Byte, b: Byte) []Byte { keep(xs, b) }
`
	p, d := buildSelectiveFunctions(t, "lib", "", src)
	good, _ := functionByName(p, "good")
	if !p.Valid() || len(d.Diagnostics) != 1 || d.Diagnostics[0].Code != "ARRAY_SHIFT_MISMATCH" || len(p.Calls) != 2 || good.ArrayReturn == nil || good.ArrayReturn.Call != p.Calls[1].ID {
		t.Fatal(d.Formatted, p.Calls)
	}
	if at := d.Diagnostics[0].Origin.Primary; src[at.Start:at.End] != "local >> b" {
		t.Fatal(at)
	}
}

func TestArrayShiftReturnUnsupported(t *testing.T) {
	for _, body := range []string{"xs << 1", "b << b", "xs << missing", "xs << b"} {
		provider, want := "", ""
		switch body {
		case "xs << b":
			provider = "shl = fx(xs: []Byte, b: Byte) []Byte { xs }\n"
		case "xs << missing":
			want = "BODY_UNDEFINED_IDENTIFIER"
		}
		src := loopIndexTypes + provider + "relay = fn(xs: []Byte, b: Byte) []Byte { " + body + " }"
		p, d := buildSelectiveFunctions(t, "lib", "", src)
		if !p.Valid() || want == "" && len(d.Diagnostics) != 0 || want != "" && (len(d.Diagnostics) != 1 || d.Diagnostics[0].Code != want) {
			t.Errorf("%s: %v", body, d.Formatted)
		}
	}
}

func TestArrayShiftMissingProviderReplay(t *testing.T) {
	for _, expr := range []string{"out << b", "out >> b", "shl(out, b)", "out.shl(b)", "shr(out, b)", "out.shr(b)"} {
		t.Run(expr, func(t *testing.T) {
			src := loopIndexTypes + strings.Replace(guardedMixedLoop, "out << b", expr, 1)
			p, d := buildSelectiveFunctions(t, "lib", "", src)
			f, found := functionByName(p, "count")
			if !found || !p.Valid() || len(p.Calls) != 0 {
				t.Fatal(d.Formatted, p.Calls)
			}
			if _, ok := p.LoopBody(f.ID, f.Result); ok || f.loop != nil || len(d.Diagnostics) != 1 || d.Diagnostics[0].Code != "ARRAY_SHIFT_MISMATCH" {
				t.Errorf("loop=%v diagnostics=%v", ok, d.Formatted)
			} else if at := d.Diagnostics[0].Origin.Primary; src[at.Start:at.End] != expr {
				t.Fatal(at)
			}
			src = strings.Replace(genericStringLoopBody, "out << b", expr, 1)
			p, d = buildSelectiveFunctions(t, "lib", "", src)
			// Guarded checking rejects the function batch before publication.
			if _, published := functionByName(p, "render"); published || !p.Valid() || len(d.Diagnostics) != 1 || d.Diagnostics[0].Code != "GENERIC_CONTRACT_BODY_UNSUPPORTED" {
				t.Fatal(d.Formatted, p.Dump())
			}
		})
	}
}
