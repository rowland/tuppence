package compiler

import (
	"testing"

	"github.com/rowland/tuppence/tup/ir"
)

func TestScalarGuardOrigins(t *testing.T) {
	const src = `check = fn(n: Int) Int {if n<2||n>16{return 1};0}
main = fx() {debug(check(1))}`
	p, g := executableFixture(t, map[string]string{"app.tup": src})
	prog, err := LowerExecutable(p, g)
	if err != nil {
		t.Fatal(err)
	}
	if err := ir.VerifySSA(prog); err != nil {
		t.Fatal(err)
	}
	text := func(s ir.Span) string { return src[s.Start:s.End] }
	for _, f := range prog.Functions {
		fn, _ := p.Functions.Find(f.ID)
		if fn.Conditional == nil {
			continue
		}
		b := f.Blocks
		if len(b) != 4 || text(b[0].Branch.Origin) != "if n<2||n>16{return 1}" ||
			text(b[2].Return.Origin) != "return 1" || text(b[2].Instructions[0].Origin) != "1" ||
			text(b[3].Return.Origin) != "0" {
			t.Fatal(b)
		}
		return
	}
	t.Fatal("missing guard")
}
