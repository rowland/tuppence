package compiler

import (
	"os"
	"strings"
	"testing"
)

func TestGenericChoiceSource(t *testing.T) {
	const src = `Branch[t] = contract(
 lt? = fn(t,t) Bool
 sub = fn(t,t) t
)
reflect_low[t: Branch] = fn(y: t) t { if y < 5 { 9 - y } else { y } }
digit = fn(n: Int) Int { reflect_low(n) }
main = fx() { debug(digit(3)) }`
	p, g := executableFixture(t, map[string]string{"app.tup": src})
	if _, err := LowerExecutable(p, g); err != nil {
		t.Fatal(err)
	}
	path := g.Modules[g.target.PrimaryPath].Sources[0].Filename
	if err := os.WriteFile(path, []byte(strings.Replace(src, "9 - y", "8 - y", 1)), 0600); err != nil {
		t.Fatal(err)
	}
	other, err := Load(g.target)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := LowerExecutable(p, other); err == nil || !strings.Contains(err.Error(), "source graph") {
		t.Fatalf("accepted stale checked arm: %v", err)
	}
}
