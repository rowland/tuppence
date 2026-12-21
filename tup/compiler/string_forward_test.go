package compiler

import (
	"strings"
	"testing"
)

func TestStringForwardRejectedBodies(t *testing.T) {
	for _, src := range []string{
		`make_text = fn(x: Int) String { "stub" }
relay = fn(x: Int) String { make_text(x) }`,
		`relay = fn(x: Int) String { relay(x) }`,
	} {
		p, g := executableFixture(t, map[string]string{"app.tup": byteArgumentReader + src + "\n" + `main = fx() _ { debug(probe(relay(1), 0)) }`})
		if prog, err := LowerExecutable(p, g); err == nil || !strings.Contains(err.Error(), "CGEN_UNSUPPORTED") || len(prog.Functions) != 0 {
			t.Fatalf("%s: %v", src, err)
		}
	}
}
func TestStringForwardMismatchedResult(t *testing.T) {
	target := fixture(t, map[string]string{"app.tup": byteArgumentReader + `relay = fn(x: Int) String { x }
main = fx() _ { debug(probe(relay(1), 0)) }`})
	target.PrologPaths = []string{DefaultProlog}
	target.PrologExclusions = []string{DefaultProlog}
	g, err := Load(target)
	if err != nil {
		t.Fatal(err)
	}
	p, report, err := g.Check()
	if err != nil || !p.Valid() || len(report.Diagnostics) != 1 || report.Diagnostics[0].Code != "BODY_RESULT_MISMATCH" {
		t.Fatalf("check: %v %v", err, report.Formatted)
	}
	if prog, err := LowerExecutable(p, g); err == nil || len(prog.Functions) != 0 {
		t.Fatalf("lowered rejected relay: %v", err)
	}
}
