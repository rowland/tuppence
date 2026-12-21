package compiler

import "testing"

func TestNestedCallResult(t *testing.T) {
	for _, tc := range []struct {
		expr       string
		noLowering bool
		chain      []string
	}{
		{"int(abs(mod(n,base)))", false, []string{"mod", "abs", "int"}},
		{"int(abs(n))", false, []string{"abs", "int"}},
		{"int(stay(mod(n,base)))", true, []string{"mod", "stay", "int"}},
		{"int(stay(n))", true, []string{"stay", "int"}},
		{"int(int(mod(n,base)))", false, []string{"mod", "int", "int"}},
		{"abs(mod(n,base))", false, []string{"mod", "abs"}},
	} {
		t.Run(tc.expr, func(t *testing.T) {
			src := `stay[a] = fn(x: a) a { x }
digit = fn(n: Int, base: Int) Int { ` + tc.expr + ` }
main = fx() { debug(digit(-123,10)) }`
			p, g := executableFixture(t, map[string]string{"app.tup": src})
			// The substituted result is known even though stay has no
			// executable specialization. Never emit a prefix.
			if tc.noLowering {
				if got, err := LowerExecutable(p, g); err == nil || len(got.Functions) != 0 {
					t.Fatalf("unexpected lowering: %+v, %v", got, err)
				}
			}
			calls := primaryCalls(p)
			if len(calls) != len(tc.chain)+2 {
				t.Fatalf("unexpected primary calls: %+v", calls)
			}
			for i, name := range tc.chain {
				c := calls[i]
				if c.Name != name || i > 0 && (len(c.Arguments) != 1 || c.Arguments[0].FromCall != calls[i-1].ID || c.Arguments[0].Type != calls[0].Arguments[0].Type) {
					t.Fatalf("bad nested call %d: %+v", i, c)
				}
			}
		})
	}
}
