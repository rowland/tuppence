package compiler

import (
	"slices"
	"strings"
	"testing"

	"github.com/rowland/tuppence/tup/ir"
)

func TestInequalitySSA(t *testing.T) {
	t.Parallel()
	fixture := func(op string) (ir.IndexedProgram, *Graph) {
		return executableFixture(t, map[string]string{"app.tup": `choose = fn(a: Int, b: Int) Int {if a ` + op + ` b {1}else{0}}
main = fx() {debug(choose(1,2))}`})
	}
	p, g := fixture("!=")
	prog, err := LowerExecutable(p, g)
	if err != nil {
		t.Fatal(err)
	}
	for _, f := range prog.Functions {
		fn, _ := p.Functions.Find(f.ID)
		c := fn.Conditional
		if c == nil {
			continue
		}
		b := f.Blocks[0]
		ops := b.Instructions
		if len(ops) != 3 || ops[0].Callee != c.Condition.Plan.Function || ops[1].Op != ir.SSANotBool ||
			!slices.Equal(ops[1].Args, []ir.SSAValueID{ops[0].Result.ID}) || ops[2].Callee != c.Truth.Predicate ||
			!slices.Equal(ops[2].Args, []ir.SSAValueID{ops[1].Result.ID}) || b.Branch.Condition != ops[2].Result.ID {
			t.Fatal(ops)
		}
		// Same lexical call, span and plan, but different source polarity.
		other, _ := fixture("==")
		ordinary, _ := other.Functions.Find(f.ID)
		c.Condition = ordinary.Conditional.Condition
		if !p.Valid() {
			t.Fatal("expected structurally valid equality")
		}
		if got, err := LowerExecutable(p, g); err == nil || len(got.Functions) != 0 {
			t.Fatal("accepted stale equality")
		}
		return
	}
	t.Fatal("missing conditional")
}

func TestParameterComparisonSSA(t *testing.T) {
	t.Parallel()
	const src = `choose = fn(a: Int, b: Int) Int {if b<a||a==a{return a};b}
main = fx() {debug(choose(1,2))}`
	p, g := executableFixture(t, map[string]string{"app.tup": src})
	prog, err := LowerExecutable(p, g)
	if err != nil {
		t.Fatal(err)
	}
	for _, f := range prog.Functions {
		fn, _ := p.Functions.Find(f.ID)
		c := fn.Conditional
		if c == nil {
			continue
		}
		entry := f.Blocks[0]
		if len(f.Blocks) != 4 || entry.Branch.False.Target != f.Blocks[1].ID || entry.Branch.True.Target != f.Blocks[2].ID {
			t.Fatal("missing short circuit")
		}
		a, b := entry.Parameters[0].ID, entry.Parameters[1].ID
		for i, want := range [][]ir.SSAValueID{{b, a}, {a, a}} {
			ins := f.Blocks[i].Instructions
			if len(ins) != 2 || !slices.Equal(ins[0].Args, want) || ins[1].Callee != c.Truth.Predicate {
				t.Fatal(ins)
			}
		}
		c.Right.Uses[1].Name, c.Right.Uses[1].Parameter = "b", 2
		if p.Valid() {
			t.Fatal("accepted a retargeted short-circuit operand")
		}
		// Replace the conditional together with its independent read evidence.
		// The substitution is internally consistent but disagrees with g.
		other, _ := executableFixture(t, map[string]string{"app.tup": strings.Replace(src, "a==a", "a==b", 1)})
		replacement, ok := other.Functions.Find(f.ID)
		if !ok || replacement.Conditional == nil {
			t.Fatal("missing replacement conditional")
		}
		*c = *replacement.Conditional
		if !p.Valid() {
			t.Fatal("expected structurally valid substitution")
		}
		if got, err := LowerExecutable(p, g); err == nil || len(got.Functions) != 0 {
			t.Fatal("lowered stale parameter reference")
		}
		return
	}
	t.Fatal("missing checked comparison")
}

func TestShortCircuitSSA(t *testing.T) {
	t.Parallel()
	for _, op := range []string{"||", "&&"} {
		t.Run(op, func(t *testing.T) {
			p, g := executableFixture(t, map[string]string{"app.tup": `choose = fn(a: Int, b: Int) Int { if a < 2 ` + op + ` b == -1 { a } else { b } }
main = fx() { debug(choose(1, -1)) }`})
			prog, err := LowerExecutable(p, g)
			if err != nil {
				t.Fatal(err)
			}
			if err := ir.VerifySSA(prog); err != nil {
				t.Fatal(err)
			}
			for _, f := range prog.Functions {
				fn, _ := p.Functions.Find(f.ID)
				c := fn.Conditional
				if c == nil {
					continue
				}
				if len(f.Blocks) != 4 {
					t.Fatalf("want separate RHS and two returns, got %d blocks", len(f.Blocks))
				}
				entry, rhs, yes, no := f.Blocks[0], f.Blocks[1], f.Blocks[2], f.Blocks[3]
				for i, b := range []ir.SSABlock{entry, rhs} {
					ins := b.Instructions
					cmp := []ir.BodyOperation{c.Condition, *c.Right}[i]
					if len(ins) != 3 || ins[0].Op != ir.SSAConstI64 || ins[0].Integer != []int64{2, -1}[i] ||
						ins[1].Callee != cmp.Plan.Function || !slices.Equal(ins[1].Args, []ir.SSAValueID{entry.Parameters[i].ID, ins[0].Result.ID}) ||
						ins[2].Callee != c.Truth.Predicate || !slices.Equal(ins[2].Args, []ir.SSAValueID{ins[1].Result.ID}) ||
						b.Branch == nil || b.Branch.Condition != ins[2].Result.ID {
						t.Fatal(b)
					}
				}
				y, n := yes.ID, rhs.ID
				if op == "&&" {
					y, n = rhs.ID, no.ID
				}
				if entry.Branch.True.Target != y || entry.Branch.False.Target != n ||
					rhs.Branch.True.Target != yes.ID || rhs.Branch.False.Target != no.ID ||
					len(yes.Instructions)+len(no.Instructions) != 0 || yes.Return.Value != entry.Parameters[0].ID || no.Return.Value != entry.Parameters[1].ID {
					t.Fatal(f)
				}
				return
			}
			t.Fatal("missing conditional")
		})
	}
}
