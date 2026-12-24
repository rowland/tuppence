package ir

import "testing"

func TestFallbackArgumentDependency(t *testing.T) {
	for _, keep := range []string{"keep = fn(x:(Word | Problem),w:Word) Word { w }", "keep[t] = fn(x:t,w:Word) Word { w }"} {
		for _, left := range []string{"e", "w"} {
			for _, rev := range []bool{false, true} {
				for _, body := range []string{"a = first(e)\n " + left + " || keep(a,w)", "a = first(e)\n b = a\n " + left + " || keep(b,w)", "a = first(e)\n b = keep(a,w)\n " + left + " || b"} {
					defs := `base = fn(e:Problem) !Word { e }
first = fn(e:Problem) !Word { base(e) }
`
					uses := `fetch = fn(w:Word,e:Problem) !Word { ` + body + ` }
run = fx(w:Word,e:Problem) { Box(fetch(w,e)) }
`
					src := defs + uses
					if rev {
						src = uses + defs
					}
					p, d := buildSelectiveFunctions(t, "lib", "", exitBase+keep+"\n"+src)
					f, _ := functionByName(p, "fetch")
					u, _ := p.findType(f.Result)
					if !p.Valid() || len(d.Diagnostics) != 0 || len(p.Calls) != 5 || len(u.Elements) != 1 || u.Elements[0] != f.Parameters[0].Type {
						t.Error(keep, body, rev, d.Formatted, len(p.Calls), u.Elements)
						continue
					}
					for _, q := range []IndexedProgram{p, p.Query().program} {
						for _, c := range q.Calls {
							if len(q.FindCallCandidates(c)) != 1 {
								t.Fatal(c.Name)
							}
							if c.Name == "Box" && c.Arguments[0].Type != f.Result {
								t.Fatal("wrong specialization")
							}
						}
					}
				}
			}
		}
	}
}
