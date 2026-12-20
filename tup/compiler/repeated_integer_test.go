package compiler

import (
	"strings"
	"testing"
)

func TestRepeatedIntegerLowering(t *testing.T) {
	const digits = digitLoopPrefix + `_, total = for n, acc = (x, 0); n != zero { (n / base, acc + 1) }
 total
}
main = fx() {
`
	target := fixture(t, map[string]string{"app.tup": digits + strings.Repeat("debug(digits(Int(5),Int(2),Int(0)))\n", 4) + "}\n"})
	target.PrologPaths = []string{DefaultProlog}
	target.PrologExclusions = []string{DefaultProlog}
	g, err := Load(target)
	if err != nil {
		t.Fatal(err)
	}
	p, d, err := g.Check()
	if err != nil || len(d.Diagnostics) != 0 || !p.Valid() {
		t.Fatal(err, d.Formatted)
	}
	a := testing.AllocsPerRun(1, func() {
		s, err := lowerExecutable(p, g, true)
		if err != nil || !s.Entry.Valid() {
			t.Fatal(err)
		}
	})
	// Embedded prolog, four calls: ~36k with a borrowed query, ~61k with raw scans.
	if a > 48000 {
		t.Fatalf("%.0f allocations lowering four generic calls", a)
	}
	// Corrupt only the last specialization. A prior successful call to the
	// same target must not substitute for checking this operation's plan.
	for _, fn := range p.Functions {
		if fn.StraightLine == nil {
			continue
		}
		ops := fn.StraightLine.Operations
		for i := len(ops) - 1; i >= 0; i-- {
			callee, ok := p.Functions.Find(ops[i].Plan.Function)
			if !ok || !callee.Generic {
				continue
			}
			ops[i].Plan.Arguments[0].Parameter = ops[i].Plan.Arguments[1].Parameter
			if _, err := lowerExecutable(p, g, true); err == nil || !strings.Contains(err.Error(), "expected a checked Int specialization") {
				t.Fatalf("late invalid plan: %v", err)
			}
			return
		}
	}
	t.Fatal("missing generic call")
}
