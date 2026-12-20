package ir

import (
	"strings"
	"testing"
)

func genericLoopChoiceSource() string {
	src := strings.NewReplacer(
		" eq? = fn(a,a)", " lt? = fn(a,a) Bool\n eq? = fn(a,a)",
		"render[a:", `width[t: Digits] = fn(x: t, n: Int) Int { switch sizeof(x) { 8 { n } else { 0 } } }
render[a:`,
		"text =", `neg = x < zero
 cap = width(x, base) + if neg { 1 } else { 0 }
 text =`,
		"array(Byte, 1)", "array(Byte, cap)").Replace(genericStringLoop)
	// Equal-length names let forged reads retain the original use spans.
	return strings.NewReplacer("zero", "z", "base", "n").Replace(src)
}

func TestGenericLoopChoiceArmReads(t *testing.T) {
	for _, tc := range []struct {
		name, arms   string
		retargetTrue bool
	}{
		{"true", "{ n } else { m }", true},
		{"false", "{ n } else { m }", false},
		{"true with constant else", "{ n } else { 0 }", true},
		{"false with constant then", "{ 1 } else { m }", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			src := strings.NewReplacer(
				"x: a, n: Int)", "x: a, n: Int, m: Int)",
				"x: Int, n: Int)", "x: Int, n: Int, m: Int)",
				"render(x,n)", "render(x,n,m)",
				"if neg { 1 } else { 0 }", "if neg "+tc.arms,
			).Replace(genericLoopChoiceSource())
			p, d := buildSelectiveFunctions(t, "lib", "answer: 1\n", src)
			f, _ := functionByName(p, "render")
			relay, _ := functionByName(p, "relay")
			if len(d.Diagnostics) != 0 || f.loop == nil || !p.Valid() || !p.StringForward(relay.ID) {
				t.Fatal("missing valid loop", d.Formatted)
			}
			integer := relay.Parameters[0].Type
			op := relay.StraightLine.Operations[0]
			choice := f.loop.Prefix[2].Value.Operations[1].Choice
			if tc.retargetTrue {
				u := &choice.True.Uses[0]
				u.Name, u.Parameter = "m", 3
			} else {
				u := &choice.False.Uses[0]
				u.Name, u.Parameter = "n", 2
			}
			// Keep the stage summary consistent; prefix evidence must stand alone.
			f.loop.parameters = f.loop.parameterReads()
			_, loop := p.LoopBody(f.ID, integer)
			_, callee := p.IntegerCallee(op, integer)
			valid, forward := p.Valid(), p.StringForward(relay.ID)
			if valid || loop || callee || forward {
				t.Fatalf("accepted retargeted arm: Valid=%t LoopBody=%t IntegerCallee=%t StringForward=%t", valid, loop, callee, forward)
			}
		})
	}
}

func TestGenericLoopChoiceStageReads(t *testing.T) {
	for _, tc := range []struct {
		name, left string
		step       bool
	}{
		{"direct capacity", "n", false},
		{"helper capacity", "width(x, n)", false},
		{"step divisor", "width(x, n)", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			src := strings.NewReplacer("width(x, n) +", tc.left+" +", "cap", "k").Replace(genericLoopChoiceSource())
			p, d := buildSelectiveFunctions(t, "lib", "answer: 1\n", src)
			f, _ := functionByName(p, "render")
			relay, _ := functionByName(p, "relay")
			if len(d.Diagnostics) != 0 || f.loop == nil || !p.Valid() || !p.StringForward(relay.ID) {
				t.Fatal("missing valid loop", d.Formatted)
			}
			integer := relay.Parameters[0].Type
			op := relay.StraightLine.Operations[0]
			capacity := &f.loop.Initial[1].Operations[0].Uses[0]
			divisor := &f.loop.Step[0].Operations[0].Uses[1]
			if capacity.Name != "k" || capacity.Parameter != 5 || divisor.Name != "n" || divisor.Parameter != 2 {
				t.Fatal(*capacity, *divisor)
			}
			// Both Int bindings are visible at both sites. Preserve the use span.
			if tc.step {
				divisor.Name, divisor.Parameter = capacity.Name, capacity.Parameter
			} else {
				capacity.Name, capacity.Parameter = divisor.Name, divisor.Parameter
			}
			f.loop.parameters = f.loop.parameterReads()
			_, loop := p.LoopBody(f.ID, integer)
			_, callee := p.IntegerCallee(op, integer)
			valid, forward := p.Valid(), p.StringForward(relay.ID)
			if valid || loop || callee || forward {
				t.Fatalf("accepted retargeted read: Valid=%t LoopBody=%t IntegerCallee=%t StringForward=%t", valid, loop, callee, forward)
			}
		})
	}
}

func TestGenericLoopChoice(t *testing.T) {
	src := genericLoopChoiceSource()
	p, d := buildSelectiveFunctions(t, "lib", "answer: 1\n", src)
	f, _ := functionByName(p, "render")
	relay, _ := functionByName(p, "relay")
	if !p.Valid() || len(d.Diagnostics) != 0 || f.loop == nil || !p.StringForward(relay.ID) || len(f.OpenCalls) != 4 {
		t.Fatal(p.Valid(), d.Formatted, len(f.Requirements), f.OpenCalls, f.loop != nil)
	}
	integer := relay.Parameters[0].Type
	op := relay.StraightLine.Operations[0]
	l, ok := p.LoopBody(f.ID, integer)
	if !ok || len(l.Prefix) != 4 {
		t.Fatal("missing checked prefix")
	}
	neg := l.Prefix[1].Value.Operations[0]
	ops := l.Prefix[2].Value.Operations
	if len(ops) != 3 || ops[1].Choice == nil || ops[1].Choice.producer != neg.Call ||
		ops[1].Uses[0].Parameter != 4 || ops[1].Choice.Truth.Predicate == 0 ||
		ops[0].Plan.Function != f.OpenCalls[0].Callee || ops[2].Uses[0].Definition != 1 || ops[2].Uses[1].Definition != 2 {
		t.Fatal(ops)
	}
	call, _ := p.findCall(op.Call)
	r := p.FindCallCandidatesWithResolution(call)
	if len(r.OperationEvidence) != 4 || r.OperationEvidence[1].Operation != neg.Plan.Function {
		t.Fatal(r.OperationEvidence)
	}
	r.OperationEvidence[1].Operation = r.OperationEvidence[2].Operation
	if _, ok := p.checkedTarget(r); ok {
		t.Fatal("accepted wrong comparison provider")
	}
	for i := range l.operands {
		l.operands[i].Parameter = 0
	}
	if !p.Valid() {
		t.Fatal("LoopBody aliased stage operand evidence")
	}
	for name, change := range map[string]func([]BodyOperation){
		"missing stage operands": func([]BodyOperation) { f.loop.operands = nil },
		"producer":               func(o []BodyOperation) { o[1].Choice.producer = o[0].Call },
		"truth":                  func(o []BodyOperation) { o[1].Choice.Truth.Predicate = 0 },
		"helper site":            func(o []BodyOperation) { f.OpenCalls[0].Origin.Primary.Start++ },
		"helper term": func(o []BodyOperation) {
			u := &o[0].Uses[1]
			u.Name, u.Parameter = "z", 3
		},
		"helper sibling": func(o []BodyOperation) {
			u := &o[0].Uses[0]
			u.Name, u.Parameter = "z", 3
		},
		"comparison swap": func(o []BodyOperation) {
			u := f.loop.Prefix[1].Value.Operations[0].Uses
			u[0].Name, u[0].Parameter = "z", 3
			u[1].Name, u[1].Parameter = "x", 1
		},
		"comparison fixed": func(o []BodyOperation) {
			u := f.loop.Prefix[1].Value.Operations[0].Uses
			for i := range u {
				u[i].Name, u[i].Parameter = "n", 2
			}
		},
		"comparison term": func(o []BodyOperation) {
			u := &f.loop.Prefix[1].Value.Operations[0].Uses[1]
			u.Name, u.Parameter = "n", 2
		},
	} {
		t.Run(name, func(t *testing.T) {
			saved := f.loop.cloneStages()
			edge := f.OpenCalls[0]
			defer func() { *f.loop = *saved; f.OpenCalls[0] = edge }()
			change(f.loop.Prefix[2].Value.Operations)
			f.loop.parameters = f.loop.parameterReads()
			_, callee := p.IntegerCallee(op, integer)
			if _, ok := p.LoopBody(f.ID, integer); ok || callee || p.Valid() || p.StringForward(relay.ID) {
				t.Fatal("accepted corrupt choice")
			}
		})
	}
	// The open check and full concrete trial succeed; a later unsupported
	// expression must not publish even the already-selected helper call.
	source, _, _ := strings.Cut(src, "relay =")
	q, report := buildSelectiveFunctions(t, "lib", "answer: 1\n", strings.Replace(source, "n - 2", "n - 1 - 1", 1))
	g, _ := functionByName(q, "render")
	if !q.Valid() || len(report.Diagnostics) != 0 || len(g.OpenCalls) != 4 || g.loop != nil || len(q.Calls) != 0 {
		t.Fatal(report.Formatted, len(g.OpenCalls), len(q.Calls))
	}
}
