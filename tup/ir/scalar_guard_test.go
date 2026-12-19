package ir

import (
	"strings"
	"testing"
)

func TestScalarGuard(t *testing.T) {
	const src = conditionalTypes + `choose = fn(n: Int) Int {if n<2{return-1}
n}`
	p := buildParsedSignatureTestProgram(t, src)
	c := p.Functions[2].Conditional
	text := func(s Span) string { return src[s.Start:s.End] }
	if !p.Valid() || c == nil || !strings.Contains(p.Dump(), "guard_return=") ||
		text(c.Origin) != "if n<2{return-1}" || text(c.GuardReturn) != "return-1" ||
		text(c.True.Origin) != "-1" || text(c.False.Origin) != "n" {
		t.Fatal("missing checked guard or incorrect source spans")
	}
}

func TestScalarGuardSnapshot(t *testing.T) {
	const src = conditionalTypes + `choose = fn(n: Int) Int {if n<2{return 1};n}`
	for name, mutate := range map[string]func(*CheckedConditional){
		"function closing brace": func(c *CheckedConditional) {
			c.False.Origin.Start++
			c.False.Origin.End++
			c.False.Uses[0].Origin = c.False.Origin
		},
		"missing":       func(c *CheckedConditional) { c.GuardReturn = Span{} },
		"file":          func(c *CheckedConditional) { c.GuardReturn.File++ },
		"brace":         func(c *CheckedConditional) { c.GuardReturn.Start-- },
		"separator":     func(c *CheckedConditional) { c.GuardReturn.Start++ },
		"payload":       func(c *CheckedConditional) { c.GuardReturn.End-- },
		"closing brace": func(c *CheckedConditional) { c.Origin.End-- },
		"tail":          func(c *CheckedConditional) { c.Origin.End++ },
		"swapped":       func(c *CheckedConditional) { c.True, c.False = c.False, c.True },
	} {
		t.Run(name, func(t *testing.T) {
			p := buildParsedSignatureTestProgram(t, src)
			c := p.Functions[2].Conditional
			if !p.Valid() || c == nil {
				t.Fatal("missing checked guard")
			}
			mutate(c)
			if p.Valid() {
				t.Fatal("accepted malformed guard")
			}
		})
	}
}

func TestScalarGuardUnsupported(t *testing.T) {
	for _, body := range []string{
		"if n<2{1}\n0", "if n<2{return}\n0", "if n<2{return 1} else {0}\n0",
		"if n<2{return 1}", "if n<2{return 1}\nreturn 0", "if n<2{x=1\nreturn x}\n0",
		"if n<2{return 1}\nx=1\nx", "if n<2{return 1}\nif n<3{return 2} else {3}\n0",
		"if n<2{return 1}\nunknown", "if n<2||n != 3{return 1}\n0",
		"if n<2{return 1}\n9223372036854775808",
	} {
		p := buildParsedSignatureTestProgram(t, conditionalTypes+`choose = fn(n: Int) Int {`+body+`}`)
		f := p.Functions[2]
		if !p.Valid() || f.Conditional != nil || f.StraightLine != nil || len(p.Calls) != 0 {
			t.Errorf("partial guard: %s", body)
		}
	}
}
