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
	if !f.Generic || !p.Valid() || !strings.Contains(p.Dump(), "switch owner=") {
		t.Fatal("missing checked switch")
	}
	e, ok := p.SwitchBody(f.ID, f.Result)
	if !ok || e == nil {
		t.Fatal("no Int plan", p.Dump())
	}
	if e.Equal != ids["eq?"] || e.Truth != (TruthPlan{Mode: TruthPredicate, Predicate: ids["true?"]}) || len(e.Cases) != 4 || e.Subject.Operations[1].Plan.Function != ids["mul"] || e.Subject.Operations[0].Sizeof != 1 || e.Subject.Operations[1].Plan.Arguments[1].Source.IntegerLiteral.Text != "8" || e.Else.Operations[0].Integer.IntegerLiteral.Text != "64" {
		t.Fatal(e)
	}
	inner := e.Cases[3].Body.Switch
	if inner.Subject.Operations[0].Uses[0].Parameter != 2 || inner.Equal != e.Equal || inner.Truth != e.Truth || inner.Cases[3].Keys[0].Operations[0].Integer.IntegerLiteral.Text != "16" || inner.Cases[3].Body.Operations[0].Integer.IntegerLiteral.Text != "17" {
		t.Fatal(inner)
	}
	for s, want := range map[Span]string{e.Origin: strings.TrimSpace(body), e.Subject.Origin: "sizeof(x) * 8", e.Subject.Operations[0].Origin: "sizeof(x)", inner.Subject.Origin: "base", inner.Cases[3].Keys[0].Origin: "16", inner.Cases[3].Body.Origin: "17"} {
		if s.File != f.Origin.Primary.File || src[s.Start:s.End] != want {
			t.Errorf("%v %q want %q", s, src[s.Start:s.End], want)
		}
	}
	if _, ok := p.SwitchBody(f.ID, f.Parameters[0].Type); ok {
		t.Fatal("symbolic specialization")
	}
	if _, ok := p.SwitchBody(e.Subject.Operations[1].Plan.Function, f.Result); ok {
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
	e, ok := p.SwitchBody(f.ID, f.Result)
	if !ok || e.Subject.Operations[0].Sizeof != 2 || e.Subject.Operations[1].Plan.Function != e.Cases[0].Body.Operations[0].Plan.Function {
		t.Fatal(e)
	}
	for id, name := range map[FunctionID]string{e.Subject.Operations[1].Plan.Function: "add", e.Else.Operations[0].Plan.Function: "sub"} {
		op, _ := p.Functions.Find(id)
		d, _ := p.Declarations.Find(op.Declaration)
		if d.Name != name {
			t.Fatal(d)
		}
	}
	key := e.Cases[0].Keys[0].Operations[0].Integer.IntegerLiteral
	if key.Base != 16 || key.Text != "0xA" || string(key.Magnitude) != "\x0a" || !key.Valid() {
		t.Fatal(key)
	}
	key.Magnitude[0]++
	e.Subject.Operations[1].Plan.Function = 0
	if !p.Valid() {
		t.Fatal("plan aliases checked data")
	}
	for _, src := range []string{
		switchSource + "\nsizeof = fn(x: Int) Int { x }",
		strings.Replace(switchSource, "x: t, n:", "x: t, flag: Bool, n:", 1),
	} {
		p, f := switchFunction(t, src)
		if _, ok := p.SwitchBody(f.ID, f.Result); ok {
			t.Fatal(src)
		}
	}
}

func TestIntegerSwitchPlanInvalid(t *testing.T) {
	for name, mutate := range map[string]func(*Function, *CheckedSwitch){
		"owner":            func(f *Function, n *CheckedSwitch) { n.owner++ },
		"scope":            func(f *Function, n *CheckedSwitch) { n.scope++ },
		"truth":            func(f *Function, n *CheckedSwitch) { n.Truth.Predicate++ },
		"other body":       func(f *Function, _ *CheckedSwitch) { f.BodyReference = 1 },
		"missing contract": func(f *Function, _ *CheckedSwitch) { f.Requirements = nil },
		"eq":               func(_ *Function, n *CheckedSwitch) { n.Equal = n.Subject.Operations[1].Plan.Function },
		"operation": func(_ *Function, n *CheckedSwitch) {
			n.Subject.Operations[1].Plan.Function = n.Else.Operations[0].Plan.Function
		},
		"sizeof":       func(_ *Function, n *CheckedSwitch) { n.Subject.Operations[0].Sizeof = 1 },
		"parameter":    func(_ *Function, n *CheckedSwitch) { n.Else.Operations[0].Uses[0].Name = "x" },
		"case order":   func(_ *Function, n *CheckedSwitch) { n.Cases[0].Body, *n.Else = *n.Else, n.Cases[0].Body },
		"origin":       func(_ *Function, n *CheckedSwitch) { n.Origin.File++ },
		"short sizeof": func(_ *Function, n *CheckedSwitch) { v := &n.Subject.Operations[0]; v.Origin.End = v.Origin.Start + 1 },
		"literal": func(_ *Function, n *CheckedSwitch) {
			n.Cases[0].Keys[0].Operations[0].Integer.IntegerLiteral.Magnitude[0]++
		},
		"constructor":        func(_ *Function, n *CheckedSwitch) { n.Cases[0].Keys[0].constructor++ },
		"cycle":              func(_ *Function, n *CheckedSwitch) { n.Else = &CheckedRegion{Origin: n.Origin, Switch: n} },
		"binary start":       func(_ *Function, n *CheckedSwitch) { n.Subject.Origin.Start-- },
		"switch start":       func(_ *Function, n *CheckedSwitch) { n.Origin.Start = n.Subject.Origin.Start },
		"missing fallback":   func(_ *Function, n *CheckedSwitch) { n.Else = nil },
		"empty alternatives": func(_ *Function, n *CheckedSwitch) { n.Cases[0].Keys = nil },
		"stale local":        func(_ *Function, n *CheckedSwitch) { n.Subject.Operations[1].Uses[0].Definition = 2 },
		"mixed region":       func(_ *Function, n *CheckedSwitch) { n.Subject.Switch = n },
		"wrong result":       func(_ *Function, n *CheckedSwitch) { n.Result++ },
	} {
		t.Run(name, func(t *testing.T) {
			p, f := switchFunction(t, switchSource)
			if f.selection == nil {
				t.Fatal("no checked body")
			}
			mutate(f, f.selection)
			if _, ok := p.SwitchBody(f.ID, f.Result); ok || p.Valid() {
				t.Fatalf("accepted mutation: plan=%t valid=%t", ok, p.Valid())
			}
		})
	}
}
