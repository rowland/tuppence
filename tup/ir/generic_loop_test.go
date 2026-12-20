package ir

import (
	"strings"
	"testing"
)

const countSource = conditionalTypes + `eq? = fn(a: Int,b: Int) Bool { internal.eq?(a.0,b.0) }
div = fn(a: Int,b: Int) Int { internal.div(a.0,b.0) }
add = fn(a: Int,b: Int) Int { internal.add(a.0,b.0) }
Digits[a] = contract(
 new = fn(0) a
 eq? = fn(a,a) Bool
 div = fn(a,Int) a
)
digits[a: Digits] = fn(x: a, base: Int) Int {
 zero = a(0)
 _, total = for n, acc = (x, 0); n != zero { (n / base, acc + 1) }
 total
}`

func TestGenericLoopEvidence(t *testing.T) {
	p := buildParsedSignatureTestProgram(t, countSource+"\nuse = fn(x: Int, y: Int) Int { digits(x,y) }")
	f, _ := functionByName(p, "digits")
	caller, _ := functionByName(p, "use")
	if !p.Valid() || !f.Generic || f.loop == nil || caller.StraightLine == nil || caller.StraightLine.Result != 1 {
		t.Fatal(p.Dump())
	}
	op := caller.StraightLine.Operations[0]
	concrete, ok := p.IntegerCallee(op, f.Result)
	if !ok || concrete.Parameters[0].Type != f.Result || f.Parameters[0].Type == f.Result {
		t.Fatal("missing Int substitution")
	}
	call, _ := p.findCall(op.Call)
	r := p.FindCallCandidatesWithResolution(call)
	if len(r.OperationEvidence) != 3 {
		t.Fatal(r)
	}
	for i, e := range r.OperationEvidence {
		r.OperationEvidence[i].Operation = f.ID
		if _, ok := p.checkedTarget(r); ok {
			t.Fatal("accepted wrong provider", i)
		}
		r.OperationEvidence[i] = e
	}
	r.GenericBindings[0].Deferred = true
	if _, ok := p.checkedTarget(r); ok {
		t.Fatal("accepted deferred binding")
	}
	// Changing new(0) to new(1) keeps the same storage provider.
	zero := f.Requirements[0].Literals[0]
	one := f.loop.Step[1].Operations[0].Plan.Arguments[1].Source
	if one.IntegerLiteral == nil || one.IntegerLiteral.Text != "1" {
		t.Fatal("missing counter operand")
	}
	for _, change := range []struct {
		name   string
		mutate func()
	}{
		{"binder instead of fixed divisor", func() { f.Requirements[2].Parameters[1] = f.Parameters[0].Type }},
		{"fixed comparison", func() { f.Requirements[1].Parameters[1] = f.Result }},
		{"different literal", func() { f.Requirements[0].Literals[0] = one }},
		{"constructor", func() { f.loop.Prefix[0].Value.Operations[0].Plan.Function = f.ID }},
		{"wrong add", func() { f.loop.Step[1].Operations[0].Plan.Function = f.loop.Step[0].Operations[0].Plan.Function }},
		{"stale prefix", func() { f.loop.Prefix[0].Definition.Start++ }},
		{"projection", func() { f.loop.Result = 0 }},
		{"past last slot", func() { f.loop.Result = len(f.loop.Initial) }},
		{"negative projection", func() { f.loop.Result = -1 }},
		{"extra step", func() { f.loop.Step = append(f.loop.Step, f.loop.Step[0]) }},
		{"missing initializer", func() { f.loop.Initial = nil }},
	} {
		t.Run(change.name, func(t *testing.T) {
			saved, ok := p.LoopBody(f.ID, f.Result)
			if !ok {
				t.Fatal("missing original loop")
			}
			defer func() {
				*f.loop = *saved
				f.Requirements[0].Literals[0] = zero
				f.Requirements[2].Parameters[1] = f.Result
				f.Requirements[1].Parameters[1] = f.Parameters[0].Type
			}()
			change.mutate()
			if _, ok := p.LoopBody(f.ID, f.Result); ok || p.Valid() {
				t.Fatal("accepted corrupt loop")
			}
			if _, ok := p.IntegerCallee(op, f.Result); ok {
				t.Fatal("executed corrupt loop")
			}
		})
	}
}

func TestGenericIntegerSwitchDefaults(t *testing.T) {
	p := buildParsedSignatureTestProgram(t, countSource+`
choose[a: Digits] = fn(x: a, base: 2, other: 3) Int {
 switch base { 2 { other } else { 4 } }
}
use = fn(x: Int) Int { choose(x, other: 7) }
all = fn(x: Int) Int { choose(x) }`)
	for _, name := range []string{"use", "all"} {
		caller, _ := functionByName(p, name)
		if !p.Valid() || caller.StraightLine == nil || caller.StraightLine.Result != 1 {
			t.Fatalf("missing %s default call", name)
		}
		op := caller.StraightLine.Operations[0]
		call, _ := p.findCall(op.Call)
		resolution := p.FindCallCandidatesWithResolution(call)
		args, ok := p.IntegerDefaults(op)
		target, valid := p.IntegerCallee(op, caller.Result)
		if !ok || !valid || len(args) != 3-len(op.Uses) || args[0].Parameter != 1 ||
			args[0].Source.IntegerLiteral.Text != "2" || len(target.Parameters) != 3 || len(resolution.OperationEvidence) == 0 {
			t.Fatal(name, args, valid)
		}
		// A typed binder is required even if every fixed slot has a default.
		decl, _ := p.findFunction(op.Plan.Function)
		decl.Parameters[0].Default = decl.Parameters[1].Default
		if _, ok := p.IntegerCallee(op, caller.Result); ok {
			t.Fatal("accepted default on binder formal")
		}
		decl.Parameters[0].Default = 0
		savedEvidence := resolution.OperationEvidence[0]
		resolution.OperationEvidence[0].Operation = decl.ID
		if _, ok := p.checkedTarget(resolution); ok {
			t.Error("accepted substituted operation provider")
		}
		resolution.OperationEvidence[0] = savedEvidence
		resolution.OperationEvidence[0].Candidate = caller.ID
		if _, ok := p.checkedTarget(resolution); ok {
			t.Error("accepted evidence for another candidate")
		}
		resolution.OperationEvidence[0] = savedEvidence
		resolution.OperationEvidence = resolution.OperationEvidence[1:]
		if _, ok := p.checkedTarget(resolution); ok {
			t.Fatal("omission discharged a missing requirement")
		}
		slot := &op.Plan.Defaults[0]
		saved := *slot
		slot.Parameter = 0
		if _, ok := p.IntegerCallee(op, caller.Result); ok || p.Valid() {
			t.Fatal("accepted default for binder")
		}
		*slot = saved
		def, _ := p.Defaults.Find(slot.Default)
		for i := range p.Expressions {
			e := &p.Expressions[i]
			if e.ID == def.Expression {
				ctor := e.Constructor
				e.Constructor = 0
				if _, ok := p.IntegerCallee(op, caller.Result); ok {
					t.Fatal("accepted stale constructor")
				}
				e.Constructor = ctor
			}
		}
	}
}

func TestGenericIntegerSwitchLiteralEvidence(t *testing.T) {
	p := buildParsedSignatureTestProgram(t, countSource+`
choose[a: Digits] = fn(x: a, base: Int) Int {
 switch base { 2 { 8 } else { 4 } }
}
use = fn(x: Int) Int { choose(x,2) }`)
	f, _ := functionByName(p, "choose")
	caller, _ := functionByName(p, "use")
	if !p.Valid() || f.selection == nil || caller.StraightLine == nil || caller.StraightLine.Result != 1 {
		t.Fatal("missing generic switch or caller", f.Requirements, caller.StraightLine)
	}
	call, _ := p.findCall(caller.StraightLine.Operations[0].Call)
	r := p.FindCallCandidatesWithResolution(call)
	if _, ok := p.checkedTarget(r); !ok || len(r.OperationEvidence) == 0 || !r.GenericBindings[0].Deferred {
		t.Fatal("missing deferred fixed-slot call evidence", r)
	}
	r.OperationEvidence = r.OperationEvidence[1:]
	if _, ok := p.checkedTarget(r); ok {
		t.Fatal("fixed literal discharged an unrelated operation requirement")
	}
}

func TestGenericLoopLiteralBase(t *testing.T) {
	p := buildParsedSignatureTestProgram(t, countSource+`
use = fn() Int { digits(Int(-123),10) }
first = fn() Int { digits(-123,Int(10)) }
both = fn() Int { digits(-123,10) }`)
	for _, name := range []string{"first", "both"} {
		f, _ := functionByName(p, name)
		if b := f.StraightLine; b != nil && b.Result != 0 {
			t.Fatal("executed unbound call", name)
		}
	}
	caller, _ := functionByName(p, "use")
	b := caller.StraightLine
	if !p.Valid() || b == nil || b.Result != 2 {
		t.Fatal("missing call with contextual literal")
	}
	op := b.Operations[1]
	arg := &op.Plan.Arguments[1]
	ctor, ok := p.findFunction(arg.Constructor)
	if !ok || ctor.Result != caller.Result || arg.Parameter != 1 || arg.Adaptation != AdaptLiteral || arg.Storage != StorageI64 || arg.Source.IntegerLiteral == nil || arg.Source.IntegerLiteral.Text != "10" {
		t.Fatal("wrong base adaptation", arg)
	}
	if _, ok := p.IntegerCallee(op, caller.Result); !ok {
		t.Fatal("missing specialization")
	}
	arg.Constructor = op.Plan.Function
	if _, ok := p.IntegerCallee(op, caller.Result); ok || p.Valid() {
		t.Fatal("accepted corrupt base constructor")
	}
}

func TestGenericLoopTypedArguments(t *testing.T) {
	p := buildParsedSignatureTestProgram(t, countSource+`
use = fn() Int { digits(Int(-123),Int(10)) }
later = fn() Int { digits(-123,10) }`)
	caller, _ := functionByName(p, "use")
	b := caller.StraightLine
	if !p.Valid() || b == nil || b.Result != 3 {
		t.Fatal("missing nested construction")
	}
	call, _ := p.findCall(b.Operations[2].Call)
	for i, a := range call.Arguments {
		if a.FromCall == 0 || a.FromCall != b.Operations[i].Call || b.Operations[2].Uses[i].Definition != i+1 {
			t.Fatal("lost producer", i)
		}
	}
	later, _ := functionByName(p, "later")
	if b := later.StraightLine; b != nil && b.Result != 0 && !b.Unsupported.Valid() {
		t.Fatal("executed untyped arguments")
	}
	b.Operations[2].Uses[1].Definition = 1
	if p.Valid() {
		t.Fatal("accepted swapped producer")
	}
}

func TestGenericLoopDefinitionScope(t *testing.T) {
	lib := strings.NewReplacer("Int = type", "Int: type", "digits[a: Digits] = fn", "digits[a: Digits]: fn").Replace(countSource)
	p, r := buildSelectiveFunctions(t, "zlib", lib, `(Int) = import("zlib")
(digits) = import("zlib")
div = fn(a: Int,b: Int) Int { 0 }
add = fn(a: Int,b: Int) Int { 0 }
use = fn(x: Int, y: Int) Int { digits(x,y) }`)
	f, _ := functionByName(p, "digits")
	caller, _ := functionByName(p, "use")
	if len(r.Diagnostics) != 0 || f.loop == nil || caller.StraightLine == nil || caller.StraightLine.Result != 1 {
		t.Fatal(r.Formatted, f.ID, caller.StraightLine)
	}
	for _, step := range f.loop.Step {
		op, _ := p.findFunction(step.Operations[0].Plan.Function)
		d, _ := p.findDeclaration(op.Declaration)
		if d.Scope == ScopeID(p.PrimaryModule) {
			t.Fatal("used caller provider", d.Name)
		}
	}
}

func TestGenericLoopRollback(t *testing.T) {
	// The ordinary loop supports the nested step, but it is outside this
	// specialization. Only the preinstalled requirement constructor survives.
	p := buildParsedSignatureTestProgram(t, strings.Replace(countSource, "acc + 1", "acc + 1 + 1", 1))
	f, _ := functionByName(p, "digits")
	if !p.Valid() || f.loop != nil || len(p.Calls) != 0 || len(p.Functions) != 7 || len(p.Declarations) != 9 {
		t.Fatal("failed specialization leaked rows", len(p.Calls), len(p.Functions), len(p.Declarations))
	}
}
