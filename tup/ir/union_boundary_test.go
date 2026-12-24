package ir

import (
	"strings"
	"testing"
)

func TestUnionCoverage(t *testing.T) {
	for _, tc := range []struct {
		src, dst string
		accept   bool
	}{
		{"t", "?Word", true}, {"?t", "(Nil | Word)", true}, {"?t", "(Other | Nil | Word)", true}, {"(t | Other)", "(Nil | Other | Word)", true}, {"(t | Other)", "?Word", false}, {"!t", "?Word", true}, {"?t", "(Other | Word)", false}, {"!t", "(Word | Other)", true}, {"!t", "?Other", false},
	} {
		t.Run(tc.src+"-"+tc.dst, func(t *testing.T) {
			for _, body := range []string{"take(produce(x))", "a = produce(x)\n b = a\n take(b)"} {
				src := `Word = type(internal.I64)
Other = type(internal.I64)
Nil = type()
produce[t] = fn(x: t) ` + tc.src + ` {x}
take = fn(y: ` + tc.dst + `) Word {0}
run = fn(x: Word) Word {` + body + `}`
				p, d := buildSelectiveFunctions(t, "lib", "", src)
				if !p.Valid() || len(p.Calls) != 2 {
					t.Fatal(d.Formatted)
				}
				f, _ := functionByName(p, "take")
				c := p.Calls[1]
				for _, v := range []IndexedProgram{p, p.Query().program} {
					plan, ok := v.ResolveCallPlan(c, f.ID)
					ids := v.FindCallCandidates(c)
					if tc.accept {
						if !ok || len(ids) != 1 || ids[0] != f.ID || len(plan.Arguments) != 1 || plan.Arguments[0].Source.Type != c.Arguments[0].Type || len(d.Diagnostics) != 0 {
							t.Fatal("rejected", ids, d.Formatted)
						}
						arg := plan.Arguments[0]
						if tc.dst == "(Nil | Word)" {
							if arg.Adaptation != AdaptExact {
								t.Fatal(arg)
							}
						} else if arg.Adaptation != AdaptUnion || arg.ResolvedType != f.Parameters[0].Type {
							t.Fatal(arg)
						}
					} else if ok || len(ids) != 0 || len(plan.Arguments) != 0 || len(d.Diagnostics) != 1 || d.Diagnostics[0].Code != "BODY_CALL_UNRESOLVED" {
						t.Fatal("unexpected acceptance", ids, d.Formatted)
					}
				}
			}
		})
	}
}
func TestUnionReturnCoverage(t *testing.T) {
	for _, tc := range []struct {
		src, dst string
		ok       bool
	}{{"?t", "(Nil | Other | Word)", true}, {"?t", "(Other | Word)", false}, {"!t", "Word | Other | error", true}, {"!t", "?Word", true}, {"!t", "?Other", false}, {"t", "?Word", true}, {"t", "?Other", false}, {"(t | Other)", "?Word", false}} {
		for _, body := range []string{"makeit(x)", "return makeit(x)", "a = makeit(x)\n b = a\n b"} {
			src := `Word = type(internal.I64)
Other = type(internal.I64)
Nil = type()
makeit[t] = fn(x:t) ` + tc.src + ` {x}
run = fn(x:Word) ` + tc.dst + ` {` + body + `}`
			p, d := buildSelectiveFunctions(t, "lib", "", src)
			if !p.Valid() || len(p.Calls) != 1 || tc.ok && len(d.Diagnostics) != 0 || !tc.ok && (len(d.Diagnostics) != 1 || d.Diagnostics[0].Code != "BODY_RESULT_MISMATCH") {
				t.Errorf("%s -> %s %s: %v", tc.src, tc.dst, body, d.Formatted)
			}
		}
	}
}
func TestUnionErrorCoverage(t *testing.T) {
	const src = `Word = type(internal.I64)
Problem = error ()
Fake = type()
fail = fn(e: Problem) !Word {e}
wrong = fn(e: Fake) !Word {e}`
	p, d := buildSelectiveFunctions(t, "lib", "", src)
	if !p.Valid() || len(d.Diagnostics) != 1 || d.Diagnostics[0].Code != "BODY_RESULT_MISMATCH" || !strings.Contains(d.Formatted[0], "main.tup:5:") {
		t.Fatal(d.Formatted)
	}
}
