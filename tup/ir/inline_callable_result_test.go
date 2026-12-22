package ir

import "testing"

func TestInlineCallableResultExportIsolation(t *testing.T) {
	const lib = `Word: type(internal.I64)
wrap[t]: fn(x: t, f: fn(t) t) fn(t) t { f }
good: fn(x: Word) Word { x }`
	const src = `(Word) = import("lib")
(good) = import("lib")
run = fn(x: Word) Word { good(x) }`
	p, d := buildSelectiveFunctions(t, "lib", lib, src)
	good, ok := functionByName(p, "good")
	if !p.Valid() || !ok || len(d.Diagnostics) != 0 || len(p.Calls) != 1 {
		t.Fatal(d.Formatted)
	}
	if ids := p.FindCallCandidates(p.Calls[0]); len(ids) != 1 || ids[0] != good.ID {
		t.Fatalf("lost unrelated export: %v", ids)
	}
}

func TestInlineCallableResult(t *testing.T) {
	const lib = `action[t] = fx(value: t) t { value }
label[t]: fn(x: t) fx(value: t) t { action }`
	const src = `(label) = import("lib")
Word = type(internal.I64)
identity[t] = fn(v: t) t { v }
produce[t] = fn(x: t) fn(t) t { identity }
run = fn(x: Word) Word {
 a = produce(x)
 b = label(x)
 x
}`
	p, d := buildSelectiveFunctions(t, "lib", lib, src)
	if len(d.Diagnostics) != 0 || !p.Valid() || len(p.Calls) != 2 {
		t.Fatalf("%v valid=%v calls=%d", d.Formatted, p.Valid(), len(p.Calls))
	}
	foreign, _ := functionByName(p, "identity")
	for _, c := range p.Calls {
		fn, _ := functionByName(p, c.Name)
		word := c.Arguments[0].Type
		open, _ := p.findType(fn.Result)
		if open.Callable == nil || open.Callable.Result != fn.Parameters[0].Type || len(open.Callable.Parameters) != 1 || open.Callable.Parameters[0].Type != fn.Parameters[0].Type {
			t.Fatal("lost result binder")
		}
		// Leave just one open edge, then rotate a same-spelled foreign binder through both slots.
		for _, slot := range []*TypeID{&open.Callable.Result, &open.Callable.Parameters[0].Type} {
			original := *slot
			*slot = word
			if p.concreteProjectionType(fn.Result, map[TypeID]bool{}) || p.callArgumentsHaveNoGenericTypes([]CallArgument{{Type: fn.Result}}) {
				t.Fatal("open callable passed as concrete")
			}
			*slot = foreign.Parameters[0].Type
			trial := p.constructorProbe()
			trial.installCallResult(c)
			if id, _ := trial.resolvedCallResult(c, true); id.Valid() || len(trial.Types) != len(p.Types) || p.Valid() {
				t.Fatal("foreign binder accepted")
			}
			*slot = original
		}

		name, effect := "", EffectPure
		if c.Name == "label" {
			name, effect = "value", Effectful
		}
		want := &CallableSignature{Parameters: []FunctionParameter{{Name: name, Type: word}}, Result: word, Effect: effect}
		for _, v := range []IndexedProgram{p, p.Query().program} {
			id, _ := v.resolvedCallResult(c, true)
			typ, ok := v.findType(id)
			trial := v.constructorProbe()
			trial.installCallResult(c)
			if len(trial.Types) != len(v.Types) {
				t.Fatal("duplicate callable result")
			}

			if !ok || id == fn.Result || typ.Kind != TypeCallable || !sameCallback(typ.Callable, want) {
				t.Fatalf("%s: result %d signature %+v", c.Name, id, typ.Callable)
			}
		}
	}
}
