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
	// The embedded prolog also contains generic calls unrelated to this entry.
	ops := entryBody(t, p).Operations
	last, count := -1, 0
	for i, op := range ops {
		callee, ok := p.Functions.Find(op.Plan.Function)
		if !ok || !callee.Generic {
			continue
		}
		if last >= 0 && ops[last].Plan.Function != callee.ID {
			t.Fatal("expected repeated calls to the same specialization")
		}
		last, count = i, count+1
	}
	if count != 4 {
		t.Fatalf("got %d generic entry calls, want 4", count)
	}
	args := ops[last].Plan.Arguments
	args[0].Parameter = args[1].Parameter
	if _, err := lowerExecutable(p, g, true); err == nil || !strings.Contains(err.Error(), "expected a checked Int specialization") {
		t.Fatalf("late invalid plan: %v", err)
	}
}
