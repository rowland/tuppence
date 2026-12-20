package compiler

import (
	"slices"
	"strings"
	"testing"

	"github.com/rowland/tuppence/tup/ir"
)

const chooseProgram = `choose = fn(n: Int) Int { if n < 0 { 1 } else { 2 } }
main = fx() { debug(choose(-7)) }`

func TestLowerExecutableConditionalParameter(t *testing.T) {
	t.Parallel()
	p, g := executableFixture(t, map[string]string{"app.tup": `choose = fn(a: Int, n: Int) Int { if n < -1 { a } else { -42 } }
main = fx() { debug(choose(7, -9)) }`})
	got, err := LowerExecutable(p, g)
	if err != nil {
		t.Fatal(err)
	}
	if err := ir.VerifySSA(got); err != nil {
		t.Fatal(err)
	}
	for _, f := range got.Functions {
		if len(f.Blocks) != 3 {
			continue
		}
		entry, yes, no := f.Blocks[0], f.Blocks[1], f.Blocks[2]
		if entry.Instructions[0].Integer != -1 || entry.Instructions[1].Args[0] != entry.Parameters[1].ID || len(yes.Instructions) != 0 || yes.Return.Value != entry.Parameters[0].ID || no.Instructions[0].Integer != -42 {
			t.Fatal(f)
		}
		return
	}
	t.Fatal("missing terminal branch")
}

func TestLowerExecutableConditionalReject(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct{ name, prefix, want string }{
		{"comparison", `lt? = fn(x: Int, y: Int) Bool { internal.gte?(x.0, y.0) }
`, "expected a checked I64 comparison wrapper"},
		{"truth", `@bool
Bool = type(internal.BOOL)
true? = fn(b: Bool) Bool { missing(b) }
lt? = fn(x: Int, y: Int) Bool { internal.lt?(x.0, y.0) }
`, "expected a checked Bool identity predicate"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			p, g := executableFixture(t, map[string]string{"app.tup": tc.prefix + chooseProgram})
			got, err := LowerExecutable(p, g)
			if err == nil || !strings.Contains(err.Error(), tc.want) || !strings.Contains(err.Error(), "app.tup:") || len(got.Functions) != 0 {
				t.Fatalf("got %v, %v", got, err)
			}
		})
	}
}

func TestLowerExecutableConditional(t *testing.T) {
	t.Parallel()
	p, g := executableFixture(t, map[string]string{"app.tup": `lt? = fn(x: Int, y: Int) Bool { internal.lt?(y.0, x.0) }
` + chooseProgram})
	got, err := LowerExecutable(p, g)
	if err != nil {
		t.Fatal(err)
	}
	if err := ir.VerifySSA(got); err != nil {
		t.Fatal(err)
	}
	funcs := map[ir.FunctionID][]ir.SSABlock{}
	for _, f := range got.Functions {
		funcs[f.ID] = f.Blocks
	}
	c, _ := p.Functions.Find(funcs[got.Entry][0].Instructions[1].Callee)
	cond := c.Conditional
	blocks := funcs[c.ID]
	if cond == nil || len(blocks) != 3 || got.Bool != cond.Condition.Result {
		t.Fatal(got)
	}
	entry := blocks[0]
	ops := entry.Instructions
	if len(ops) != 3 || ops[0].Op != ir.SSAConstI64 || ops[0].Integer != 0 || ops[1].Callee != cond.Condition.Plan.Function || !slices.Equal(ops[1].Args, []ir.SSAValueID{entry.Parameters[0].ID, ops[0].Result.ID}) || ops[2].Callee != cond.Truth.Predicate || !slices.Equal(ops[2].Args, []ir.SSAValueID{ops[1].Result.ID}) {
		t.Fatal(ops)
	}
	cmp := funcs[ops[1].Callee][0]
	truth := funcs[ops[2].Callee][0]
	if len(cmp.Instructions) != 1 || cmp.Instructions[0].Op != ir.SSALtI64 || !slices.Equal(cmp.Instructions[0].Args, []ir.SSAValueID{cmp.Parameters[1].ID, cmp.Parameters[0].ID}) || len(truth.Instructions) != 0 || truth.Return.Value != truth.Parameters[0].ID {
		t.Fatal(cmp, truth)
	}
	br := entry.Branch
	if br == nil || br.Condition != ops[2].Result.ID || br.Origin != cond.Origin || br.True.Target != blocks[1].ID || br.False.Target != blocks[2].ID {
		t.Fatal(br)
	}
	for i, arm := range blocks[1:] {
		if len(arm.Instructions) != 1 || arm.Instructions[0].Integer != int64(i+1) || arm.Return.Value != arm.Instructions[0].Result.ID || arm.Return.Origin != []ir.Span{cond.True.Origin, cond.False.Origin}[i] {
			t.Fatal(arm)
		}
	}
}
