package ir

import (
	"strings"
	"testing"
)

func TestDependentLoopTerminalConditional(t *testing.T) {
	types := strings.Replace(loopIndexTypes, "add =", "add[Int] =", 1) + "add[String] = fn(a: String, b: String) String { b }\n"
	src := types + strings.NewReplacer("cap = n + 0", "small = n < 2\n    large = n > 2\n    width = n + if small { 1 } else { 0 }\n    cap = width + if large { 1 } else { 0 }", "String(ordered)", `packed = String(ordered)
    if small { "!" + packed } else { packed }`).Replace(dependentLoop)
	p, d := buildSelectiveFunctions(t, "lib", "answer: 1\n", src)
	f, _ := functionByName(p, "flip")
	integer := f.Parameters[0].Type
	l, ok := p.LoopBody(f.ID, integer)
	if !ok || l.Next == nil || !p.Valid() || len(d.Diagnostics) != 0 {
		t.Fatal(ok, d.Formatted)
	}
	c := l.Next.Branch
	reads := l.Next.terminalReads
	if c == nil || c.Condition.Name != "small" || c.Condition.Parameter != 3 || c.producer != l.Prefix[1].Value.Operations[0].Call {
		t.Fatal(c)
	}
	first, second := c.True.Operations[0].Uses[1], c.False.Operations[0].Uses[0]
	if first.Name != "packed" || second.Name != first.Name || second.Parameter != first.Parameter || first.Origin != l.Next.Construction.Binding.Use || first.Origin.End >= second.Origin.Start {
		t.Fatal(first, second)
	}
	if len(reads) != 4 || reads[0] != c.Condition || reads[1] != c.True.Operations[0].Uses[0] || reads[2] != first || reads[3] != second {
		t.Errorf("terminal reads = %+v", reads)
	}
	if len(reads) != 0 {
		reads[0].Name = ""
	}
	c.Condition.Parameter = 0
	c.True.Operations[0].Uses[1].Parameter = 0
	if !p.Valid() {
		t.Fatal("aliased branch")
	}
	for name, change := range map[string]func(*LoopBranch){
		"coordinated": func(c *LoopBranch) {
			c.Condition.Name, c.Condition.Parameter, c.producer = "large", 4, l.Prefix[2].Value.Operations[0].Call
		},
		"sibling":     func(c *LoopBranch) { c.Condition.Name, c.Condition.Parameter = "large", 4 },
		"producer":    func(c *LoopBranch) { c.producer = l.Prefix[2].Value.Operations[0].Call },
		"truth":       func(c *LoopBranch) { c.Truth.Predicate = 0 },
		"test":        func(c *LoopBranch) { c.Condition.Origin.Start++ },
		"order":       func(c *LoopBranch) { c.True, c.False = c.False, c.True },
		"call":        func(c *LoopBranch) { c.True.Operations[0].Plan.Function = 0 },
		"second read": func(c *LoopBranch) { f.loop.Next.terminalReads[len(reads)-1].Origin = Span{} },
		"retarget":    func(c *LoopBranch) { u := &c.False.Operations[0].Uses[0]; u.Name, u.Parameter = "source", 9 },
	} {
		t.Run(name, func(t *testing.T) {
			saved := f.loop.Next
			defer func() { f.loop.Next = saved }()
			f.loop.Next = saved.cloneStages()
			change(f.loop.Next.Branch)
			if _, ok := p.LoopBody(f.ID, integer); ok {
				t.Error("LoopBody accepted corrupted branch")
			}
			if p.Valid() {
				t.Error("snapshot accepted corrupted branch")
			}
		})
	}
	for _, tc := range []struct{ old, bad, want string }{
		{"else { packed }", "else { missing }", "BODY_UNDEFINED_IDENTIFIER:missing"},
		{`if small { "!" + packed } else { packed }`, `if absent { first } else { last }`, "BODY_UNDEFINED_IDENTIFIER:absent;BODY_UNDEFINED_IDENTIFIER:first;BODY_UNDEFINED_IDENTIFIER:last"},
	} {
		bad := strings.Replace(src, tc.old, tc.bad, 1)
		p, d := buildSelectiveFunctions(t, "lib", "answer: 1\n", bad)
		f, _ := functionByName(p, "flip")
		var got []string
		for _, diag := range d.Diagnostics {
			at := diag.Origin.Primary
			got = append(got, diag.Code+":"+bad[at.Start:at.End])
		}
		if strings.Join(got, ";") != tc.want || f.loop != nil || f.StraightLine != nil || len(p.Calls) != 0 || !p.Valid() {
			t.Fatal(got, len(p.Calls))
		}
	}
}
