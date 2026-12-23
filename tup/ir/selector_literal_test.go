package ir

import "testing"

func TestBoundLiteralSelector(t *testing.T) {
	for _, tc := range []struct {
		typ, value string
		storage    StorageKind
	}{{"BOOL", "true", StorageBOOL}, {"F32", "1.5", StorageF32}, {"U8", "255", StorageU8}} {
		base := "Small = type(internal." + tc.typ + ")\nid[t] = fx(x:t) t {x}\nsmall = fx(x:Small) Small {x}\nrun = fx() _ {"
		for _, warm := range []string{"", "small(" + tc.value + ")\n"} {
			for _, form := range []struct{ pre, arg string }{{"", tc.value}, {"n = " + tc.value + "\n", "n"}, {"n = " + tc.value + "\na = n\n", "a"}} {
				for _, selector := range []string{"[Small]", ""} {
					src := base + warm + form.pre + "id" + selector + "(" + form.arg + ")}"
					checkSelectorLiteral(t, src, tc.storage, selector != "")
				}
			}
		}
	}
}

func checkSelectorLiteral(t *testing.T, src string, storage StorageKind, selected bool) {
	t.Helper()
	p, d := buildSelectiveFunctions(t, "lib", "", src)
	if !p.Valid() || len(d.Diagnostics) != 0 || len(p.Calls) == 0 {
		t.Fatalf("%s: %v", src, d.Formatted)
	}
	id, _ := functionByName(p, "id")
	small, _ := functionByName(p, "small")
	c := p.Calls[len(p.Calls)-1]
	for _, q := range []IndexedProgram{p, p.Query().program} {
		r := q.FindCallCandidatesWithResolution(c)
		if len(r.Functions) != 1 || r.Functions[0] != id.ID || len(r.GenericBindings) != 1 || len(r.GenericBindings[0].TypeArguments) != 1 {
			t.Fatalf("%s: %v %v", src, r.Functions, r.GenericBindings)
		}
		bound := r.GenericBindings[0]
		plan, ok := q.ResolveCallPlan(c, id.ID)
		result, _ := q.resolvedCallResult(c, true)
		if !selected {
			if !bound.Deferred || bound.TypeArguments[0] != 0 || ok || result.Valid() {
				t.Fatalf("%s: inferred %v plan=%t result=%v", src, bound, ok, result)
			}
			continue
		}
		if bound.TypeArguments[0] != small.Result || !ok || len(plan.Arguments) != 1 || result != small.Result {
			t.Errorf("%s: binding=%v plan=%t result=%v want %v", src, bound, ok, result, small.Result)
			break
		}
		a := plan.Arguments[0]
		ctor, found := q.findFunction(a.Constructor)
		if a.Source.Type.Valid() || a.Adaptation != AdaptLiteral || !found || ctor.Result != small.Result || a.Storage != storage {
			t.Fatalf("%s: %+v", src, a)
		}
	}
}

func TestBoundLiteralSelectorForwarding(t *testing.T) {
	const base = `Small = type(internal.BOOL)
id[t] = fx(x:t) t {x}
take = fx(x:Small) Small {x}
run = fx() _ {`
	const nested = "take(id[Small](true))"
	for _, body := range []string{nested, "x = id[Small](true)\ny = x\ntake(y)"} {
		p, d := buildSelectiveFunctions(t, "lib", "", base+body+"}")
		if !p.Valid() || len(d.Diagnostics) != 0 || len(p.Calls) != 2 {
			t.Errorf("%s: calls=%d %v", body, len(p.Calls), d.Formatted)
			continue
		}
		a := p.Calls[1].Arguments[0]
		if a.Type != p.Calls[0].SelectorTypes[0] || body == nested && a.FromCall != p.Calls[0].ID {
			t.Errorf("%s: lost producer: %+v", body, a)
		}
	}
}

func TestBoundLiteralSelectorRange(t *testing.T) {
	p, d := buildSelectiveFunctions(t, "lib", "", `Small = type(internal.U8)
id[t] = fx(x:t) t {x}
run = fx() _ {id[Small](256)}`)
	if !p.Valid() || len(p.Calls) != 1 || len(p.FindCallCandidates(p.Calls[0])) != 0 || len(d.Diagnostics) != 1 || d.Diagnostics[0].Code != "OVERLOAD_CALL_UNRESOLVED" {
		t.Fatalf("calls=%d diagnostics=%v", len(p.Calls), d.Formatted)
	}
}
