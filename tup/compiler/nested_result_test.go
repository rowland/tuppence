package compiler

import "testing"

func TestNestedCallResult(t *testing.T) {
	for _, tc := range []struct {
		expr        string
		unsupported bool
		chain       []string
	}{
		{"int(abs(mod(n,base)))", false, []string{"mod", "abs", "int"}},
		{"int(abs(n))", false, []string{"abs", "int"}},
		{"int(stay(mod(n,base)))", true, []string{"mod", "stay"}},
		{"int(stay(n))", true, []string{"stay"}},
		{"int(int(mod(n,base)))", false, []string{"mod", "int", "int"}},
		{"abs(mod(n,base))", false, []string{"mod", "abs"}},
	} {
		t.Run(tc.expr, func(t *testing.T) {
			src := `stay[a] = fn(x: a) a { x }
digit = fn(n: Int, base: Int) Int { ` + tc.expr + ` }
main = fx() { debug(digit(-123,10)) }`
			target := fixture(t, map[string]string{"app.tup": src})
			target.PrologPaths = []string{DefaultProlog}
			target.PrologExclusions = []string{DefaultProlog}
			g, err := Load(target)
			if err != nil {
				t.Fatal(err)
			}
			p, report, err := g.Check()
			if err != nil || !p.Valid() {
				t.Fatalf("check: %v valid=%v diagnostics=%v", err, p.Valid(), report.Formatted)
			}
			if tc.unsupported {
				if len(report.Diagnostics) != 1 || report.Diagnostics[0].Code != "PARSED_CALL_ARGS_UNSUPPORTED" {
					t.Fatal(report.Formatted)
				}
				span := report.Diagnostics[0].Origin.Primary
				if src[span.Start:span.End] != tc.expr {
					t.Fatal(report.Formatted)
				}
			} else if len(report.Diagnostics) != 0 {
				t.Fatal(report.Formatted)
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
