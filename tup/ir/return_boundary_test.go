package ir

import "testing"

func TestNominalReturnBoundary(t *testing.T) {
	for _, body := range []string{
		`main = fn(x: Word, rest: ...Word) Other { return x }`,
		`run = fn(x: Word, y: any) Other { return x }`,
		`run = fn(x: Word) Other { if x { return x }
 return x }`,
	} {
		src := "Word = type(internal.U8)\nOther = type(internal.U8)\n" + body
		p, d := buildSelectiveFunctions(t, "lib", "", src)
		if !p.Valid() || len(d.Diagnostics) != 0 {
			t.Errorf("%s: %v", body, d.Formatted)
		}
	}
}
