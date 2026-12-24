package ir

import (
	"fmt"
	"strings"
	"testing"
)

func TestAcyclicErrorResults(t *testing.T) {
	for _, depth := range []int{1, 8, 64} {
		for _, reverse := range []bool{false, true} {
			for _, outer := range []string{"makebox", "Box"} {
				for _, exit := range []string{"w", "e", "both"} {
					chain := `leaf = fn(w: Word,e: Problem,both: (Problem | Other)) !Word { ` + exit + ` }
`
					name := "leaf"
					for i := 0; i < depth; i++ {
						next := fmt.Sprintf("relay%d", i)
						line := next + ` = fn(w: Word,e: Problem,both: (Problem | Other)) !Word { return ` + name + `(w,e,both) }
`
						if reverse {
							chain = line + chain
						} else {
							chain += line
						}
						name = next
					}
					caller := `run = fx(w: Word,e: Problem,both: (Problem | Other)) { ` + outer + `(` + name + `(w,e,both)) }
`
					if reverse {
						chain = caller + chain
					} else {
						chain += caller
					}
					t.Run(fmt.Sprintf("%d/%v/%s/%s", depth, reverse, outer, exit), func(t *testing.T) {
						p, d := buildSelectiveFunctions(t, "lib", "", exitBase+chain)
						if !p.Valid() || len(d.Diagnostics) != 0 || len(p.Calls) != depth+2 {
							t.Fatal(d.Formatted, len(p.Calls))
						}
						leaf, _ := functionByName(p, "leaf")
						want := map[string]int{"w": 1, "e": 2, "both": 3}[exit]
						for _, q := range []IndexedProgram{p, p.Query().program} {
							for _, fn := range q.Functions {
								decl, _ := q.findDeclaration(fn.Declaration)
								if fn.ID == leaf.ID || strings.HasPrefix(decl.Name, "relay") {
									u, _ := q.findType(fn.Result)
									if u.Kind != TypeUnion || q.Types.HasOpenError(u) || len(u.Elements) != want || !q.exactValueType(u.ID, leaf.Result) {
										t.Fatal(decl.Name, u.Elements)
									}
								}
							}
							for _, c := range q.Calls {
								if c.Name == outer {
									id, _ := q.resolvedCallResult(c, true)
									box, _ := q.findType(id)
									if box.Application == nil || !q.exactValueType(box.Application.Arguments[0], leaf.Result) || !q.validGeneratedConstructor(box) {
										t.Fatal("wrong specialization")
									}
								}
							}
						}
					})
				}
			}
		}
	}
}
func TestResolvedErrorUses(t *testing.T) {
	for _, outer := range []string{"Box", "makebox"} {
		for _, use := range []string{"v = relay(w,e)\n a = v\n %s(a)", "%s(relay(w,e))"} {
			src := exitBase + `run = fx(w: Word,e: Problem) { ` + fmt.Sprintf(use, outer) + ` }
relay = fn(w: Word,e: Problem) !Word { leaf(e) }
leaf = fn(e: Problem) !Word { e }`
			p, d := buildSelectiveFunctions(t, "lib", "", src)
			if !p.Valid() || len(d.Diagnostics) != 0 || len(p.Calls) != 3 {
				t.Error(outer, use, d.Formatted, len(p.Calls))
				continue
			}
			relay, _ := functionByName(p, "relay")
			u, _ := p.findType(relay.Result)
			if p.Calls[0].Name != "relay" || p.Calls[1].Name != outer || p.Calls[2].Name != "leaf" {
				t.Fatal("expected relay, consumer, leaf in source body order")
			}
			if p.FalliblePayload(u) != relay.Parameters[0].Type || len(u.Elements) != 2 || u.Elements[1] != relay.Parameters[1].Type || p.Calls[1].Arguments[0].Type != u.ID {
				t.Fatal("lost error result")
			}
		}
	}
}
func TestRejectedErrorChain(t *testing.T) {
	for _, outer := range []string{"Box", "makebox"} {
		src := exitBase + `run = fx(w: Word) { ` + outer + `(relay(w))
 Box(w) }
relay = fn(w: Word) !Word { leaf(w) }
leaf = fn(w: Word) error { w }`
		p, d := buildSelectiveFunctions(t, "lib", "", src)
		if !p.Valid() || len(d.Diagnostics) != 1 || d.Diagnostics[0].Code != "BODY_RESULT_MISMATCH" || len(p.Calls) != 3 {
			t.Fatal(d.Formatted, len(p.Calls))
		}
		r, _ := functionByName(p, "relay")
		for _, u := range p.Types {
			if u.Application != nil && u.DefaultConstructor.Valid() && u.Application.Arguments[0] != r.Parameters[0].Type {
				t.Fatal("published rejected dependency")
			}
		}
	}
}
