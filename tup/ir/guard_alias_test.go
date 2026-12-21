package ir

import (
	"slices"
	"strings"
	"testing"
)

func TestGuardAliasLinks(t *testing.T) {
	const src = guardSequenceTypes + `check = fn(x: Int, y: Int) Int {
 a = sub(x,y)
 b = a
 if b < x { return a }
 c = b
 d = sub(c,x)
 e = d
 if e == y && c < a { return e }
 c
}`
	p := buildParsedSignatureTestProgram(t, src)
	f, _ := functionByName(p, "check")
	c := f.Conditional
	if !p.Valid() || c == nil || c.Next == nil || len(c.Prefix) != 2 || len(c.Next.Prefix) != 3 {
		t.Fatal("missing guard alias schedule")
	}
	n := c.Next
	for i, u := range []*BodyUse{&c.Prefix[1].Uses[0], &c.Condition.Uses[0], &n.Prefix[0].Uses[0], &n.Prefix[1].Uses[0], &n.Prefix[2].Uses[0], &n.Condition.Uses[0], &n.Right.Uses[0], &n.True.Uses[0], &n.False.Uses[0]} {
		old := *u
		if old.Definition != []int{1, 2, 2, 3, 4, 5, 3, 5, 3}[i] {
			t.Fatal(old)
		}
		u.Name, u.Parameter, u.Definition = "x", 1, 0
		if p.Valid() {
			t.Errorf("accepted retargeted guard operand %d", i)
		}
		*u = old
	}
}

func TestControlAliasRecovery(t *testing.T) {
	for _, tc := range []struct{ name, body string }{
		{"guard", `if n < 0 { return 0 }
 a = VALUE
 b = a
 c = sub(b,missing)
 if n == 0 { return n }
 sub(b,other)`},
		{"loop prefix", `a = VALUE
 b = a
 s, _ = for total, i = (b,n); i > 0 { (sub(b,missing),sub(i,other)) }
 s`},
		{"step", `s, _ = for total, i = (0,n); i > 0 {
 a = VALUE
 b = a
 (sub(b,missing),sub(i,other))
 }
 s`},
	} {
		for _, value := range []string{"sub(n,n)", "stay(n)", "absent"} {
			t.Run(tc.name+"/"+value, func(t *testing.T) {
				src := guardSequenceTypes + `stay[a] = fn(x: a) a { x }
check = fn(n: Int) Int {
 ` + strings.Replace(tc.body, "VALUE", value, 1) + `
}`
				p, d := buildSelectiveFunctions(t, "lib", "", src)
				f, ok := functionByName(p, "check")
				if !ok || !p.Valid() || f.Conditional != nil || f.StraightLine != nil || f.loop != nil || len(p.Calls) != 0 {
					t.Fatalf("leaked trial: %d calls %v", len(p.Calls), d.Formatted)
				}
				var got []string
				for _, diag := range d.Diagnostics {
					at := diag.Origin.Primary
					got = append(got, diag.Code+":"+src[at.Start:at.End])
				}
				want := []string{"BODY_UNDEFINED_IDENTIFIER:missing", "BODY_UNDEFINED_IDENTIFIER:other"}
				if value == "absent" {
					want = append([]string{"BODY_UNDEFINED_IDENTIFIER:absent"}, want...)
				} else if tc.name == "guard" {
					want = []string{"PARSED_CALL_ARGS_UNSUPPORTED:sub(b,missing)", "PARSED_CALL_ARGS_UNSUPPORTED:sub(b,other)"}
				}
				if !slices.Equal(got, want) {
					t.Fatalf("got %v want %v", got, want)
				}
			})
		}
	}
}
func TestLoopAliasResolution(t *testing.T) {
	for _, body := range []string{
		`a = stay(n)
 b = a
 s, _ = for total, i = (b,n); i > 0 { (sub(b),sub(i,1/0)) }
 s`,
		`s, _ = for total, i = (0,n); i > 0 {
 a = stay(n)
 b = a
 (sub(b),sub(i,1/0))
 }
 s`,
	} {
		src := guardSequenceTypes + `stay[a] = fn(x: a) a { x }
check = fn(n: Int) Int {
 ` + body + `
}`
		p, d := buildSelectiveFunctions(t, "lib", "", src)
		f, ok := functionByName(p, "check")
		if !ok || !p.Valid() || f.loop != nil || f.StraightLine != nil || len(p.Calls) != 0 || len(d.Diagnostics) != 2 {
			t.Fatal(d.Formatted)
		}
		for i, want := range []string{"INTEGER_DIVISION_BY_ZERO:0", "BODY_CALL_UNRESOLVED:sub(b)"} {
			diag := d.Diagnostics[i]
			at := diag.Origin.Primary
			if got := diag.Code + ":" + src[at.Start:at.End]; got != want {
				t.Errorf("got %s want %s", got, want)
			}
		}
	}
}
