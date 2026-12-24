package compiler

import (
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/rowland/tuppence/tup/cgen"
	"github.com/rowland/tuppence/tup/ir"
)

const fallbackTrace = `trace(a) || trace(b) || trace(c)`

const fallbackPredicate = `Bool: type(internal.BOOL)
lt? = fn(a: Int, b: Int) Bool { internal.lt?(a.0,b.0) }
true? = fn(x: Int) Bool { lt?(0,x) }
`

func TestIntFallbackNative(t *testing.T) {
	for _, tc := range []struct {
		name, mode, predicate, body, args, stdout string
		status                                    int
	}{
		{"first", "@bool", fallbackPredicate, fallbackTrace, "7,8,9", "7\n", 7},
		{"middle", "@bool", fallbackPredicate, fallbackTrace, "-2,8,9", "-2\n8\n", 8},
		{"last", "@bool", fallbackPredicate, fallbackTrace, "-2,0,9", "-2\n0\n9\n", 9},
		{"prefix", "@bool", fallbackPredicate, `seen = trace(a)
 seen || trace(b) || c`, "-2,0,9", "-2\n0\n", 9},
		{"reversed", "@bool", strings.Replace(fallbackPredicate, "lt?(0,x)", "lt?(x,0)", 1), fallbackTrace, "7,8,9", "7\n8\n9\n", 9},
		{"true", "@true", "", fallbackTrace, "0,8,9", "0\n", 0},
		{"false", "@false", "", fallbackTrace, "7,8,9", "7\n8\n9\n", 9},
	} {
		t.Run(tc.name, func(t *testing.T) {
			core := tc.mode + `
Int: type(internal.I64)
Nil: type()
debug: fx(value: Int) Nil { internal.print_i64_line(value.0) }
` + tc.predicate
			app := `trace = fx(x: Int) Int {
 debug(x)
 x
}
choose = fx(a: Int,b: Int,c: Int) Int {
 ` + tc.body + `
}
main = fx() Int { choose(` + tc.args + `) }`
			target := fixture(t, map[string]string{"core.tup": core, "app.tup": app})
			target.PrologPaths = []string{target.ModuleRoots.ProgramRoot + "/core"}
			p, report, err := Compile(target, Executable)
			if err != nil {
				t.Fatalf("compile: %v %v", err, report.Formatted)
			}
			// The final operand is not tested, even when every prior test fails.
			if tc.mode == "@bool" && fallbackTestCalls(p) != 2 {
				t.Fatalf("expected two unary predicate calls: %+v", p)
			}
			code, err := cgen.EmitSSA(p)
			if err != nil {
				t.Fatal(err)
			}
			if _, err := exec.LookPath("cc"); err != nil {
				t.Skip(err)
			}
			exe := filepath.Join(t.TempDir(), "app")
			cc := exec.Command("cc", "-std=c11", "-x", "c", "-", "-o", exe)
			cc.Stdin = strings.NewReader(code)
			if out, err := cc.CombinedOutput(); err != nil {
				t.Fatalf("link: %v: %s", err, out)
			}
			cmd := exec.Command(exe)
			out, err := cmd.Output()
			if cmd.ProcessState == nil || cmd.ProcessState.ExitCode() != tc.status || string(out) != tc.stdout {
				t.Fatalf("run: %v stdout %q, want status %d stdout %q", err, out, tc.status, tc.stdout)
			}
		})
	}
}

func fallbackTestCalls(p ir.SSAProgram) int {
	count := 0
	for _, fn := range p.Functions {
		for _, block := range fn.Blocks {
			for _, ins := range block.Instructions {
				if ins.Op == ir.SSACall && ins.Result.Type == p.Bool && len(ins.Args) == 1 {
					count++
				}
			}
		}
	}
	return count
}

func TestIntFallbackRejectPredicate(t *testing.T) {
	target := fixture(t, map[string]string{
		"core.tup": `@bool
Int: type(internal.I64)
Bool: type(internal.BOOL)
true? = fn(x: Int) Bool { missing(x) }`,
		"app.tup": `choose = fn(x: Int,y: Int) Int { x || y }
main = fn() Int { choose(7,9) }`,
	})
	target.PrologPaths = []string{target.ModuleRoots.ProgramRoot + "/core"}
	p, report, err := Compile(target, Executable)
	if err == nil || !strings.Contains(err.Error(), "expected a checked Int truth predicate") || !strings.Contains(err.Error(), "app.tup:") || len(p.Functions) != 0 {
		t.Fatalf("got %v %v %v", p, err, report.Formatted)
	}
}
