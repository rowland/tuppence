package ir

import (
	"strings"
	"testing"
)

const genericStringLoop = `shl = fn(xs: []Byte, x: Byte) []Byte { internal.append(xs, x) }
` + genericStringLoopBody

const genericStringLoopBody = loopIndexTypes + `eq? = fn(a: Int,b: Int) Bool { internal.eq?(a.0,b.0) }
div = fn(a: Int,b: Int) Int { internal.div(a.0,b.0) }
Digits[a] = contract(
 new = fn(0) a
 eq? = fn(a,a) Bool
 div = fn(a,Int) a
)
render[a: Digits] = fn(x: a, base: Int) String {
 zero = a(0)
 text = "AB"
 _, result = for j, out = (x, array(Byte, 1)); j != zero {
  pos = base - 2
  b = text[pos] || { return "!" }
  (j / base, out << b)
 }
 String(result)
}
relay = fn(x: Int, base: Int) String { render(x,base) }
`

func TestGenericStringLoopArrayCalls(t *testing.T) {
	for _, form := range loopArrayForms {
		t.Run(form.expr, func(t *testing.T) {
			src := strings.Replace(genericStringLoopBody, "out << b", form.expr, 1)
			written := strings.Contains(form.expr, "(")
			t.Run("missing provider", func(t *testing.T) {
				p, d := buildSelectiveFunctions(t, "lib", "answer: 1\n", src)
				f, _ := functionByName(p, "render")
				if len(d.Diagnostics) != 1 || d.Diagnostics[0].Code != "GENERIC_CONTRACT_BODY_UNSUPPORTED" || len(f.OpenCalls) != 0 || f.loop != nil {
					t.Errorf("missing provider: %v, calls=%v", d.Formatted, f.OpenCalls)
				}
			})
			p, d := buildSelectiveFunctions(t, "lib", "answer: 1\n", src+form.name+" = fn(xs: []Byte, x: Byte) []Byte { internal.append(xs, x) }\n")
			f, _ := functionByName(p, "render")
			provider, _ := functionByName(p, form.name)
			relay, _ := functionByName(p, "relay")
			if len(d.Diagnostics) != 0 || !p.Valid() || len(f.OpenCalls) != 3 || !p.StringForward(relay.ID) {
				t.Fatal(d.Formatted, f.OpenCalls)
			}
			edge := &f.OpenCalls[1]
			if edge.Callee != provider.ID || edge.Result != provider.Result || edge.UFCS != strings.Contains(form.expr, ".") || edge.shiftOperator == written {
				t.Fatal(edge)
			}
			edge.shiftOperator = written
			if p.Valid() || p.StringForward(relay.ID) {
				t.Fatal("accepted changed operator evidence")
			}
			edge.shiftOperator = !written
			edge.UFCS = !edge.UFCS
			if p.Valid() || p.StringForward(relay.ID) {
				t.Fatal("accepted changed call syntax")
			}
		})
	}
}

func TestGenericStringLoopProvider(t *testing.T) {
	const provider = `shl[[]Byte] = fn(xs: []Byte, x: Byte) []Byte { internal.append(xs, x) }
`
	p, d := buildSelectiveFunctions(t, "lib", "answer: 1\n", genericStringLoopBody+provider)
	f, _ := functionByName(p, "render")
	relay, _ := functionByName(p, "relay")
	fn, _ := functionByName(p, "shl")
	if len(d.Diagnostics) != 0 || len(relay.Parameters) == 0 || !fn.ID.Valid() {
		t.Fatal(d.Formatted)
	}
	integer := relay.Parameters[0].Type
	l, ok := p.LoopBody(f.ID, integer)
	if !ok || !p.Valid() || !p.StringForward(relay.ID) || len(f.OpenCalls) != 3 {
		t.Fatal(d.Formatted, ok, p.Valid(), f.OpenCalls)
	}
	s := l.Step[1].Operations[0].Shift
	edge := &f.OpenCalls[1]
	decl, found := p.Declarations.Find(f.Declaration)
	if s == nil || !found || s.Scope != decl.Scope || s.Callee != fn.ID || s.Result != fn.Result ||
		edge.Callee != fn.ID || edge.Result != fn.Result || s.Input != l.slotType(1, 0) ||
		s.Result == s.Input || !p.sameArrayShape(s.Input, s.Result) {
		t.Fatalf("wrong provider or result: %+v", s)
	}
	// Even coordinated edits must agree with definition-site resolution.
	op := &f.loop.Step[1].Operations[0]
	edge.Result, op.Result, op.Shift.Result = s.Input, s.Input, s.Input
	if _, ok := p.LoopBody(f.ID, integer); ok || p.Valid() {
		t.Fatal("accepted the slot ID as the provider result")
	}
	edge.Result, op.Result, op.Shift.Result = fn.Result, fn.Result, fn.Result
	edge.Callee, op.Shift.Callee = 0, 0
	if _, ok := p.LoopBody(f.ID, integer); ok || p.Valid() {
		t.Fatal("accepted built-in in place of selected provider")
	}
}

func TestGenericStringLoopProviderMismatch(t *testing.T) {
	const provider = `shl = fn(xs: []Byte, x: Byte) []Int { array(Int, 1) }
`
	_, d := buildSelectiveFunctions(t, "lib", "answer: 1\n", genericStringLoopBody+provider)
	if len(d.Diagnostics) != 1 || d.Diagnostics[0].Code != "GENERIC_CONTRACT_BODY_UNSUPPORTED" || d.Diagnostics[0].Message != "loop step must match initializer arity and types" {
		t.Fatal(d.Formatted)
	}
}

func TestGenericStringLoopStages(t *testing.T) {
	// Both projected integers specialize to Int, but only the quotient
	// can supply the binder argument to div in the second stage.
	src := strings.NewReplacer(
		"_, result = for j, out = (x, array(Byte, 1))", "quotient, result, count = for j, out, size = (x, array(Byte, 1), 0)",
		"base - 2", "size + 0",
		"out << b)", "out << b, size + 1)",
		"String(result)", `source = String(result)
 _, ordered, _ = for remaining, acc, j = (count, array(Byte, base), quotient); remaining > 0 {
  i = remaining - 1
  next = source[i] || { return "?" }
  (i, acc << next, j / base)
 }
 String(ordered)`).Replace(genericStringLoop)
	t.Run("terminal", func(t *testing.T) { checkGenericTerminal(t, src) })
	p, d := buildSelectiveFunctions(t, "lib", "answer: 1\n", src)
	f, _ := functionByName(p, "render")
	relay, _ := functionByName(p, "relay")
	integer := relay.Parameters[0].Type
	l, ok := p.LoopBody(f.ID, integer)
	if !ok || l.Next == nil || !p.Valid() || len(d.Diagnostics) != 0 || !p.StringForward(relay.ID) || len(f.OpenCalls) != 6 {
		t.Fatal(d.Formatted, ok, p.Valid(), f.OpenCalls)
	}
	op := relay.StraightLine.Operations[0]
	reject := func() {
		t.Helper()
		_, loop := p.LoopBody(f.ID, integer)
		_, callee := p.IntegerCallee(op, integer)
		if loop || callee || p.Valid() || p.StringForward(relay.ID) {
			t.Fatal("accepted corrupt stage")
		}
	}
	for i := 0; i < 3; i++ {
		a, b := &f.OpenCalls[i], &f.OpenCalls[i+3]
		*a, *b = *b, *a
		reject()
		*a, *b = *b, *a
	}
	for _, change := range []func(*CheckedLoop){
		func(l *CheckedLoop) { l.Next.Next = l },
		func(l *CheckedLoop) { l.Next.Step = nil },
		func(l *CheckedLoop) {
			u := &l.Next.Initial[1].Operations[0].Uses[0]
			u.Name, u.Parameter = "zero", 3
			l.Next.parameters = l.Next.parameterReads()
		},
		func(l *CheckedLoop) {
			u := &l.Next.Step[2].Operations[0].Uses[1]
			u.Name, u.Parameter = "zero", 3
			l.Next.parameters = l.Next.parameterReads()
		},
		func(l *CheckedLoop) {
			u := &l.Next.Step[0].Operations[0].Uses[0]
			// Substitute the other carried Int, whose initializer came
			// from the projected binder rather than the fixed count.
			*u = l.Next.Step[2].Operations[0].Uses[0]
			u.Origin = l.Next.Step[0].Origin
			l.Next.parameters = l.Next.parameterReads()
		},
	} {
		saved := *f.loop
		*f.loop = *l.cloneStages()
		change(f.loop)
		reject()
		*f.loop = saved
	}
	source, _, _ := strings.Cut(src, "relay =")
	q, report := buildSelectiveFunctions(t, "lib", "answer: 1\n", strings.Replace(source, "remaining - 1", "remaining - 1 - 0", 1))
	g, _ := functionByName(q, "render")
	if !q.Valid() || len(report.Diagnostics) != 0 || len(g.OpenCalls) != 6 || g.loop != nil || len(q.Calls) != 0 {
		t.Fatal(report.Formatted, len(g.OpenCalls), len(q.Calls))
	}
}

func checkGenericTerminal(t *testing.T, stages string) {
	base := strings.Replace(stages, "add =", "add[Int] =", 1)
	base = strings.Replace(base, "String(ordered)", "packed = String(ordered)\n TAIL", 1)
	for _, expr := range []string{"packed", `"-" + packed`, "base + packed"} {
		t.Run(expr, func(t *testing.T) {
			left := "String"
			if expr == "base + packed" {
				left = "Int"
			}
			src := "add[String] = fn(a: " + left + ", b: String) String { b }\n" + strings.Replace(base, "TAIL", expr, 1)
			p, d := buildSelectiveFunctions(t, "lib", "answer: 1\n", src)
			f, _ := functionByName(p, "render")
			relay, _ := functionByName(p, "relay")
			integer := relay.Parameters[0].Type
			l, ok := p.LoopBody(f.ID, integer)
			if !ok || !p.Valid() || len(d.Diagnostics) != 0 || !p.StringForward(relay.ID) || len(f.OpenCalls) != 6 || l.Next == nil || l.Next.Terminal == nil || len(l.Next.Terminal.Operations) != 1 {
				t.Fatal(d.Formatted, ok, f.OpenCalls)
			}
			op := l.Next.Terminal.Operations[0]
			u := &op.Uses[len(op.Uses)-1]
			if u.Parameter != 10 || u.Name != "packed" || u.Origin != l.Next.Construction.Binding.Use || src[op.Origin.Start:op.Origin.End] != expr || op.Result != f.Result {
				t.Fatal(op)
			}
			if expr == `"-" + packed` {
				// Reject a late open-term mismatch after checking the terminal
				// call. The independent declaration evidence must survive.
				bad, _, _ := strings.Cut(src, "relay =")
				bad = strings.Replace(bad, "remaining - 1", "remaining - 1 - 0", 1)
				q, report := buildSelectiveFunctions(t, "lib", "answer: 1\n", bad)
				g, _ := functionByName(q, "render")
				if !q.Valid() || len(report.Diagnostics) != 0 || len(g.OpenCalls) != 6 || g.loop != nil || len(q.Calls) != 0 {
					t.Fatal(report.Formatted, len(g.OpenCalls), len(q.Calls))
				}
			}
			if expr != "packed" {
				call, found := p.findCall(op.Call)
				provider, _ := p.findFunction(op.Plan.Function)
				if !found || call.Name != "add" || provider.Result != f.Result || call.Origin.Primary != op.Origin || left == "String" && call.Arguments[0].StringLiteral.Value != "-" {
					t.Fatal(call)
				}
			}
			u.Parameter = 4
			if !p.Valid() {
				t.Fatal("aliased query")
			}
			s := f.loop.Next
			actual := &s.Terminal.Operations[0]
			switch expr {
			case "packed":
				actual.Uses[0].Name, actual.Uses[0].Parameter = "source", 8
			case "base + packed":
				// Same width and specialized Int, but zero is open. Even
				// replacing the independent read list must not authorize it.
				actual.Uses[0].Name, actual.Uses[0].Parameter = "zero", 3
				s.terminalReads = s.continuationReads()
			default:
				actual.Plan.Function = f.ID
			}
			_, loop := p.LoopBody(f.ID, integer)
			_, callee := p.IntegerCallee(relay.StraightLine.Operations[0], integer)
			if loop || callee || p.Valid() || p.StringForward(relay.ID) {
				t.Fatal("accepted forged terminal")
			}
		})
	}
}

func TestGenericStringLoop(t *testing.T) {
	p, d := buildSelectiveFunctions(t, "lib", "answer: 1\n", genericStringLoop)
	f, _ := functionByName(p, "render")
	relay, _ := functionByName(p, "relay")
	integer := relay.Parameters[0].Type
	l, ok := p.LoopBody(f.ID, integer)
	if !ok || !p.Valid() || len(d.Diagnostics) != 0 || !p.StringForward(relay.ID) || l.ReturnType != relay.Result || l.Construction == nil {
		t.Fatal(d.Formatted, ok, p.Valid(), f.Requirements, f.OpenCalls, relay.StraightLine)
	}
	op := relay.StraightLine.Operations[0]
	q := p.Query()
	c, ok := q.IntegerCallee(op, integer)
	if !ok || c.Generic || c.Result != relay.Result || c.Parameters[0].Type != integer || f.Parameters[0].Type == integer {
		t.Fatal("incorrect substitution")
	}
	c.Parameters[0].Type = f.Result
	if _, ok := p.IntegerCallee(op, f.Result); ok || !p.Valid() {
		t.Fatal("wrong specialization or shared frame")
	}
	call, _ := p.findCall(op.Call)
	r := p.FindCallCandidatesWithResolution(call)
	if len(r.OperationEvidence) != 3 || len(f.OpenCalls) != 3 {
		t.Fatal(r)
	}
	for i, e := range r.OperationEvidence {
		r.OperationEvidence[i].Operation = f.ID
		if _, ok := p.checkedTarget(r); ok {
			t.Fatal("wrong provider", i)
		}
		r.OperationEvidence[i] = e
	}
	for i := range f.OpenCalls {
		edge := &f.OpenCalls[i]
		edge.Origin.Primary.Start++
		_, loop := p.LoopBody(f.ID, integer)
		_, callee := q.IntegerCallee(op, integer)
		if loop || callee || p.Valid() || p.StringForward(relay.ID) {
			t.Fatal("stale fixed call", i)
		}
		edge.Origin.Primary.Start--
	}
	for name, change := range map[string]func(){
		"fixed divisor": func() { f.Requirements[2].Parameters[1] = f.Parameters[0].Type },
		"comparison":    func() { f.Requirements[1].Parameters[1] = integer },
		"constructor":   func() { f.loop.Prefix[0].Value.Operations[0].Plan.Function = f.ID },
		"reservation":   func() { f.loop.Initial[1].Operations[0].Reserve.Element = "Other" },
		"index":         func() { f.loop.Locals[1].Value.Operations[0].Index.Function = f.ID },
		"shift":         func() { f.loop.Step[1].Operations[0].Shift.Callee = f.ID },
		"result":        func() { f.loop.Construction.Function = f.ID },
	} {
		t.Run(name, func(t *testing.T) {
			saved, _ := p.LoopBody(f.ID, integer)
			defer func() {
				*f.loop = *saved
				f.Requirements[2].Parameters[1] = integer
				f.Requirements[1].Parameters[1] = f.Parameters[0].Type
			}()
			change()
			_, loop := p.LoopBody(f.ID, integer)
			_, callee := q.IntegerCallee(op, integer)
			if loop || callee || p.Valid() || p.StringForward(relay.ID) {
				t.Fatal("accepted corruption", loop, callee)
			}
		})
	}
}

func TestGenericStringLoopPrefix(t *testing.T) {
	src := strings.NewReplacer("zero = a(0)\n text = \"AB\"", `if base < 2 || base > 16 { return "invalid base" }
 text = "AB"
 capacity = base + 0
 zero = a(0)
 if x == zero { return "0" }`, "array(Byte, 1)", "array(Byte, capacity)").Replace(genericStringLoop)
	p, d := buildSelectiveFunctions(t, "lib", "answer: 1\n", src)
	f, _ := functionByName(p, "render")
	relay, _ := functionByName(p, "relay")
	integer := relay.Parameters[0].Type
	l, ok := p.LoopBody(f.ID, integer)
	if !ok || !p.Valid() || len(d.Diagnostics) != 0 || !p.StringForward(relay.ID) || len(f.OpenCalls) != 3 || len(f.Requirements) != 3 {
		t.Fatal(d.Formatted, ok, p.Valid(), len(f.OpenCalls), len(f.Requirements))
	}
	if len(l.Guards) != 2 || l.Guards[0].After != 0 || l.Guards[1].After != 3 ||
		l.Guards[1].Condition.Operations[0].Uses[1].Parameter != 5 || l.Initial[1].Operations[0].Uses[0].Parameter != 4 {
		t.Fatal("wrong guard or reservation slot")
	}
	op := relay.StraightLine.Operations[0]
	for _, change := range []func(*CheckedLoop){
		func(l *CheckedLoop) {
			u := &l.Guards[1].Condition.Operations[0].Uses[1]
			u.Name, u.Parameter = "capacity", 4
		},
		func(l *CheckedLoop) { u := &l.Guards[0].Right.Operations[0].Uses[0]; u.Name, u.Parameter = "x", 1 },
		func(l *CheckedLoop) { u := &l.Prefix[1].Value.Operations[0].Uses[0]; u.Name, u.Parameter = "x", 1 },
		func(l *CheckedLoop) { u := &l.Initial[1].Operations[0].Uses[0]; u.Name, u.Parameter = "zero", 5 },
		func(l *CheckedLoop) {
			l.Prefix[1].Name = "a"
			l.Prefix[1].Definition.End = l.Prefix[1].Definition.Start + 1
			l.Initial[1].Operations[0].Uses[0].Name = "a"
		},
	} {
		saved := f.loop.cloneStages()
		change(f.loop)
		_, callee := p.IntegerCallee(op, integer)
		if _, ok := p.LoopBody(f.ID, integer); ok || callee || p.Valid() || p.StringForward(relay.ID) {
			t.Fatal("accepted fixed/binder swap or shadow")
		}
		*f.loop = *saved
	}
	source, _, _ := strings.Cut(src, "relay =")
	for _, tc := range []struct {
		binding string
		late    bool
	}{
		{"zero = Int(0)", false},
		{"a = base + 0\n zero = a(0)", false},
		{"zero = a(0)\n extra = base + 1 + 1", true},
	} {
		bad := strings.Replace(source, "zero = a(0)", tc.binding, 1)
		q, report := buildSelectiveFunctions(t, "lib", "answer: 1\n", bad)
		g, found := functionByName(q, "render")
		if !q.Valid() || g.loop != nil || len(q.Calls) != 0 {
			t.Fatal(tc, found, q.Diagnostics, len(q.Calls))
		}
		if tc.late {
			if !found || len(report.Diagnostics) != 0 || len(g.OpenCalls) != 3 {
				t.Fatal("expected full open check before rollback", found, report.Formatted)
			}
		} else if found || len(report.Diagnostics) != 1 || report.Diagnostics[0].Code != "GENERIC_CONTRACT_BODY_UNSUPPORTED" {
			t.Fatal("expected rejected constructor", tc, found, report.Formatted)
		}
	}
}

func TestGenericStringLoopRollback(t *testing.T) {
	// An extra fixed subtraction passes ordinary loop checking but fails
	// open-term replay after the complete concrete trial.
	source, _, _ := strings.Cut(genericStringLoop, "relay =")
	p, d := buildSelectiveFunctions(t, "lib", "answer: 1\n", strings.Replace(source, "base - 2", "base - 1 - 1", 1))
	f, _ := functionByName(p, "render")
	if len(d.Diagnostics) != 0 || !p.Valid() || len(f.OpenCalls) != 3 || f.loop != nil || len(p.Calls) != 0 {
		t.Fatal(d.Formatted, len(f.OpenCalls), len(p.Calls), len(p.Types), len(p.Functions), len(p.Declarations))
	}
	for _, replacement := range [][2]string{{"text[pos]", "text[j]"}, {"out << b", "out << j"}, {"array(Byte, 1)", "array(Byte, x)"}, {"base - 2", "j - 2"}} {
		src := strings.Replace(genericStringLoop, replacement[0], replacement[1], 1)
		p, _ := buildSelectiveFunctions(t, "lib", "answer: 1\n", src)
		f, _ := functionByName(p, "render")
		relay, _ := functionByName(p, "relay")
		if f.loop != nil || p.StringForward(relay.ID) || !p.Valid() {
			t.Fatal(replacement, p.Diagnostics)
		}
	}
}
