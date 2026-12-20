package compiler

import (
	"strings"
	"testing"

	"github.com/rowland/tuppence/tup/ir"
)

const digitLoopPrefix = `Digits[a] = contract(
 new = fn(0) a
 eq? = fn(a,a) Bool
 div = fn(a,Int) a
)
digits[a: Digits] = fn(x: a, base: Int, start: Int) Int {
 zero = a(0)
 `

func TestGenericLoopPrologShadow(t *testing.T) {
	const digits = digitLoopPrefix + `_, total = for n, acc = (x, 0); n != zero { (n / base, acc + 1) }
 total
}`
	type shadow struct{ name, src, provider string }
	cases := []shadow{
		{"selected value", `(add: other) = import("provider")` + "\n" + digits, `other: 7`},
		{"selected function", `(add: other) = import("provider")` + "\n" + digits, `other: fn(x: Int, y: Int) Bool { x == y }`},
	}
	for _, binding := range []string{`add = 7`, `add = "x"`, `add = 1.5`, `add = Int(7)`, `add = mut 7`, `add, other = (1,2)`, `x, ...add = (1,2,3)`, `(add: x) = (x: 1)`, `(add) = (add: 1)`} {
		cases = append(cases, shadow{"before/" + binding, binding + "\n" + digits, ""}, shadow{"after/" + binding, digits + "\n" + binding, ""})
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			target := fixture(t, map[string]string{"app.tup": tc.src, "provider.tup": tc.provider})
			target.PrologPaths = []string{DefaultProlog}
			target.PrologExclusions = []string{DefaultProlog}
			g, err := Load(target)
			if err != nil {
				t.Fatal(err)
			}
			p, d, err := g.Check()
			if err != nil || !p.Valid() || len(d.Diagnostics) != 1 || d.Diagnostics[0].Code != "GENERIC_CONTRACT_BODY_UNSUPPORTED" || d.Diagnostics[0].Message != "loop step must match initializer arity and types" {
				t.Fatal(err, d.Formatted)
			}
			if tc.provider == "" {
				found := 0
				for _, decl := range p.Declarations {
					if decl.Name != "add" || decl.Scope != ir.ScopeID(p.PrimaryModule) {
						continue
					}
					found++
					at := decl.Origin.Primary
					if decl.Kind != ir.DeclValue || decl.Exported || int(at.Start) != strings.Index(tc.src, "add") || decl.FloatLiteral != nil || decl.StringLiteral != nil || decl.EmptyConstructor != nil || decl.IntegerTuple != nil || (decl.IntegerLiteral != nil) != strings.Contains(tc.src, "add = 7") {
						t.Fatal("wrong private binding", decl)
					}
				}
				if found != 1 {
					t.Fatalf("private add bindings: %d", found)
				}
			}
			for _, f := range p.Functions {
				if decl, _ := p.Declarations.Find(f.Declaration); decl.Name == "digits" {
					t.Fatal("published failed signature")
				}
			}
		})
	}
}

func TestGenericLoopRepeatedShadow(t *testing.T) {
	const digits = digitLoopPrefix + `_, total = for n, acc = (x, 0); n != zero { (n / base, acc + 1) }
 total
}`
	for _, tc := range []struct {
		bindings string
		problem  string
		literal  bool
	}{
		{"add = mut 7\nadd = 8", "", false},
		{"add = 7\nadd = 8", "MODULE_VALUE_NAME_DUPLICATE", true},
		{"add = mut 7\nadd = mut 8", "MODULE_VALUE_NAME_DUPLICATE", false},
		{"(add: x) = (x: 1)\nadd = 8", "MODULE_VALUE_NAME_DUPLICATE", false},
		{"add = mut 7\nadd = 8\nadd: 9", "EXPORTED_VALUE_NAME_DUPLICATE", false},
		{"add = mut 7\nadd, add = (8,9)", "MODULE_VALUE_NAME_DUPLICATE", false},
		{"add = mut 7\nadd = \"bad\"", "MODULE_VALUE_TYPE_MISMATCH", false},
		{"add = mut \"bad\"\nadd = 7", "MODULE_VALUE_TYPE_MISMATCH", false},
	} {
		for _, src := range []string{tc.bindings + "\n" + digits, digits + "\n" + tc.bindings} {
			target := fixture(t, map[string]string{"app.tup": src})
			target.PrologPaths = []string{DefaultProlog}
			target.PrologExclusions = []string{DefaultProlog}
			g, err := Load(target)
			if err != nil {
				t.Fatal(err)
			}
			p, d, err := g.Check()
			if err != nil || !p.Valid() {
				t.Fatal(err, d.Formatted)
			}
			var codes []string
			for _, diag := range d.Diagnostics {
				codes = append(codes, diag.Code)
			}
			want := "GENERIC_CONTRACT_BODY_UNSUPPORTED"
			if tc.problem != "" {
				want = tc.problem + ";" + want
			}
			if strings.Join(codes, ";") != want {
				t.Errorf("%s: want %s, got %v", src, want, d.Formatted)
			}
			found := 0
			for _, decl := range p.Declarations {
				if decl.Scope != ir.ScopeID(p.PrimaryModule) {
					continue
				}
				if decl.Name == "digits" {
					t.Error("published rejected signature")
				}
				if decl.Name == "add" {
					found++
					if decl.Kind != ir.DeclValue || int(decl.Origin.Primary.Start) != strings.Index(src, "add") || (decl.IntegerLiteral != nil) != tc.literal || tc.literal && decl.IntegerLiteral.Text != "7" {
						t.Error("lost first binding", decl)
					}
				}
			}
			if found != 1 {
				t.Error("private bindings", found)
			}
		}
	}
}

func TestModuleTypeBreakoutIsNotValue(t *testing.T) {
	for _, tc := range []struct{ decl, binding, name string }{
		{"Word = Int", "(Int: X) = (x: 7)", "Int"},
		{"Word = type ()", "(Word: X) = (x: 7)", "Word"},
		{"Word = Int", "(Int) = (x: 7)", "Int"},
	} {
		for _, src := range []string{tc.decl + "\n" + tc.binding, tc.binding + "\n" + tc.decl} {
			target := fixture(t, map[string]string{"app.tup": src})
			target.PrologPaths = []string{DefaultProlog}
			target.PrologExclusions = []string{DefaultProlog}
			g, err := Load(target)
			if err != nil {
				t.Fatal(err)
			}
			p, d, err := g.Check()
			if err != nil || !p.Valid() || len(d.Diagnostics) != 1 || d.Diagnostics[0].Code != "MODULE_TYPE_BINDING_UNSUPPORTED" || int(d.Diagnostics[0].Origin.Primary.Start) != strings.Index(src, "("+tc.name)+1 {
				t.Errorf("%s: %v %v valid=%v", src, err, d.Formatted, p.Valid())
			}
			for _, decl := range p.Declarations {
				if decl.Kind == ir.DeclValue && decl.Name == tc.name {
					t.Error("published type as value", decl)
				}
			}
		}
	}
}

func TestModulePrivateFunctionCollision(t *testing.T) {
	for _, src := range []string{"v = 7\nv = fn(x: Int) Int { x }", "v = fn(x: Int) Int { x }\nv = 7"} {
		target := fixture(t, map[string]string{"app.tup": src})
		target.PrologPaths = []string{DefaultProlog}
		target.PrologExclusions = []string{DefaultProlog}
		g, err := Load(target)
		if err != nil {
			t.Fatal(err)
		}
		p, d, err := g.Check()
		if err != nil || !p.Valid() || len(d.Diagnostics) != 1 || d.Diagnostics[0].Code != "MODULE_VALUE_NAME_DUPLICATE" {
			t.Errorf("%s: %v %v valid=%v", src, err, d.Formatted, p.Valid())
		}
	}
}

func TestGenericLoopPrologOperator(t *testing.T) {

	for _, tc := range []struct {
		name, loop string
		bad        bool
	}{
		{"literal", `_, total = for n, acc = (x, 0); n != zero { (n / base, acc + 1) }`, false},
		{"reversed", `total, _ = for acc, n = (0, x); n != zero { (acc + 1, n / base) }`, false},
		{"constructor", `_, total = for n, acc = (x, Int(0)); n != zero { (n / base, acc + 1) }`, false},
		{"typed", `_, total = for n, acc = (x, start); n != zero { (n / base, acc + 1) }`, false},
		{"swapped", `_, total = for n, acc = (x, 0); n != zero { (acc + 1, n / base) }`, true},
		{"wrong type", `_, total = for n, acc = (x, 0); n != zero { (n / base, n == zero) }`, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			target := fixture(t, map[string]string{"app.tup": digitLoopPrefix + tc.loop + "\n total\n}"})
			target.PrologPaths = []string{DefaultProlog}
			target.PrologExclusions = []string{DefaultProlog}
			g, err := Load(target)
			if err != nil {
				t.Fatal(err)
			}
			p, d, err := g.Check()
			if err != nil || !p.Valid() {
				t.Fatal(err, d.Formatted)
			}
			if tc.bad {
				if len(d.Diagnostics) != 1 || d.Diagnostics[0].Code != "GENERIC_CONTRACT_BODY_UNSUPPORTED" || d.Diagnostics[0].Message != "loop step must match initializer arity and types" {
					t.Fatal(d.Formatted)
				}
				return
			}
			if len(d.Diagnostics) != 0 {
				t.Fatal(d.Formatted)
			}
			for _, f := range p.Functions {
				decl, _ := p.Declarations.Find(f.Declaration)
				if decl.Name != "digits" {
					continue
				}
				term, word := f.Parameters[0].Type, f.Parameters[1].Type
				if !f.Generic || term == word || f.Result != word {
					t.Fatal(f)
				}
				if tc.name == "constructor" {
					if len(f.OpenCalls) != 1 || f.OpenCalls[0].TypeArgument != term || f.OpenCalls[0].Result != word || !f.OpenCalls[0].Callee.Valid() {
						t.Fatal(f.OpenCalls)
					}
				}
				for _, op := range f.Requirements {
					if op.Name == "div" && len(op.Parameters) == 2 && op.Parameters[0] == term && op.Parameters[1] == word && op.Result == term {
						return
					}
				}
			}
			t.Fatal("missing binder-preserving division requirement")
		})
	}
}
