package compiler

import (
	"slices"
	"testing"

	"github.com/rowland/tuppence/tup/ir"
)

// Check the schedule before optimization. A trace alone cannot count pure calls.
func TestBoundCallReuse(t *testing.T) {
	for _, kind := range []string{"fn", "fx"} {
		for _, tc := range []struct {
			name, body string
			producers  int
		}{
			{"bound", "a = produce(7)\n choose(a, a)", 1},
			{"aliases", "a = produce(7)\n b = a\n c = b\n choose(a, c)", 1},
			{"distinct", "choose(produce(7), produce(7))", 2},
		} {
			t.Run(kind+"/"+tc.name, func(t *testing.T) {
				p, g := executableFixture(t, map[string]string{"app.tup": `produce = ` + kind + `(n: Int) Int { n }
choose = fn(left: Int, right: Int) Int { left }
main = fx() Int {
 ` + tc.body + `
}`})
				program, err := LowerExecutable(p, g)
				if err != nil {
					t.Fatal(err)
				}
				var calls []ir.SSAInstruction
				for _, f := range program.Functions {
					if f.ID != program.Entry {
						continue
					}
					for _, block := range f.Blocks {
						for _, op := range block.Instructions {
							if op.Op == ir.SSACall {
								calls = append(calls, op)
							}
						}
					}
				}
				if len(calls) != tc.producers+1 {
					t.Fatalf("unexpected call schedule: %v", calls)
				}
				for i, op := range calls {
					target, ok := p.Functions.Find(op.Callee)
					decl, found := p.Declarations.Find(target.Declaration)
					want := "produce"
					if i == tc.producers {
						want = "choose"
					}
					if !ok || !found || decl.Name != want || op.Result.Type != target.Result {
						t.Fatalf("expected typed %s, got %v", want, op)
					}
				}
				want := []ir.SSAValueID{calls[0].Result.ID, calls[tc.producers-1].Result.ID}
				if got := calls[tc.producers].Args; !slices.Equal(got, want) {
					t.Fatalf("consumer operands %v, want %v", got, want)
				}
			})
		}
	}
}
