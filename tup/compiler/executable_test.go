package compiler

import (
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/rowland/tuppence/tup/ast"
	"github.com/rowland/tuppence/tup/ir"
	"github.com/rowland/tuppence/tup/source"
)

func executableFixture(t *testing.T, files map[string]string) (ir.IndexedProgram, *Graph) {
	t.Helper()
	target := fixture(t, files)
	target.PrologPaths = []string{DefaultProlog}
	target.PrologExclusions = []string{DefaultProlog}
	g, err := Load(target)
	if err != nil {
		t.Fatal(err)
	}
	p, report, err := g.Check()
	if err != nil || !p.Valid() || len(report.Diagnostics) != 0 {
		t.Fatalf("check: %v %v", err, report.Formatted)
	}
	return p, g
}

func TestEntryReturnInfixPreservesAST(t *testing.T) {
	t.Parallel()
	p, g := executableFixture(t, map[string]string{"app.tup": `id = fn(x: Int) Int { x }
main = fx() _ { return debug(id(6) * 7) }`})
	if _, err := LowerExecutable(p, g); err != nil {
		t.Fatal(err)
	}
	main := g.Modules[g.target.PrimaryPath].TopLevelItems[1].(*ast.FunctionDeclaration)
	ret := main.Body.Body.Expression.(*ast.ReturnExpression)
	call := ret.Expression.(*ast.FunctionCall)
	if _, ok := call.Arguments.Args.Args[0].Expr.(*ast.MulDivExpression); !ok {
		t.Fatal("checking replaced the parsed multiplication")
	}
}

func TestLowerExecutableBareReturn(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		src string
		ops int
	}{
		{`main = fx() { return }`, 0},
		{"main = fx() { debug(42)\n return }", 2},
	} {
		p, g := executableFixture(t, map[string]string{"app.tup": tc.src})
		got, err := LowerExecutable(p, g)
		if err != nil {
			t.Fatal(err)
		}
		f := got.Functions[0]
		b := f.Blocks[0]
		if f.Result != 0 || b.Return.Value != 0 || len(b.Instructions) != tc.ops || got.I64.Valid() != (tc.ops != 0) {
			t.Fatal(got.Dump())
		}
		if tc.ops != 0 {
			body := entryBody(t, p)
			body.Result = len(body.Operations)
			if p.Valid() {
				t.Fatal("bare return accepted a result operation")
			}
		}
	}
}

func TestLowerExecutableComputed(t *testing.T) {
	t.Parallel()
	p, g := executableFixture(t, map[string]string{"app.tup": `lib = import("provider")
choose = fn(first: Int, second: Int) Int { first }
main = fx() _ {
 a = lib.value()
 b = choose(second: 20, first: a)
 debug(b)
 debug(a)
}`, "provider.tup": `value: fx() Int {
 debug(7)
 42
}`})
	slices.Reverse(p.Calls)
	got, err := LowerExecutable(p, g)
	if err != nil {
		t.Fatal(err)
	}
	fresh, report, err := Compile(g.target, Executable)
	if err != nil || len(report.Diagnostics) != 0 || !reflect.DeepEqual(fresh, got) {
		t.Fatalf("driver and public lowering disagree: %+v %v %v", fresh, report.Formatted, err)
	}
	if len(got.Functions) != 3 {
		t.Fatal(got)
	}
	functions := map[ir.FunctionID]ir.SSABlock{}
	for _, f := range got.Functions {
		functions[f.ID] = f.Blocks[0]
	}
	ops := functions[got.Entry].Instructions
	if len(ops) != 5 || ops[0].Op != ir.SSACall || ops[1].Integer != 20 || ops[2].Op != ir.SSACall || !slices.Equal(ops[2].Args, []ir.SSAValueID{ops[0].Result.ID, ops[1].Result.ID}) || ops[3].Args[0] != ops[2].Result.ID || ops[4].Args[0] != ops[0].Result.ID {
		t.Fatal(ops)
	}
	provider, choose := functions[ops[0].Callee], functions[ops[2].Callee]
	if len(provider.Instructions) != 3 || provider.Instructions[1].Op != ir.SSAPrintI64Line || provider.Instructions[2].Integer != 42 || provider.Return.Value != provider.Instructions[2].Result.ID || len(choose.Parameters) != 2 || choose.Return.Value != choose.Parameters[0].ID {
		t.Fatal(provider, choose)
	}

	entryBody(t, p).Operations[1].Plan.Arguments[0].Parameter = 0
	if bad, err := LowerExecutable(p, g); err == nil || len(bad.Functions) != 0 {
		t.Fatal("accepted forged formal slot")
	}
}

func TestLowerExecutableArgumentOrder(t *testing.T) {
	t.Parallel()
	const src = `left = fn(a: Int, b: Int) Int { a }
tap = fx(x: Int) Int {
 debug(x)
 x
}
main = fx() _ {
 a = left(b: 8, a: 3)
 tap(a)
 b = tap(a)
 debug(b)
}`
	p, g := executableFixture(t, map[string]string{"app.tup": src})
	got, err := LowerExecutable(p, g)
	if err != nil {
		t.Fatal(err)
	}
	var ops []ir.SSAInstruction
	for _, fn := range got.Functions {
		if fn.ID == got.Entry {
			ops = fn.Blocks[0].Instructions
		}
	}
	if len(ops) != 6 || ops[0].Integer != 8 || ops[1].Integer != 3 || !slices.Equal(ops[2].Args, []ir.SSAValueID{ops[1].Result.ID, ops[0].Result.ID}) {
		t.Fatal(ops)
	}
	if ops[3].Callee != ops[4].Callee || ops[3].Result.ID == 0 || ops[3].Result.ID == ops[4].Result.ID || ops[5].Args[0] != ops[4].Result.ID {
		t.Fatal(ops)
	}
	// The snapshot itself now checks the original named return.
	left, _ := p.Functions.Find(ops[2].Callee)
	use := &left.StraightLine.Operations[0].Uses[0]
	use.Name, use.Parameter = "b", 2
	if p.Valid() {
		t.Fatal("accepted a retargeted return in the snapshot")
	}
	if bad, err := LowerExecutable(p, g); err == nil || len(bad.Functions) != 0 {
		t.Fatal("accepted forged return")
	}
	// Replace only the helper body, including its independent read evidence.
	// This passes internal validation but disagrees with the source graph.
	other, _ := executableFixture(t, map[string]string{"app.tup": strings.Replace(src, "{ a }", "{ b }", 1)})
	replacement, ok := other.Functions.Find(left.ID)
	if !ok || replacement.StraightLine == nil {
		t.Fatal("missing replacement body")
	}
	*left.StraightLine = *replacement.StraightLine
	if !p.Valid() {
		t.Fatal("expected an internally consistent snapshot")
	}
	if bad, err := LowerExecutable(p, g); err == nil || len(bad.Functions) != 0 {
		t.Fatal("accepted a different source's return")
	}
}

func TestLowerExecutableRejectsStaleInfixStatement(t *testing.T) {
	t.Parallel()
	p, g := executableFixture(t, map[string]string{"app.tup": `mul = fx(a: Int, b: Int) Int { a }
div = fx(a: Int, b: Int) Int { b }
f = fx(x: Int, y: Int) Int {
 x * y
 x / y
 x * y
 x
}
main = fx() _ { debug(f(6, 7)) }`})
	if _, err := LowerExecutable(p, g); err != nil {
		t.Fatal(err)
	}
	fn := g.Modules[g.target.PrimaryPath].TopLevelItems[2].(*ast.FunctionDeclaration)
	op := fn.Body.Body.Statements[0].(*ast.MulDivExpression)
	op.Operator = ast.OpDiv
	op.Source.Contents[op.StartOffset+2] = '/'
	if got, err := LowerExecutable(p, g); err == nil || !reflect.DeepEqual(got, ir.SSAProgram{}) {
		t.Fatalf("accepted changed infix statement: %+v, %v", got, err)
	}
}

func TestLowerExecutableRejectsStaleMain(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name   string
		mutate func(*ast.Module, *ast.FunctionDeclaration)
	}{
		{"duplicate with negative offset", func(m *ast.Module, main *ast.FunctionDeclaration) {
			duplicate := *main
			duplicate.StartOffset = -1
			m.TopLevelItems = append(m.TopLevelItems, &duplicate)
		}},
		{"detached source without line info", func(_ *ast.Module, main *ast.FunctionDeclaration) {
			main.Source = &source.Source{Contents: main.Source.Contents, Filename: main.Source.Filename}
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			p, g := executableFixture(t, map[string]string{"app.tup": `main = fx() _ { debug(42) }`})
			m := g.Modules[g.target.PrimaryPath]
			tc.mutate(m, m.TopLevelItems[0].(*ast.FunctionDeclaration))
			if got, err := LowerExecutable(p, g); err == nil || !reflect.DeepEqual(got, ir.SSAProgram{}) {
				t.Fatalf("want error and empty SSA, got %+v, %v", got, err)
			}
		})
	}
}

func TestLowerExecutableRejectsStale(t *testing.T) {
	t.Parallel()
	p, g := executableFixture(t, map[string]string{"app.tup": `lib = import("provider")
main = fx() _ {
 a = lib.value()
 debug(a)
}`, "provider.tup": `value: fn() Int { 42 }`})
	reject := func(reason string) {
		t.Helper()
		if got, err := LowerExecutable(p, g); err == nil || got.Entry != 0 || len(got.Functions) != 0 {
			t.Errorf("accepted %s: %+v", reason, got)
		}
	}
	provider := g.Modules[g.target.ModuleRoots.ProgramRoot+"/provider"]
	lit := provider.TopLevelItems[0].(*ast.ExportFunctionDeclaration).Function.Body.Body.Expression.(*ast.IntegerLiteral)
	lit.Value = "43"
	reject("stale helper AST")
	lit.Source.Contents[lit.StartOffset+1] = '3'
	reject("replacement helper AST and source")
	lit.Value = "42"
	lit.Source.Contents[lit.StartOffset+1] = '2'
	body := entryBody(t, p)
	helper, _ := p.Functions.Find(body.Operations[0].Plan.Function)
	arg := helper.StraightLine.Operations[0].Integer
	arg.LiteralNegated = true
	reject("forged sign")
	arg.LiteralNegated = false
	body.Operations[1].Uses[0].Definition = 2
	reject("invalid definition")
}

func TestLowerExecutableRejectsUnemitted(t *testing.T) {
	t.Parallel()
	p, g := executableFixture(t, map[string]string{"app.tup": `helper = fn() _ { nil }
main = fx() _ { debug(42) }`})
	if got, err := LowerExecutable(p, g); err == nil || len(got.Functions) != 0 {
		t.Fatal(got, err)
	}
}

func TestLowerExecutableOutput(t *testing.T) {
	t.Parallel()
	p, g := executableFixture(t, map[string]string{"app.tup": `main: fx() _ {
 x = -42
 debug(x)
 debug(3)
 debug(x)
}`})
	slices.Reverse(p.Calls)
	got, err := LowerExecutable(p, g)
	if err != nil {
		t.Fatal(err)
	}
	if got.Entry != entryBody(t, p).Owner || !got.I64.Valid() || len(got.Functions) != 1 {
		t.Fatal(got)
	}
	ops := got.Functions[0].Blocks[0].Instructions
	if len(ops) != 5 || ops[0].Integer != -42 || ops[2].Integer != 3 {
		t.Fatal(ops)
	}
	for i, def := range map[int]int{1: 0, 3: 2, 4: 0} {
		if ops[i].Op != ir.SSAPrintI64Line || !slices.Equal(ops[i].Args, []ir.SSAValueID{ops[def].Result.ID}) {
			t.Fatal(ops)
		}
	}
}
