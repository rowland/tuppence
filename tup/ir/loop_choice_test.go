package ir

import (
	"strings"
	"testing"
)

const loopChoiceSource = loopIndexTypes + arrayShl + `width = fn(x: Int, base: Int) Int { base }
copy = fn(x: Int, base: Int) String {
    zero = Int(0)
    neg = x < zero
    pos = x > zero
    cap = width(x, base) + if neg { 1 } else { zero }
    end = base + if pos { zero } else { 1 }
    text = "AB"
    _, result = for j, out = (0, array(Byte, cap)); j < end {
        i = j + 0
        b = text[i] || { return "!" }
        (j + 1, out << b)
    }
    String(result)
}
`

func TestStringLoopChoiceEvidence(t *testing.T) {
	p, d := buildSelectiveFunctions(t, "lib", "answer: 1\n", loopChoiceSource)
	f, _ := functionByName(p, "copy")
	l, ok := p.LoopBody(f.ID, f.Parameters[0].Type)
	if !ok || !p.Valid() || len(d.Diagnostics) != 0 || len(l.Prefix) != 6 {
		t.Fatal(ok, p.Valid(), d.Formatted)
	}
	neg := l.Prefix[1].Value.Operations[0]
	ops := l.Prefix[3].Value.Operations
	if len(ops) != 3 || ops[1].Choice == nil || ops[1].Uses[0].Parameter != 4 || ops[1].Uses[0].Definition != 0 ||
		ops[1].Choice.False.Uses[0].Parameter != 3 || ops[2].Uses[0].Definition != 1 || ops[2].Uses[1].Definition != 2 ||
		neg.Uses[0].Parameter != 1 || neg.Uses[1].Parameter != 3 || !strings.Contains(p.Dump(), "parameter=4 producer=") {
		t.Fatal(ops)
	}
	ops[1].Choice.True.Integer.IntegerLiteral.Text = "7"
	ops[1].Choice.False.Uses[0].Parameter = 1
	ops[1].Choice.Truth.Predicate = 0
	if !p.Valid() {
		t.Fatal("aliased choice")
	}
	for name, corrupt := range map[string]func(*BodyOperation){
		"sibling": func(c *BodyOperation) {
			// Both slots remain live. Even refreshing the general read list
			// must not redirect either choice to another comparison.
			other := &f.loop.Prefix[4].Value.Operations[0].Uses[0]
			other.Name, other.Parameter = "neg", 4
			c.Uses[0].Name = "pos"
			c.Uses[0].Parameter = 5
			f.loop.parameters = f.loop.parameterReads()
		},
		"definition":   func(c *BodyOperation) { c.Uses[0].Definition = 1 },
		"formal":       func(c *BodyOperation) { c.Uses[0].Parameter = 2 },
		"truth":        func(c *BodyOperation) { c.Choice.Truth.Predicate = 0 },
		"arm":          func(c *BodyOperation) { c.Choice.False.Uses[0].Parameter = 1 },
		"retarget arm": func(c *BodyOperation) { u := &c.Choice.False.Uses[0]; u.Parameter = 2; u.Name = "base" },
		"producer":     func(c *BodyOperation) { f.loop.Prefix[1].Value.Operations[0].Plan.Function = 0 },
	} {
		t.Run(name, func(t *testing.T) {
			saved := f.loop.cloneStages()
			defer func() { *f.loop = *saved }()
			corrupt(&f.loop.Prefix[3].Value.Operations[1])
			if _, ok := p.LoopBody(f.ID, f.Parameters[0].Type); ok || p.Valid() {
				t.Fatal("accepted corrupted choice")
			}
		})
	}
}

func TestStringLoopChoiceRollback(t *testing.T) {
	for _, tc := range []struct{ old, bad, want string }{
		{"out << b", "out << x", "ARRAY_SHIFT_MISMATCH:out << x"},
		// A failed capacity also prevents proving the projected constructor.
		{"if neg { 1 } else { zero }", "if missing { absent } else { other }", "BODY_UNDEFINED_IDENTIFIER:missing;BODY_UNDEFINED_IDENTIFIER:absent;BODY_UNDEFINED_IDENTIFIER:other;TUPLE_CONSTRUCTOR_ARGUMENTS:String(result)"},
	} {
		src := strings.Replace(loopChoiceSource, tc.old, tc.bad, 1)
		p, d := buildSelectiveFunctions(t, "lib", "answer: 1\n", src)
		f, ok := functionByName(p, "copy")
		var got []string
		for _, diag := range d.Diagnostics {
			at := diag.Origin.Primary
			got = append(got, diag.Code+":"+src[at.Start:at.End])
		}
		if !ok || f.loop != nil || !p.Valid() || len(p.Calls) != 0 || strings.Join(got, ";") != tc.want {
			t.Errorf("%s: %v calls=%d", tc.bad, got, len(p.Calls))
		}
	}
}
