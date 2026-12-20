package main

import (
	"fmt"
	"strings"
	"testing"

	"github.com/rowland/tuppence/tup/ast"
	"github.com/rowland/tuppence/tup/compiler"
)

func TestFoldProvenance(t *testing.T) {
	p, m := loadCheckedMain(t, "main = fx() _ { debug(6 * 7) }")
	if _, err := compiler.LowerPrimaryMain(p, m); err != nil {
		t.Fatal(err)
	}
	call := m.TopLevelItems[0].(*ast.FunctionDeclaration).Body.Body.Expression.(*ast.FunctionCall)
	product := call.Arguments.Args.Args[0].Expr.(*ast.MulDivExpression)
	product.Left, product.Right = product.Right, product.Left
	if _, err := compiler.LowerPrimaryMain(p, m); err == nil {
		t.Fatal("accepted swapped operands with same folded value")
	}
}

func TestFoldIntegerProduct(t *testing.T) {
	executableFixture(t, "main = fx() _ { debug(6 * 7) }\n", "").build(t, "42\n")
}

func TestFoldExactSigns(t *testing.T) {
	newBodyApp(t, `debug(+(0x10000000000000000 * 3 - 55340232221128654848) + 42)
debug(-((1 + 2) * 4))
debug(-(-42))`).build(t, "42\n-12\n42\n")
}

func TestFoldDivision(t *testing.T) {
	newBodyApp(t, `debug(7 / 3)
debug(7 % 3)
debug(-7 / 3)
debug(-7 % 3)
debug(7 / -3)
debug(7 % -3)
debug(-7 / -3)
debug(-7 % -3)`).build(t, "2\n1\n-2\n-1\n-2\n1\n2\n-1\n")
}

func TestFoldTemplateOperands(t *testing.T) {
	newBodyApp(t, `x = 6
y = x * 7
debug(y)
debug(x * 7)`).build(t, "42\n42\n")
}

func TestFoldTemplate(t *testing.T) {
	newBodyApp(t, `x = -(6 * 7)
debug(x)
debug(x)`).build(t, "-42\n-42\n")
}

func TestFoldTemplateChain(t *testing.T) {
	newBodyApp(t, `x = -0x6
y = x * x
z = (y + x) * (y - x)
debug(z / (x + x))
debug(z % y)
debug(-x)`).build(t, "-105\n0\n6\n")
	newBodyApp(t, "x = 6\ny = x * 7\ndebug(1)").check(t, `unused local binding "y"`, "-t")
	for _, body := range []string{"x = 0\ndebug(7 / x)", "x = 7\nz = x - x\ny = x % z\ndebug(y)"} {
		newBodyApp(t, body).check(t, "error[INTEGER_DIVISION_BY_ZERO]", "-t")
	}
}

func TestFoldRejectsNonTemplates(t *testing.T) {
	// A checked constructor result is typed. The minimal prolog has no
	// mul overload, so it must reach ordinary lookup rather than fold.
	newBodyApp(t, "x = Int(6)\ndebug(x * 7)").check(t, `error[BODY_CALL_UNRESOLVED]: no applicable overload of "mul"`, "-t")
	for _, rhs := range []string{"mut 6", "debug(6)", "6.5"} {
		newBodyApp(t, "x = "+rhs+"\ndebug(x * 7)").check(t, "error[PARSED_CALL_ARGS_UNSUPPORTED]", "-t")
	}
}

func TestFoldTemplateLimit(t *testing.T) {
	body := "x0 = 2\n"
	for i := 1; i <= 18; i++ {
		body += fmt.Sprintf("x%d = x%d * x%d\n", i, i-1, i-1)
	}
	newBodyApp(t, body+"debug(x18)").check(t, "error[INTEGER_FOLD_LIMIT]", "-t")
}

func TestFoldZeroAcrossUnsupportedArgument(t *testing.T) {
	for _, args := range []string{"1 ?/ 2, 1 / 0", "1 / 0, 1 ?/ 2", "1 ?/ 2, b: 1 % 0", "b: 1 % 0, a: 1 ?/ 2"} {
		t.Run(args, func(t *testing.T) {
			a := executableFixture(t, `take = fn(a: any, b: any) Int { 1 }
run[a] = fn(x: a) a {
 take(`+args+`)
 x
}`, "")
			var stderr strings.Builder
			code := run([]string{"-t", "-prolog", a.core, a.app}, &stderr)
			if code != 1 || strings.Count(stderr.String(), "error[") != 1 || !strings.Contains(stderr.String(), "error[INTEGER_DIVISION_BY_ZERO]") {
				t.Fatalf("want only a zero divisor error, got exit %d: %s", code, stderr.String())
			}
		})
	}
}

func TestFoldBreakoutZero(t *testing.T) {
	for _, rhs := range []string{
		"7 / 0, 6 * 7", "6 * 7, 7 / 0", "7 % 0, 6 * 7", "6 * 7, 7 % 0",
		"7 / z, 6 * 7", "6 * 7, 7 / z", "7 % z, 6 * 7", "6 * 7, 7 % z",
		"1 ?/ 2, 7 % z", "7 / 0, 1 ?/ 2",
	} {
		t.Run(rhs, func(t *testing.T) {
			a := executableFixture(t, `take = fn(a: Int, b: Int) Int { a }
run = fn() Int {
 z = 0
 x, y = (`+rhs+`)
 take(x, y)
}`, "")
			var stderr strings.Builder
			code := run([]string{"-t", "-prolog", a.core, a.app}, &stderr)
			if code != 1 || strings.Count(stderr.String(), "error[") != 1 || !strings.Contains(stderr.String(), "error[INTEGER_DIVISION_BY_ZERO]") {
				t.Fatalf("want only a zero divisor error, got exit %d: %s", code, stderr.String())
			}
		})
	}
}

func TestFoldZeroDivisor(t *testing.T) {
	for _, body := range []string{"debug(7 / (2 - 2))", "x = 1 + 7 % 0\ndebug(x)"} {
		newBodyApp(t, body).check(t, "error[INTEGER_DIVISION_BY_ZERO]", "-t")
	}
}
