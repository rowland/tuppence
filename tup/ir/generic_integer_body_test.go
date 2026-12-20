package ir

import "testing"

func TestGenericIntegerBody(t *testing.T) {
	p := buildParsedSignatureTestProgram(t, `Int = type(internal.I64)
use = fn(x: Int) Int { make_zero(x) }
make_zero[a] = fn(x: a) a { a(0) }`)
	if !p.Valid() || p.Functions[0].StraightLine == nil || p.Functions[0].StraightLine.Result != 1 {
		t.Fatal(p.Dump())
	}
	caller, generic := p.Functions[0].StraightLine, p.Functions[1]
	if !generic.Generic || generic.StraightLine == nil || generic.Result != generic.Parameters[0].Type || generic.Result == caller.Operations[0].Result {
		t.Fatal(p.Dump())
	}
	op := caller.Operations[0]
	concrete, ok := p.IntegerCallee(op, op.Result)
	if !ok || concrete.Result != op.Result || concrete.Parameters[0].Type != op.Result || concrete.ID != generic.ID {
		t.Fatal(p.Dump())
	}
	ctor := concrete.StraightLine.Operations[0]
	target, _ := p.Functions.Find(ctor.Plan.Function)
	owner, _ := p.Declarations.Find(target.Declaration)
	typ, _ := p.Types.Find(op.Result)
	if owner.OwnerType != typ.Declaration || target.Storage != StorageI64 || ctor.Plan.Arguments[0].Source.IntegerLiteral.Text != "0" {
		t.Fatal(p.Dump())
	}
	concrete.Parameters[0].Type = 0
	concrete.StraightLine.Operations[0].Plan.Function = 0
	ctor.Plan.Arguments[0].Source.IntegerLiteral.Magnitude[0] = 9
	if !p.Valid() {
		t.Fatal("specialization aliases the checked declaration")
	}
	stale := op
	stale.Origin.Start++
	if _, ok := p.IntegerCallee(stale, op.Result); ok {
		t.Fatal("accepted stale caller origin")
	}
	stale = op
	stale.Plan.Arguments = append(stale.Plan.Arguments[:0:0], op.Plan.Arguments...)
	stale.Plan.Arguments[0].Source.Type = generic.Result
	if _, ok := p.IntegerCallee(stale, op.Result); ok {
		t.Fatal("accepted stale caller source")
	}
	call, _ := p.Calls.Find(op.Call)
	r := p.FindCallCandidatesWithResolution(call)
	if len(r.OperationEvidence) != 1 {
		t.Fatal(r)
	}
	r.OperationEvidence[0].Operation = generic.ID
	if _, ok := p.checkedTarget(r); ok {
		t.Fatal("accepted a different provider")
	}
	generic.StraightLine.Operations[0].Plan.Function = 0
	if p.Valid() {
		t.Fatal("accepted stale constructor")
	}
	if _, ok := p.IntegerCallee(op, op.Result); ok {
		t.Fatal("executed stale constructor")
	}
}

func TestGenericIntegerBodyProbeIsolation(t *testing.T) {
	for _, body := range []string{"spare = t(1)\n t(2)", "t(9223372036854775808)"} {
		t.Run(body, func(t *testing.T) {
			p := buildParsedSignatureTestProgram(t, "Int = type(internal.I64)\nbuild[t] = fn(x: t) t { "+body+" }")
			// An applicable open literal requirement already owns a provider
			// before the failed executable probe. No other rows may escape.
			providers := 0
			if body == "spare = t(1)\n t(2)" {
				providers = 1
			}
			if !p.Valid() || len(p.Functions) != 1+providers || providers == 1 && p.Functions[1].Storage != StorageI64 || len(p.Functions[0].Requirements) == 0 || p.Functions[0].StraightLine != nil || len(p.Calls) != 0 || len(p.Declarations) != 2+providers {
				t.Fatal(p.Dump())
			}
		})
	}
}

func TestGenericIntegerBodyBinderScope(t *testing.T) {
	p := buildParsedSignatureTestProgram(t, `Int = type(internal.I64)
t = fn(x: Int) Int { x }
build[t] = fn(x: t) t { t(0) }
ordinary = fn(x: Int) Int { t(x) }`)
	if !p.Valid() || len(p.Calls) != 2 || p.Functions[1].StraightLine == nil || p.Functions[2].StraightLine == nil || p.Functions[2].StraightLine.Operations[0].Plan.Function != p.Functions[0].ID {
		t.Fatal(p.Dump())
	}
}

func TestGenericIntegerBodyLimits(t *testing.T) {
	p := buildParsedSignatureTestProgram(t, `Int = type(internal.I64)
Other = type(internal.I64)
make_zero[a] = fn(x: a) a { a(0) }
use = fn(x: Other) Other { make_zero(x) }
incomplete[b] = fn(x: b) b {
 spare = x
 b(1)
}
provide = fn() Other { Other(1) }`)
	if !p.Valid() || len(p.Functions) < 3 || p.Functions[0].StraightLine == nil || p.Functions[1].StraightLine != nil && p.Functions[1].StraightLine.Result != 0 || p.Functions[2].StraightLine != nil {
		t.Fatal(p.Dump())
	}
}
