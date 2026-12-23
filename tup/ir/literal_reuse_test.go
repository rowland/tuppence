package ir

import (
	"strings"
	"testing"
)

func TestLiteralReuseAliasEvidence(t *testing.T) {
	for _, tc := range []struct{ value, typ string }{{`"hello"`, "String"}, {"true", "Flag"}, {"1.5", "Real"}} {
		src := `Byte = type(internal.U8)
String = type([]Byte)
Flag = type(internal.BOOL)
Real = type(internal.F32)
take = fn(x:` + tc.typ + `) ` + tc.typ + ` {x}
run = fn() ` + tc.typ + ` {
 original = ` + tc.value + `
 copy = original
 take(copy)
}`
		p, d := buildSelectiveFunctions(t, "lib", "", src)
		if !p.Valid() || len(d.Diagnostics) != 0 || len(p.Calls) != 1 || len(p.Calls[0].LocalTemplates) != 1 {
			t.Errorf("%s %v", tc.typ, d.Formatted)
			continue
		}
		c := p.Calls[0]
		u := c.LocalTemplates[0]
		a := &c.Arguments[0]
		s := a.localSource
		if s == nil || s.aliasText != tc.value || src[s.aliasOrigin.Start:s.aliasOrigin.End] != tc.value || u.Text != "original" || u.Name != "copy" || len(p.FindCallCandidates(c)) != 1 {
			t.Fatalf("%s %+v %v", tc.typ, s, p.FindCallCandidates(c))
		}
		if tc.typ == "Flag" {
			a.BooleanValue = 0
			if p.Valid() {
				t.Fatal("accepted changed Boolean")
			}
			a.BooleanValue = 1
		}
		s.aliasOrigin = u.Use
		if p.Valid() {
			t.Fatal("accepted alias origin after definition")
		}
	}
}

func TestLiteralReuseAliasOriginal(t *testing.T) {
	const src = `Real = type(internal.F32)
take = fx(x:Real) Real {x}
run = fx() Real {
 original = 1.5
 copy = original
 take(copy)
 take(copy)
}`
	p, d := buildSelectiveFunctions(t, "lib", "", src)
	if !p.Valid() || len(d.Diagnostics) != 0 || len(p.Calls) != 2 {
		t.Fatal(d.Formatted)
	}
	first, second := p.Calls[0].Arguments[0].localSource, p.Calls[1].Arguments[0].localSource
	if first == nil || second == nil || first == second || first.Definition != second.Definition || second.aliasText != "1.5" {
		t.Fatal(first, second)
	}
	second.aliasText = "9.5"
	if p.Valid() {
		t.Error("accepted different literal for second use of copy")
	}
	second.aliasText = "1.5"
	second.aliasOrigin.Start, second.aliasOrigin.End = 0, 3
	if p.Valid() {
		t.Error("accepted literal outside defining function")
	}
	second.aliasOrigin = first.aliasOrigin
	first.aliasText, second.aliasText = "9.5", "9.5"
	if p.Valid() {
		t.Error("accepted consistent replacement of original literal")
	}
	first.aliasText = "1.5"
	forged := *second.alias
	forged.Text = second.aliasText
	second.alias = &forged
	if p.Valid() {
		t.Error("accepted conflicting witnesses for the same literal span")
	}
}

func TestLiteralReuseAliasCapture(t *testing.T) {
	const src = `Real = type(internal.F32)
take = fn(x:Real) Real {x}
run = fn() Real {
 original = 1.5
 inner = fn() Real {
  copy = original
  take(copy)
 }
 inner()
}`
	p, d := buildSelectiveFunctions(t, "lib", "", src)
	if !p.Valid() || len(d.Diagnostics) != 0 {
		t.Fatal(d.Formatted)
	}
	for _, c := range p.Calls {
		if c.Name == "take" && len(c.LocalTemplates) == 1 {
			s := c.Arguments[0].localSource
			if s != nil && s.Name == "copy" && s.aliasText == "1.5" && p.templateFunction(s.aliasOrigin) != s.Owner {
				forged := *s.alias
				forged.Owner = s.Owner
				s.alias = &forged
				if p.Valid() {
					t.Fatal("accepted enclosing literal as an inner definition")
				}
				return
			}
		}
	}
	t.Fatal("missing capture of enclosing literal")
}

func TestLiteralReuseRange(t *testing.T) {
	for _, expr := range []string{"256", "(1 + 15) * 16", "1024 / 4"} {
		src := `Octet = type(internal.U8)
Wide = type(internal.I64)
pick[t] = fx(x:t,y:t) t {x}
run = fx(x:Octet,y:Wide) Wide {
 n = ` + expr + `
 a = n
 pick(y,a)
 pick(x,a)
 pick(y,a)
}`
		p, d := buildSelectiveFunctions(t, "lib", "", src)
		if !p.Valid() || len(p.Calls) != 3 || len(d.Diagnostics) != 1 || d.Diagnostics[0].Code != "BODY_CALL_UNRESOLVED" || d.Diagnostics[0].Origin.Primary != p.Calls[1].Origin.Primary {
			t.Fatal(expr, d.Formatted)
		}
		fn, _ := functionByName(p, "pick")
		for _, q := range []IndexedProgram{p, p.Query().program} {
			for i, c := range q.Calls {
				plan, ok := q.ResolveCallPlan(c, fn.ID)
				if ok != (i != 1) || ok && plan.Arguments[1].Storage != StorageI64 {
					t.Fatal(expr, i, ok)
				}
			}
		}
	}
}

func TestLiteralReuse(t *testing.T) {
	for _, tc := range []struct{ expr, small, wide string }{{"42", "U8", "I64"}, {"(6 * 7)", "U8", "I64"}, {"84 / 2", "U8", "I64"}, {"1.5", "F32", "F64"}, {"true", "BOOL", "BOOL"}, {"false", "BOOL", "BOOL"}} {
		for _, mode := range []string{"inline", "local", "alias"} {
			pre, v := "", tc.expr
			if mode != "inline" {
				pre, v = "n = "+tc.expr+"\n ", "n"
			}
			if mode == "alias" {
				pre, v = pre+"a = n\n b = a\n ", "b"
			}
			for _, calls := range []string{"small(V)\n wide(V)\n small(V)", "pick(y,V)\n pick(x,V)\n pick(y,V)"} {
				src := "Small = type(internal." + tc.small + ")\nWide = type(internal." + tc.wide + ")\nsmall = fx(v:Small) Small {v}\nwide = fx(v:Wide) Wide {v}\npick[t] = fx(x:t,y:t) t {x}\nrun = fx(x:Small,y:Wide) _ {" + pre + strings.ReplaceAll(calls, "V", v) + "}"
				p, d := buildSelectiveFunctions(t, "lib", "", src)
				if !p.Valid() || len(d.Diagnostics) != 0 || len(p.Calls) != 3 {
					t.Errorf("%s %s %s: calls=%d %v", tc.expr, mode, calls[:4], len(p.Calls), d.Formatted)
					continue
				}
				for _, q := range []IndexedProgram{p, p.Query().program} {
					var ids [3]FunctionID
					for i, c := range q.Calls {
						r := q.FindCallCandidates(c)
						if len(r) != 1 {
							t.Errorf("%s %s %s %v", tc.expr, mode, c.Name, r)
							break
						}
						plan, ok := q.ResolveCallPlan(c, r[0])
						if !ok {
							t.Fatal("no plan", tc.expr, mode, c.Name)
						}
						a := plan.Arguments[len(plan.Arguments)-1]
						ids[i] = a.Constructor
						if !a.Constructor.Valid() || a.Source.Type.Valid() || a.Adaptation != AdaptLiteral {
							t.Fatal(a)
						}
						if mode != "inline" && (len(c.LocalTemplates) != 1 || c.LocalTemplates[0].Name != v || c.LocalTemplates[0].Definition != q.Calls[0].LocalTemplates[0].Definition) {
							t.Fatal(c.LocalTemplates)
						}
					}
					if ids[0] != ids[2] || ids[0] == ids[1] {
						t.Errorf("%s %s wrong constructor reuse %v", tc.expr, mode, ids)
						break
					}
				}
			}
		}
	}
}
