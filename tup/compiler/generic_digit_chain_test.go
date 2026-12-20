package compiler

import (
	"os"
	"strings"
	"testing"
)

func TestGenericDigitChainProlog(t *testing.T) {
	data, err := os.ReadFile("../../lib/core-numeric.tup")
	if err != nil {
		t.Fatal(err)
	}
	contracts, _, ok := strings.Cut(string(data), "sqr[")
	if !ok {
		t.Fatal("missing numeric contract boundary")
	}
	// Only copy contracts. abs and the concrete accumulator addition must
	// come from the prolog, not from declarations in the consumer.
	const body = `digit_sum[a: IntegerFormat] = fn(x: a, base: Int) Int {
 zero = a(0)
 _, total = for n, acc = (x, 0); n != zero {
  digit = n.mod(base).abs().int()
  (n / base, acc + digit)
 }
 total
}
main = fx() { debug(digit_sum(-123,10)) }
`
	for _, omit := range []string{"", "checked_pow = fn(a, Int) !a", "mod = fn(a, a) a"} {
		t.Run("omit_"+omit, func(t *testing.T) {
			src := contracts
			if omit != "" {
				if strings.Count(src, omit) != 1 {
					t.Fatal("missing unique requirement", omit)
				}
				src = strings.Replace(src, omit+"\n", "", 1)
			}
			target := fixture(t, map[string]string{"app.tup": src + body})
			target.PrologPaths = []string{DefaultProlog}
			target.PrologExclusions = []string{DefaultProlog}
			g, err := Load(target)
			if err != nil {
				t.Fatal(err)
			}
			p, d, err := g.Check()
			if err != nil || !p.Valid() {
				t.Fatal(err, d.Formatted)
			}
			if omit == "" {
				if len(d.Diagnostics) != 0 {
					t.Fatal(d.Formatted)
				}
				return
			}
			if len(d.Diagnostics) != 1 || d.Diagnostics[0].Code != "GENERIC_CONTRACT_BODY_UNSUPPORTED" || !strings.Contains(d.Diagnostics[0].Message, `initializer of "digit"`) {
				t.Fatal(d.Formatted)
			}
		})
	}
}
