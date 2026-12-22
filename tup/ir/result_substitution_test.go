package ir

import (
	"strings"
	"testing"
)

func TestResultSubstitution(t *testing.T) {
	for _, tc := range []struct{ shape, body string }{
		{"[]t", "[x]"}, {"[2]t", "[x,x]"}, {"[][]t", "[[x]]"},
		{"(a: t, b: t)", "(a: x,b: x)"}, {"(t,t)", "(x,x)"},
		{"Box[[]t]", "(value: [x])"}, {"Box[(t,t)]", "(value: (x,x))"}, {"(Box[t],[]t)", "((value: x),[x])"}, {"[]Box[t]", "[(value: x)]"}, {"(x: ?t,y: t)", "(x: x,y: x)"},
	} {
		shape := tc.shape
		t.Run(shape, func(t *testing.T) {
			for _, scenario := range []string{"fresh", "consumer", "alias", "wrong", "prior-consumer", "prior-alias", "prior-wrong"} {
				t.Run(scenario, func(t *testing.T) {
					mode, prior := strings.CutPrefix(scenario, "prior-")
					target := strings.ReplaceAll(shape, "t", "Word")
					lib := `Word: type(internal.I64)
Box[a]: type(value: a)
produce[t]: fn(x: t) ` + shape + ` { ` + tc.body + ` }`
					// Force distinct module-local IDs even when the library already
					// interns a concrete result before the caller declares its own.
					if prior {
						lib += "\nother: fn(x: " + target + ") Word { 0 }"
					}
					src := `(Word,Box) = import("lib")
(produce) = import("lib")
Other = type(internal.I64)
`
					code := ""
					if mode == "fresh" {
						src += `run = fn(x: Word) Other { produce(x) }`
						code = "BODY_RESULT_MISMATCH"
						if shape[0] == '[' {
							code = "ARRAY_TYPE_MISMATCH"
						}
					} else {
						if mode == "wrong" {
							target = strings.ReplaceAll(target, "Word", "Other")
							code = "BODY_CALL_UNRESOLVED"
							if shape[0] == '[' {
								code = "ARRAY_TYPE_MISMATCH"
							}
						}
						src += `take = fn(x: ` + target + `) Word { 0 }
run = fn(x: Word) Word { `
						if mode == "alias" {
							src += "a = produce(x)\n b = a\n take(b) }"
						} else {
							src += "take(produce(x)) }"
						}
					}
					p, d := buildSelectiveFunctions(t, "lib", lib, src)
					if !p.Valid() || len(p.Calls) == 0 {
						t.Fatal(d.Formatted)
					}
					if code == "" && len(d.Diagnostics) != 0 || code != "" && (len(d.Diagnostics) != 1 || d.Diagnostics[0].Code != code) {
						t.Errorf("want %s got %v", code, d.Formatted)
					}
					c := p.Calls[0]
					if c.Name != "produce" {
						t.Fatal(c.Name)
					}
					for _, v := range []IndexedProgram{p, p.Query().program} {
						r := v.FindCallCandidatesWithResolution(c)
						id, _ := v.selectedCallResult(c, r, true)
						if len(r.GenericBindings) != 1 || r.GenericBindings[0].Deferred || !id.Valid() || !v.concreteProjectionType(id, map[TypeID]bool{}) {
							t.Fatalf("no concrete result %d", id)
						}
						if mode == "consumer" || mode == "alias" {
							if len(p.Calls) != 2 || p.Calls[1].Arguments[0].Type != id {
								t.Fatal("lost producer identity")
							}
						}
					}
				})
			}
		})
	}
}
func TestResultSubstitutionReplay(t *testing.T) {
	const src = `Word = type(internal.I64)
Other = type(internal.I64)
Box[a] = type(value: a)
produce[t] = fn(x: t) Box[[][2]t] { (value: [[x,x]]) }
run = fn(x: Word,y: Other) Word { produce(x) }`
	p, d := buildSelectiveFunctions(t, "lib", "", src)
	if !p.Valid() || len(p.Calls) != 1 || len(d.Diagnostics) != 1 || d.Diagnostics[0].Code != "BODY_RESULT_MISMATCH" {
		t.Fatal(d.Formatted)
	}
	run, _ := functionByName(p, "run")
	c := p.Calls[0]
	c.Arguments = append([]CallArgument(nil), c.Arguments...)
	c.Arguments[0].Type = run.Parameters[1].Type
	for _, v := range []IndexedProgram{p, p.Query().program} {
		r := v.FindCallCandidatesWithResolution(c)
		if len(r.GenericBindings) != 1 {
			t.Fatal("missing binding")
		}
		if id, _ := v.selectedCallResult(c, r, true); id.Valid() {
			t.Fatal("query created result")
		}
		trial := v.constructorProbe()
		trial.installCallResult(c)
		id, _ := trial.resolvedCallResult(c, true)
		box, _ := trial.findType(id)
		if box.Application == nil || len(trial.Types) != len(v.Types)+3 {
			t.Fatal("wrong staged graph")
		}
		outer, _ := trial.findType(box.Application.Arguments[0])
		inner, _ := trial.findType(outer.Element)
		if outer.Kind != TypeArray || outer.FixedLength || inner.Kind != TypeArray || !inner.FixedLength || inner.Length != 2 || inner.Element != c.Arguments[0].Type {
			t.Fatal("wrong shape or binder")
		}
		if _, ok := v.findType(id); ok {
			t.Fatal("probe leaked")
		}
		trial.installCallResult(c)
		if len(trial.Types) != len(v.Types)+3 {
			t.Fatal("duplicate result types")
		}
		r.GenericBindings[0].Deferred = true
		if id, _ := trial.selectedCallResult(c, r, true); id.Valid() {
			t.Fatal("deferred binder reused concrete result")
		}
	}
}
