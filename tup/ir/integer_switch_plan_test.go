package ir

import (
	"os"
	"strings"
	"testing"
)

const switchProviders = conditionalTypes + `Add[a] = contract(
 add[a] = fn(a,a) a
)
add = fn(x: Int,y: Int) Int { internal.add(x.0,y.0) }
sub = fn(x: Int,y: Int) Int { internal.sub(x.0,y.0) }
mul = fn(x: Int,y: Int) Int { internal.mul(x.0,y.0) }
eq? = fn(x: Int,y: Int) Bool { internal.eq?(x.0,y.0) }
`

func TestIntegerSwitchPlan(t *testing.T) {
	data, err := os.ReadFile("../../lib/core-numeric.tup")
	if err != nil {
		t.Fatal(err)
	}
	_, body, ok := strings.Cut(string(data), "max_digits[a: Numeric]: fn(x: a, base: 10) Int {")
	if !ok {
		t.Fatal("missing generic")
	}
	body, _, ok = strings.Cut(body, "\n}")
	if !ok {
		t.Fatal("missing close")
	}
	src := switchProviders + "width[t: Add] = fn(x: t, base: 10) Int {" + body + "\n}"
	p := buildParsedSignatureTestProgram(t, src)
	ids := map[string]FunctionID{}
	for _, f := range p.Functions {
		d, _ := p.Declarations.Find(f.Declaration)
		ids[d.Name] = f.ID
	}
	f, _ := p.Functions.Find(ids["width"])
	if !f.Generic || !p.Valid() || !strings.Contains(p.Dump(), "integer_switch owner=") {
		t.Fatal("missing checked switch")
	}
	e, ok := p.IntegerSwitchPlan(f.ID, f.Result)
	if !ok || e == nil {
		t.Fatal("no Int plan", p.Dump())
	}
	if e.Equal != ids["eq?"] || e.Truth != (TruthPlan{Mode: TruthPredicate, Predicate: ids["true?"]}) || len(e.Cases) != 4 || e.Subject.Operator != ids["mul"] || e.Subject.Left.Sizeof != 1 || e.Subject.Right.Literal.IntegerLiteral.Text != "8" || e.Else.Literal.IntegerLiteral.Text != "64" {
		t.Fatal(e)
	}
	inner := e.Cases[3].Value
	if inner.Subject.Parameter != 2 || inner.Equal != e.Equal || inner.Truth != e.Truth || inner.Cases[3].Key.Literal.IntegerLiteral.Text != "16" || inner.Cases[3].Value.Literal.IntegerLiteral.Text != "17" {
		t.Fatal(inner)
	}
	for node, want := range map[*IntegerSwitchExpr]string{e: strings.TrimSpace(body), e.Subject: "sizeof(x) * 8", e.Subject.Left: "sizeof(x)", inner.Subject: "base", inner.Cases[3].Key: "16", inner.Cases[3].Value: "17"} {
		s := node.Origin
		if s.File != f.Origin.Primary.File || src[s.Start:s.End] != want {
			t.Errorf("%v %q want %q", s, src[s.Start:s.End], want)
		}
	}
	if _, ok := p.IntegerSwitchPlan(f.ID, f.Parameters[0].Type); ok {
		t.Fatal("symbolic specialization")
	}
	if _, ok := p.IntegerSwitchPlan(e.Subject.Operator, f.Result); ok {
		t.Fatal("ordinary operator")
	}

}

const switchSource = switchProviders + `choose[t: Add] = fn(x: t, n: Int) Int {
    switch sizeof(n) + 1 { 0xA { n + 1 } else { n - 1 } }
}`

func switchFunction(t *testing.T, src string) (IndexedProgram, *Function) {
	t.Helper()
	p := buildParsedSignatureTestProgram(t, src)
	if !p.Valid() {
		t.Fatal(p.Dump())
	}
	for i := range p.Functions {
		if p.Functions[i].Generic {
			return p, &p.Functions[i]
		}
	}
	t.Fatal("missing generic")
	return p, nil
}

func TestIntegerSwitchPlanScope(t *testing.T) {
	p, f := switchFunction(t, switchSource)
	e, ok := p.IntegerSwitchPlan(f.ID, f.Result)
	if !ok || e.Subject.Left.Sizeof != 2 || e.Subject.Operator != e.Cases[0].Value.Operator {
		t.Fatal(e)
	}
	for id, name := range map[FunctionID]string{e.Subject.Operator: "add", e.Else.Operator: "sub"} {
		op, _ := p.Functions.Find(id)
		d, _ := p.Declarations.Find(op.Declaration)
		if d.Name != name {
			t.Fatal(d)
		}
	}
	key := e.Cases[0].Key.Literal.IntegerLiteral
	if key.Base != 16 || key.Text != "0xA" || string(key.Magnitude) != "\x0a" || !key.Valid() {
		t.Fatal(key)
	}
	key.Magnitude[0]++
	e.Subject.Operator = 0
	if !p.Valid() {
		t.Fatal("plan aliases checked data")
	}
	for _, src := range []string{
		switchSource + "\nsizeof = fn(x: Int) Int { x }",
		strings.Replace(switchSource, "x: t, n:", "x: t, flag: Bool, n:", 1),
	} {
		p, f := switchFunction(t, src)
		if _, ok := p.IntegerSwitchPlan(f.ID, f.Result); ok {
			t.Fatal(src)
		}
	}
}

func TestIntegerSwitchPlanInvalid(t *testing.T) {
	for name, mutate := range map[string]func(*Function, *switchOperand){
		"owner":            func(f *Function, _ *switchOperand) { f.integerSwitch.owner++ },
		"scope":            func(f *Function, _ *switchOperand) { f.integerSwitch.scope++ },
		"truth":            func(f *Function, _ *switchOperand) { f.integerSwitch.truth.Predicate++ },
		"other body":       func(f *Function, _ *switchOperand) { f.BodyReference = 1 },
		"missing contract": func(f *Function, _ *switchOperand) { f.Requirements = nil },
		"eq":               func(_ *Function, n *switchOperand) { n.target = n.inputs[0].target },
		"operation":        func(_ *Function, n *switchOperand) { n.inputs[0].target = n.inputs[3].target },
		"sizeof":           func(_ *Function, n *switchOperand) { n.inputs[0].inputs[0].slot = 1 },
		"parameter":        func(_ *Function, n *switchOperand) { n.inputs[3].inputs[0].name = "x" },
		"case order":       func(_ *Function, n *switchOperand) { n.inputs[2], n.inputs[3] = n.inputs[3], n.inputs[2] },
		"origin":           func(_ *Function, n *switchOperand) { n.at.File++ },
		"short sizeof":     func(_ *Function, n *switchOperand) { v := n.inputs[0].inputs[0]; v.at.End = v.at.Start + 1 },
		"literal":          func(_ *Function, n *switchOperand) { n.inputs[1].literal.IntegerLiteral.Magnitude[0]++ },
		"constructor":      func(_ *Function, n *switchOperand) { n.inputs[1].target++ },
		"cycle":            func(_ *Function, n *switchOperand) { n.inputs[3] = n },
		"binary start":     func(_ *Function, n *switchOperand) { n.inputs[0].at.Start-- },
		"switch start":     func(_ *Function, n *switchOperand) { n.at.Start = n.inputs[0].at.Start },
		"missing fallback": func(_ *Function, n *switchOperand) { n.inputs = n.inputs[:3] },
	} {
		t.Run(name, func(t *testing.T) {
			p, f := switchFunction(t, switchSource)
			if f.integerSwitch == nil {
				t.Fatal("no checked body")
			}
			mutate(f, f.integerSwitch.root)
			if _, ok := p.IntegerSwitchPlan(f.ID, f.Result); ok || p.Valid() {
				t.Fatalf("accepted mutation: plan=%t valid=%t", ok, p.Valid())
			}
		})
	}
}
