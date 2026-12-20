package ir

import (
	"fmt"
	"slices"
	"strings"
)

// IntegerSwitchExpr is one checked Int expression. Exactly one of Parameter,
// Sizeof (both one-based formal indices), Literal, Operator (with Left and
// Right), or Subject (with Equal, Truth, Cases and Else) is populated.
type IntegerSwitchExpr struct {
	Origin      Span
	Parameter   int
	Sizeof      int
	Literal     *CallArgument
	Operator    FunctionID
	Left, Right *IntegerSwitchExpr
	Subject     *IntegerSwitchExpr
	Equal       FunctionID
	Truth       TruthPlan
	Cases       []IntegerSwitchCase
	Else        *IntegerSwitchExpr
}

// IntegerSwitchCase preserves source order and the exact integer key.
type IntegerSwitchCase struct{ Key, Value *IntegerSwitchExpr }

// Keep definition-site spellings as well as identities for revalidation.
type checkedIntegerSwitch struct {
	owner            FunctionID
	scope            ScopeID
	integer, boolean TypeID
	truth            TruthPlan
	root             *switchOperand
}

type switchOperand struct {
	at       Span
	op, name string
	slot     int
	target   FunctionID // operator, equality or literal constructor
	literal  *CallArgument
	inputs   []*switchOperand // binary operands, or subject, key/value pairs, fallback
}

// IntegerSwitchPlan returns a detached body for the single lexical Int
// substitution. It does not authorize a call: callers must separately check
// generic requirements and supply every argument explicitly, including formals
// with defaults. No layout or other instantiation is selected here.
func (p IndexedProgram) IntegerSwitchPlan(id FunctionID, integer TypeID) (*IntegerSwitchExpr, bool) {
	f, ok := p.Functions.Find(id)
	if !ok || f.integerSwitch == nil || integer != f.Result || len(f.GenericParameters) != 1 || f.hasRest() {
		return nil, false
	}
	bound := false
	for _, param := range f.Parameters {
		if !param.Valid() {
			return nil, false
		}
		if param.Type == integer {
			continue
		}
		t, ok := p.Types.Find(param.Type)
		if !ok || t.Kind != TypeGenericParameter || t.Declaration != f.Declaration || t.Name != f.GenericParameters[0] {
			return nil, false
		}
		bound = true
	}
	if !bound {
		return nil, false
	}
	e := p.integerSwitchBody(f)
	return e, e != nil
}

func (p IndexedProgram) integerSwitchBody(f Function) *IntegerSwitchExpr {
	b := f.integerSwitch
	d, ok := p.Declarations.Find(f.Declaration)
	if !ok || !f.Valid() || d.Scope != b.scope || b.root == nil || b.root.op != "eq?" {
		return nil
	}
	integer, iok := p.ResolveTypeName(d.Scope, "Int")
	boolean, bok := p.ResolveTypeName(d.Scope, "Bool")
	if !iok || !bok || integer != b.integer || boolean != b.boolean {
		return nil
	}
	truth, ok := p.PlanTruthTest(boolean)
	if !ok || truth != b.truth {
		return nil
	}
	c := integerSwitchChecker{&p, f, d.Scope, integer, boolean}
	if truth.Mode == TruthPredicate && c.pureCall("true?", boolean, CallArgument{Type: boolean}) != truth.Predicate {
		return nil
	}
	return c.plan(b.root, f.Origin.Primary)
}

func (c integerSwitchChecker) plan(n *switchOperand, parent Span) *IntegerSwitchExpr {
	if n == nil || !parent.contains(n.at) || n.at.Start >= n.at.End || n.at == parent {
		return nil
	}
	e := &IntegerSwitchExpr{Origin: n.at}
	if n.literal != nil {
		a := *n.literal
		if n.op != "" || n.name != "" || n.slot != 0 || len(n.inputs) != 0 || !validBodyInteger(a, n.at) || a.LiteralNegated || a.FoldedSource != "" || a.IntegerLiteral.Origin.Primary != n.at || len(a.IntegerLiteral.Origin.DerivedFrom) != 0 {
			return nil
		}
		id, _, ok := c.p.literalConstructor(c.scope, c.integer, a)
		if !ok || id != n.target {
			return nil
		}
		l := *a.IntegerLiteral
		l.Magnitude = slices.Clone(l.Magnitude)
		a.IntegerLiteral = &l
		e.Literal = &a
		return e
	}
	if n.op == "" || n.op == "sizeof" {
		if n.slot <= 0 || n.slot != namedParameterIndex(c.f.Parameters, n.name)+1 || n.target != 0 || len(n.inputs) != 0 {
			return nil
		}
		if n.op == "sizeof" {
			if n.at.End-n.at.Start < uint32(len("sizeof()")+len(n.name)) || namedParameterIndex(c.f.Parameters, "sizeof") >= 0 || c.sizeofShadowed() {
				return nil
			}
			e.Sizeof = n.slot
		} else {
			if c.f.Parameters[n.slot-1].Type != c.integer || n.at.End-n.at.Start != uint32(len(n.name)) {
				return nil
			}
			e.Parameter = n.slot
		}
		return e
	}
	result := c.integer
	switch n.op {
	case "eq?":
		if len(n.inputs) < 4 || len(n.inputs)%2 != 0 {
			return nil
		}
		result = c.boolean
	case "mul", "add", "sub":
		if len(n.inputs) != 2 {
			return nil
		}
	default:
		return nil
	}
	fn, ok := c.p.Functions.Find(n.target)
	if n.name != "" || n.slot != 0 || !ok || !n.target.Valid() || n.target != c.operation(n.op, result) || len(fn.Parameters) != 2 || fn.hasRest() || fn.Parameters[0].Type != c.integer || fn.Parameters[1].Type != c.integer {
		return nil
	}
	args := make([]*IntegerSwitchExpr, len(n.inputs))
	for i, input := range n.inputs {
		if input == nil || i > 0 && input.at.Start <= n.inputs[i-1].at.End {
			return nil
		}
		args[i] = c.plan(input, n.at)
		if args[i] == nil {
			return nil
		}
	}
	if n.op != "eq?" {
		if args[0].Origin.Start != n.at.Start || args[1].Origin.End != n.at.End {
			return nil
		}
		e.Operator, e.Left, e.Right = n.target, args[0], args[1]
		return e
	}
	if args[0].Origin.Start-n.at.Start < uint32(len("switch")) || n.at.End-args[len(args)-1].Origin.End < 2 {
		return nil
	}
	e.Subject, e.Equal, e.Truth, e.Else = args[0], n.target, c.f.integerSwitch.truth, args[len(args)-1]
	for i := 1; i < len(args)-1; i += 2 {
		if args[i].Literal == nil {
			return nil
		}
		e.Cases = append(e.Cases, IntegerSwitchCase{args[i], args[i+1]})
	}
	return e
}

func (b *checkedIntegerSwitch) dump(out *strings.Builder) {
	fmt.Fprintf(out, "  integer_switch owner=%d scope=%d int=%d bool=%d truth=%d predicate=%d\n", b.owner, b.scope, b.integer, b.boolean, b.truth.Mode, b.truth.Predicate)
	var visit func(*switchOperand)
	visit = func(n *switchOperand) {
		fmt.Fprintf(out, "    at=%v op=%q name=%q slot=%d target=%d inputs=%d", n.at, n.op, n.name, n.slot, n.target, len(n.inputs))
		if n.literal != nil {
			l := n.literal.IntegerLiteral
			fmt.Fprintf(out, " integer=%q base=%d sign=%d magnitude=%x", l.Text, l.Base, l.Sign, l.Magnitude)
		}
		out.WriteByte('\n')
		for _, child := range n.inputs {
			visit(child)
		}
	}
	visit(b.root)
}
