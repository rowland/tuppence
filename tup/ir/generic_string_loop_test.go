package ir

import (
	"strings"
	"testing"
)

const genericStringLoop = loopIndexTypes + `eq? = fn(a: Int,b: Int) Bool { internal.eq?(a.0,b.0) }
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
