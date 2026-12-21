package ir

import "testing"

func TestConcreteCallValueRestProducer(t *testing.T) {
	for _, body := range []string{"take(makeword(x))", "a = makeword(x)\n take(a)", "makeword(x).take()", "a = makeword(x)\n a.take()"} {
		t.Run(body, func(t *testing.T) {
			src := `Int = type(internal.I64)
makeword = fn(x: Int, args: ...Int) Int { x }
take = fn(x: Int) Int { x }
run = fn(x: Int) Int { ` + body + ` }`
			p, d := buildSelectiveFunctions(t, "lib", "", src)
			run, _ := functionByName(p, "run")
			if !p.Valid() || len(d.Diagnostics) != 0 || len(p.Calls) != 2 {
				t.Fatalf("calls=%d diagnostics=%v", len(p.Calls), d.Formatted)
			}
			if b := run.StraightLine; b != nil && (!b.Unsupported.Valid() || len(b.Operations) != 0) {
				t.Fatalf("published unsupported schedule: %+v", b)
			}
			for i, name := range []string{"makeword", "take"} {
				c := p.Calls[i]
				fn, ok := functionByName(p, name)
				ids := p.FindCallCandidates(c)
				if !ok || c.Name != name || len(ids) != 1 || ids[0] != fn.ID {
					t.Fatalf("%s candidates=%v", c.Name, ids)
				}
			}
		})
	}
}
