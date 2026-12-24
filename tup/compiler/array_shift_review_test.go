package compiler

import (
	"strings"
	"testing"
)

const shiftReviewPrefix = byteShiftProvider + `Other = type(internal.U8)
ident = fn(x: Byte) Byte { x }
take = fn(xs: []Byte) Int { 1 }
get = fn(b: Byte, wrong: Other, open: any) Int {
`

func TestArrayShiftOrdinaryRHS(t *testing.T) {
	for _, left := range []string{"array(Byte, 1)", "acc"} {
		for _, tc := range []struct{ prefix, rhs string }{
			{"", "ident(b)"}, {"c = b\n", "c"}, {"", "1"}, {"", "open"},
			{"b, other = (wrong, b)\n", "b"}, {"b = wrong\n", "b"},
		} {
			rhs := tc.rhs
			for _, use := range []string{"out = %\n1", "out = %\ntake(out)", "take(%)"} {
				t.Run(left+"/"+tc.prefix+rhs+"/"+use, func(t *testing.T) {
					src := shiftReviewPrefix
					if left == "acc" {
						src += "acc = array(Byte, 1)\n"
					}
					src += tc.prefix
					src += strings.Replace(use, "%", left+" << "+rhs, 1) + "\n}"
					p, d := checkSource(t, src)
					if !p.Valid() || (rhs == "ident(b)" && (len(p.Calls) != 1 || p.Calls[0].Name != "ident")) || (rhs != "ident(b)" && len(p.Calls) != 0) {
						t.Fatal(d.Formatted, p.Calls)
					}
					if tc.prefix == "b = wrong\n" {
						// Reject the parameter write, not the dependent shift or take.
						if len(d.Diagnostics) != 1 || d.Diagnostics[0].Code != "BODY_BINDING_UNSUPPORTED" {
							t.Fatal(d.Formatted)
						}
						at := d.Diagnostics[0].Origin.Primary
						start := len(scalarTypes) + strings.Index(src, tc.prefix)
						if int(at.Start) != start || int(at.End) != start+1 {
							t.Fatal(at)
						}
					} else if rhs == "open" {
						// The Byte provider cannot consume any without narrowing.
						// Report the shift, not a dependent take.
						if len(d.Diagnostics) != 1 || d.Diagnostics[0].Code != "ARRAY_SHIFT_MISMATCH" {
							t.Fatal(d.Formatted)
						}
						at := d.Diagnostics[0].Origin.Primary
						shift := left + " << " + rhs
						start := len(scalarTypes) + strings.Index(src, shift)
						if int(at.Start) != start || int(at.End) != start+len(shift) {
							t.Fatal(at)
						}
					} else if start := strings.Index(src, "take("); start >= 0 {
						if len(d.Diagnostics) != 1 || d.Diagnostics[0].Code != "PARSED_CALL_ARGS_UNSUPPORTED" {
							t.Fatal(d.Formatted)
						}
						at := d.Diagnostics[0].Origin.Primary
						if int(at.Start) != len(scalarTypes)+start || int(at.End) != len(scalarTypes)+len(src)-2 {
							t.Fatal(at)
						}
					} else if len(d.Diagnostics) != 0 {
						t.Fatal(d.Formatted)
					}
					for _, fn := range p.Functions {
						if len(fn.ArrayLocals) > 1 || left != "acc" && len(fn.ArrayLocals) > 0 {
							t.Fatal("published unsupported shift", fn.ArrayLocals)
						}
					}
				})
			}
		}
	}
}

func TestArrayShiftIndependentFailures(t *testing.T) {
	for _, tc := range []struct {
		body  string
		want  []string
		calls int
	}{
		{"out = array(Byte, 1) << ident(b)\nbad = array(Byte, 1) << (wrong)\ntake(out)", []string{"ARRAY_SHIFT_MISMATCH:array(Byte, 1) << (wrong)", "PARSED_CALL_ARGS_UNSUPPORTED:take(out)"}, 1},
		{"shl = 1\nout = (array(Byte, 1)) << (b)\ntake(out)", []string{"ARRAY_SHIFT_MISMATCH:(array(Byte, 1)) << (b)"}, 0},
		{"out = array(Byte, 1) << unknown\ntake(out)", []string{"BODY_UNDEFINED_IDENTIFIER:unknown"}, 0},
	} {
		src := shiftReviewPrefix + tc.body + "\n}"
		p, d := checkSource(t, src)
		if !p.Valid() || len(p.Calls) != tc.calls || len(d.Diagnostics) != len(tc.want) {
			t.Fatal(tc.body, d.Formatted, p.Calls)
		}
		for i, diag := range d.Diagnostics {
			at := diag.Origin.Primary
			if diag.Code+":"+(scalarTypes + src)[at.Start:at.End] != tc.want[i] {
				t.Fatal(tc.body, d.Formatted, at)
			}
		}
	}
}

func TestArrayShiftGrouping(t *testing.T) {
	for _, left := range []string{"array(Byte, 1)", "acc"} {
		for _, form := range []string{"% << (b)", "(%) << b", "(( % )) << (( b ))"} {
			for _, use := range []string{"take(@)", "out = @\ncopy = out\ntake(copy)"} {
				t.Run(left+"/"+form+"/"+use, func(t *testing.T) {
					src := shiftReviewPrefix
					if left == "acc" {
						src += "xs = array(Byte, 1)\nacc = xs\n"
					}
					expr := strings.Replace(form, "%", left, 1)
					src += strings.Replace(use, "@", expr, 1) + "\n}"
					p, d := checkSource(t, src)
					if !p.Valid() || len(d.Diagnostics) != 0 || len(p.Calls) != 1 {
						t.Fatal(p.Valid(), d.Formatted, p.Calls)
					}
					a := p.Calls[0].Arguments[0].Array
					init := a.Init
					if init == nil {
						fn, _ := p.Functions.Find(a.Owner)
						init = &fn.ArrayLocals[len(fn.ArrayLocals)-1].Init
						if a.Local != init.Origin.Primary.Start {
							t.Fatal(a)
						}
					}
					s := init.Shift
					requireByteShift(t, p, s)
					text := scalarTypes + src
					if text[a.ShiftSite.Start:a.ShiftSite.End] != expr || text[s.Left.Start:s.Left.End] != left || text[s.Right.Start:s.Right.End] != "b" {
						t.Fatal(a, s)
					}
					old := *s
					s.Left.Start++
					if p.Valid() {
						t.Fatal("moved left operand")
					}
					*s = old
					s.Right.End++
					if p.Valid() {
						t.Fatal("moved right operand")
					}
				})
			}
		}
	}
}
