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
		`relay = fn(x: Int) String { x }`,
	} {
		p, g := executableFixture(t, map[string]string{"app.tup": byteArgumentReader + src + "\n" + `main = fx() _ { debug(probe(relay(1), 0)) }`})
		if prog, err := LowerExecutable(p, g); err == nil || !strings.Contains(err.Error(), "CGEN_UNSUPPORTED") || len(prog.Functions) != 0 {
			t.Fatalf("%s: %v", src, err)
		}
	}
}
