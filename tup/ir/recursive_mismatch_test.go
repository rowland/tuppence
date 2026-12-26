package ir

import (
	"strings"
	"testing"
)

func TestRecursiveMismatch(t *testing.T) {
	const params = `(w:Word,b:(Word | Problem),e:Problem,o:Other,z:Wide)`
	const args = `(w,b,e,o,z)`
	const call = "right" + args
	for _, tc := range []struct {
		tail, target, back string
	}{
		{call + " || @z@", "!Word", "left" + args},
		{"@" + call + "@", "!Wide", "@left" + args + "@"},
		{"try @" + call + "@", "!Wide", "@left" + args + "@"},
		{"if b { return " + call + " }; @z@", "!Word", "left" + args},
		{"if b { return " + call + " || @z@ }; @z@", "!Word", "left" + args},
		{"if b { return " + call + " || @z@ }; " + call + " || @z@", "!Word", "left" + args},
	} {
		for _, reverse := range []bool{false, true} {
			left := "left = fn" + params + " !Word { if b { return e }; " + tc.tail + " }\n"
			right := "right = fn" + params + " " + tc.target + " { if b { return o }; " + tc.back + " }\n"
			if reverse {
				left, right = right, left
			}
			// Strip @operand@ markers after ordering the declarations.
			src := exitBase + "Wide = type(internal.I32)\n"
			var spans []Span
			for i, part := range strings.Split(left+right, "@") {
				if i%2 == 1 {
					spans = append(spans, Span{File: 2, Start: uint32(len(src)), End: uint32(len(src) + len(part))})
				}
				src += part
			}
			src += "use = fx" + params + " { Box(left" + args + "); Box(w) }\n"
			p, d := buildSelectiveFunctions(t, "lib", "", src)
			if len(d.Diagnostics) != len(spans) {
				t.Errorf("%s reverse=%t: want %d diagnostics, got %v", tc.tail, reverse, len(spans), d.Formatted)
				continue
			}
			for i, want := range spans {
				got := d.Diagnostics[i]
				if got.Code != "BODY_RESULT_MISMATCH" || got.Origin.Primary != want {
					t.Errorf("%s reverse=%t: diagnostic %d: got %+v, want mismatch at %+v", tc.tail, reverse, i, got, want)
				}
			}
			for _, name := range []string{"left", "right"} {
				f, _ := functionByName(p, name)
				u, _ := p.findType(f.Result)
				if !p.Types.HasOpenError(u) {
					t.Fatal(name, u.Elements)
				}
			}
			n := 0
			for _, c := range p.Calls {
				if c.Name == "Box" {
					n++
					if int(c.Origin.Primary.Start) != strings.Index(src, "Box(w)") {
						t.Fatal("published dependent call", c.Origin)
					}
				}
			}
			if n != 1 {
				t.Fatal(n)
			}
		}
	}
}
