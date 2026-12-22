package ir

import "testing"

func TestCallableMixedReference(t *testing.T) {
	for _, body := range []string{"take(produce(x), identity)", "a = produce(x)\n take(a, identity)", "a = produce(x)\n b = a\n take(b, identity)"} {
		src := `Word = type(internal.I64)
identity = fn(v: Word) Word {v}
produce = fn(x: Word) fn(Word) Word {identity}
take = fn(cb: fn(Word) Word, other: fn(Word) Word) Word {0}
run = fn(x: Word) Word {` + body + "}"
		p, d := buildSelectiveFunctions(t, "lib", "", src)
		if !p.Valid() || len(p.Calls) != 2 || len(d.Diagnostics) != 0 {
			t.Errorf("%s %v", body, d.Formatted)
			continue
		}
		c := p.Calls[1]
		if c.Arguments[0].Callback != nil || c.Arguments[1].Callback == nil || len(p.FindCallCandidates(c)) != 1 {
			t.Fatal("mixed callback provenance")
		}
	}
}

func TestCallableReturnBoundary(t *testing.T) {
	const lib = `Word: type(internal.I64)
identity = fn(x:Word) Word {x}
produce: fn(x: Word) fn(Word) Word {identity}`
	for _, sig := range []string{"fn(Word) Word", "fn(Other) Word", "fn(Word) Other", "fx(Word) Word", "fn(value: Word) Word"} {
		for _, body := range []string{"produce(x)", "a = produce(x)\n a", "a = produce(x)\n b = a\n b"} {
			src := `(Word) = import("lib")
(produce) = import("lib")
Other = type(internal.I64)
run = fn(x: Word) ` + sig + " {" + body + "}"
			p, d := buildSelectiveFunctions(t, "lib", lib, src)
			want := sig == "fn(Word) Word"
			if !p.Valid() || len(p.Calls) != 1 || want && len(d.Diagnostics) != 0 || !want && (len(d.Diagnostics) != 1 || d.Diagnostics[0].Code != "BODY_RESULT_MISMATCH") {
				t.Errorf("%s %s %v", sig, body, d.Formatted)
			}
		}
	}
}

func TestCallableBoundary(t *testing.T) {
	for _, producer := range []string{"produce = fn(x: Word) fn(Word) Word { identity }", "produce[t] = fn(x: t) fn(t) t { identity }"} {
		for _, sig := range []string{"fn(Word) Word", "fn(Other) Word", "fn(Word) Other", "fx(Word) Word", "fn(value: Word) Word"} {
			for _, body := range []string{"take(produce(x))", "a = produce(x)\n take(a)", "a = produce(x)\n b = a\n take(b)"} {
				src := `Word = type(internal.I64)
Other = type(internal.I64)
identity[t] = fn(v: t) t { v }
` + producer + "\ntake = fn(cb: " + sig + ") Word {0}\nrun = fn(x: Word) Word {" + body + "}"
				p, d := buildSelectiveFunctions(t, "lib", "", src)
				want := sig == "fn(Word) Word"
				if !p.Valid() || len(p.Calls) != 2 {
					t.Errorf("%s %s %s valid=%v calls=%d %v", producer, sig, body, p.Valid(), len(p.Calls), d.Formatted)
					continue
				}
				take, _ := functionByName(p, "take")
				c := p.Calls[1]
				for _, v := range []IndexedProgram{p, p.Query().program} {
					ids := v.FindCallCandidates(c)
					plan, ok := v.ResolveCallPlan(c, take.ID)
					id, _ := v.resolvedCallResult(p.Calls[0], true)
					if len(c.Arguments) != 1 || c.Arguments[0].Type != id || !id.Valid() || c.Arguments[0].Callback != nil || ok != want || want && (len(ids) != 1 || ids[0] != take.ID || len(plan.Arguments) != 1 || len(d.Diagnostics) != 0) || !want && (len(ids) != 0 || len(plan.Arguments) != 0 || len(d.Diagnostics) != 1 || d.Diagnostics[0].Code != "BODY_CALL_UNRESOLVED") {
						t.Errorf("%s %s %s id=%d args=%v selection=%v plan=%v %v", producer, sig, body, id, c.Arguments, ids, ok, d.Formatted)
						break
					}
				}
			}
		}
	}
}
