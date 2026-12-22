package ir

import (
	"strings"
	"testing"
)

func TestShortCircuitEffects(t *testing.T) {
	prefix := strings.Replace(conditionalTypes, "lt? = fn", "lt? = fx", 1)
	for _, tc := range []struct {
		test string
		want []string
	}{
		{"n < 1 || n > 2", []string{"n < 1"}},
		{"n > 1 && n < 2", []string{"n < 2"}},
		{"n < 1 || n < 2", []string{"n < 1", "n < 2"}},
		{"n < 2 && n < n", []string{"n < 2", "n < n"}},
		{"n > n || n < n", []string{"n < n"}},
	} {
		src := prefix + `choose = fn(n: Int) Int { if ` + tc.test + ` { n } else { missing() } }`
		p, r := buildSelectiveFunctions(t, "lib", `Word: type(internal.I64)`, src)
		if !p.Valid() || len(p.Calls) != 0 || len(p.Functions) != 3 || p.Functions[2].Conditional != nil || len(r.Diagnostics) != len(tc.want) {
			t.Errorf("%s: %v", tc.test, r.Diagnostics)
			continue
		}
		for i, d := range r.Diagnostics {
			at := d.Origin.Primary
			if d.Code != "BODY_EFFECT" || src[at.Start:at.End] != tc.want[i] {
				t.Error(d)
			}
		}
	}
}

func TestShortCircuitRollbackRange(t *testing.T) {
	const right = "n < 9223372036854775808"
	const src = conditionalTypes + `choose = fn(n: Int) Int { if n < 2 && ` + right + ` { n } else { 0 } }`
	p, r := buildSelectiveFunctions(t, "lib", "", src)
	if !p.Valid() || len(p.Calls) != 0 || len(p.Functions) != 3 || p.Functions[2].Conditional != nil {
		t.Fatal("published part of a rejected condition", r.Formatted)
	}
	if len(r.Diagnostics) != 1 || r.Diagnostics[0].Code != "BODY_CALL_UNRESOLVED" {
		t.Fatal(r.Formatted)
	}
	at := r.Diagnostics[0].Origin.Primary
	if src[at.Start:at.End] != right {
		t.Fatal("expected diagnostic at the out-of-range comparison", r.Formatted)
	}
}

func TestShortCircuitRollback(t *testing.T) {
	for _, test := range []string{
		"n < 2 || n != 16", "n < 2 && n > 16",
		"n < 2 || n < 3 || n < 4", "n < 2 || n < 3 && n < 4", "n < 2 && n < missing",
	} {
		p := buildParsedSignatureTestProgram(t, conditionalTypes+`choose = fn(n: Int) Int { if `+test+` { n } else { 0 } }`)
		if !p.Valid() || len(p.Calls) != 0 || len(p.Functions) != 3 || p.Functions[2].Conditional != nil {
			t.Errorf("published unsupported condition: %s", test)
		}
	}
}

func TestShortCircuitSnapshot(t *testing.T) {
	const src = conditionalTypes + `choose = fn(n: Int) Int { if n<2||n<16 { n } else { 0 } }`
	for name, mutate := range map[string]func(*CheckedConditional){
		"missing":   func(c *CheckedConditional) { c.Right = nil },
		"untagged":  func(c *CheckedConditional) { c.Logical = "" },
		"operator":  func(c *CheckedConditional) { c.Logical = "+" },
		"duplicate": func(c *CheckedConditional) { c.Right = &c.Condition },
		"reversed":  func(c *CheckedConditional) { c.Condition, *c.Right = *c.Right, c.Condition },
		"call":      func(c *CheckedConditional) { c.Right.Call = c.Condition.Call },
		"parameter": func(c *CheckedConditional) { c.Right.Uses[0].Parameter = 2 },
		"literal":   func(c *CheckedConditional) { c.Right.Plan.Arguments[1].Source.IntegerLiteral.Magnitude[0]++ },
		"predicate": func(c *CheckedConditional) { c.Right.Plan.Function = c.Truth.Predicate },
		"truth":     func(c *CheckedConditional) { c.Truth.Predicate = 0 },
		"result":    func(c *CheckedConditional) { c.Right.Result = 0 },
		"effect":    func(c *CheckedConditional) { c.Right.Effect = Effectful },
	} {
		t.Run(name, func(t *testing.T) {
			p := buildParsedSignatureTestProgram(t, src)
			c := p.Functions[2].Conditional
			if !p.Valid() || c == nil || c.Right == nil || len(p.Calls) != 2 || c.Right.Call != p.Calls[1].ID || !strings.Contains(p.Dump(), "logical=||") {
				t.Fatal("missing checked pair or dump")
			}
			mutate(c)
			if p.Valid() {
				t.Fatal("accepted malformed pair")
			}
		})
	}
}
