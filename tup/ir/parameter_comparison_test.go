package ir

import (
	"strings"
	"testing"
)

func TestParameterComparison(t *testing.T) {
	const src = conditionalTypes + `Number = Int
choose = fn(x: Int, y: Number) Int {if y<x&&x<x{return y};x}`
	p := buildParsedSignatureTestProgram(t, src)
	f := p.Functions[2]
	c := f.Conditional
	if !p.Valid() || c == nil || c.Right == nil || len(p.Calls) != 2 {
		t.Fatal("missing parameter comparisons")
	}
	for i, op := range []BodyOperation{c.Condition, *c.Right} {
		call, ok := p.findCall(op.Call)
		if !ok || op.Plan.Function != p.Functions[1].ID || src[op.Origin.Start:op.Origin.End] != []string{"y<x", "x<x"}[i] {
			t.Fatal(op)
		}
		for j, u := range op.Uses {
			a := op.Plan.Arguments[j]
			if u.Parameter != [2][2]int{{2, 1}, {1, 1}}[i][j] || src[u.Origin.Start:u.Origin.End] != u.Name ||
				call.Arguments[j] != (CallArgument{Type: f.Result}) || a.Parameter != j ||
				a.Adaptation != AdaptExact || a.Source != call.Arguments[j] {
				t.Fatal(u, a)
			}
		}
	}
}

func TestParameterComparisonCorruption(t *testing.T) {
	const src = conditionalTypes + `choose = fn(x: Int, y: Int) Int {if x<0||y<x{x}else{y}}`
	for name, mutate := range map[string]func(*BodyOperation){
		"slot":       func(o *BodyOperation) { o.Uses[1].Parameter = 2 },
		"name":       func(o *BodyOperation) { o.Uses[1].Name = "y" },
		"span":       func(o *BodyOperation) { o.Uses[1].Origin.Start-- },
		"adaptation": func(o *BodyOperation) { o.Plan.Arguments[1].Adaptation = AdaptLiteral },
		"type":       func(o *BodyOperation) { o.Plan.Arguments[1].Source.Type = 0 },
	} {
		t.Run(name, func(t *testing.T) {
			p := buildParsedSignatureTestProgram(t, src)
			c := p.Functions[2].Conditional
			if !p.Valid() || c == nil || c.Right == nil {
				t.Fatal("missing comparison")
			}
			mutate(c.Right)
			if p.Valid() {
				t.Fatal("accepted corrupt comparison")
			}
		})
	}
}

func TestParameterComparisonNominal(t *testing.T) {
	for _, params := range []string{"a: Int, b: Other", "a: Other, b: Int", "a: Other, b: Other"} {
		src := strings.Replace(conditionalTypes, "a: Int, b: Int", params, 1) + `Other = type(internal.I64)
choose = fn(` + params + `) Int {if a<b{1}else{0}}`
		p := buildParsedSignatureTestProgram(t, src)
		if !p.Valid() || p.Functions[2].Conditional != nil || len(p.Calls) != 0 {
			t.Errorf("published %s", params)
		}
	}
}
