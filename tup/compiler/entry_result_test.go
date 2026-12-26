package compiler

import (
	"bytes"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/rowland/tuppence/tup/cgen"
)

func TestEntryTryRejectsOtherSuccess(t *testing.T) {
	for _, src := range []string{
		`Other = type ()
Oops = error ()
f = fx() !Other { Oops() }
main = fx() _ { try f() }`,
		`Other = type ()
Oops = error ()
f = fx() !Int { Oops() }
main = fx() _ { try f(); Other() }`,
	} {
		t.Run(src, func(t *testing.T) {
			p, g := executableFixture(t, map[string]string{"app.tup": src})
			ssa, err := LowerExecutable(p, g)
			if err == nil || !strings.Contains(err.Error(), "main result must be") || len(ssa.Functions) != 0 {
				t.Fatalf("expected entry result rejection, got %v", err)
			}
		})
	}
}

func TestEntryResult(t *testing.T) {
	for _, tc := range []struct {
		src    string
		status int
		stdout string
	}{
		{"g = fn() Nil { Nil() }\nmain = fn() !Nil { x = g(); x }", 0, ""},
		{"main = fn() !Nil { x = Nil(); x }", 0, ""},
		{"main = fx() !Nil { x = debug(7); x }", 0, "7\n"},
		{"main = fx() Nil { x = debug(7); x }", 0, "7\n"},
		{"main = fx() _ { x = debug(7); x }", 0, "7\n"},
		{"Oops = error ()\nf = fn() Oops { Oops() }\nmain = fn() !Int { x = f(); x }", 1, ""},
		{"Oops = error ()\nmain = fn() !Int { x = Oops(); x }", 1, ""},
		{"g = fn() Nil { Nil() }\nmain = fn() _ { x = g(); x }", 0, ""},
		{"g = fn() Nil { Nil() }\nmain = fn() Nil { x = g(); x }", 0, ""},
		{"main = fn() _ { x = Nil(); x }", 0, ""},
		{"main = fn() Nil { x = Nil(); x }", 0, ""},
		{`Oops = error ()
f = fx() !Int { Oops() }
main = fx() _ { debug(3); try f() }`, 1, "3\n"},
		{`Oops = error ()
f = fx() !Int { Oops() }
main = fx() _ { try f() }`, 1, ""},
		{`Oops = error ()
f = fx() !Int { Oops() }
main = fx() _ { try f(); 7 }`, 1, ""},
		{`Oops = error ()
f = fx() !Nil { Oops() }
main = fx() _ { try f(); debug(4); 7 }`, 1, ""},
		{`Oops = error ()
f = fx() !Nil { Oops() }
main = fx() _ { try f() }`, 1, ""},
		{`f = fx() !Int { 9 }
main = fx() _ { debug(3); try f() }`, 9, "3\n"},
		{`f = fx() !Int { 9 }
main = fx() _ { try f(); 7 }`, 7, ""},
		{`f = fx() !Nil { nil }
main = fx() _ { try f() }`, 0, ""},
		{`f = fx() !Nil { debug(3) }
main = fx() _ { try f(); debug(4); 7 }`, 7, "3\n4\n"},
		{`main = fn() !Int { 7 }`, 7, ""},
		{`Problem = error ()
fail = fx() !Int { Problem() }
main = fx() !Int { debug(5)
 try fail() }`, 1, "5\n"},
		{`pass = fx() !Int { 7 }
main = fx() !Int { debug(5)
 try pass() }`, 7, "5\n"},
		{`Problem = error ()
first = fx() !Nil { debug(5) }
fail = fx() !Int { Problem() }
main = fx() !Int { try first()
 try fail() }`, 1, "5\n"},
		{`Problem = error ()
fail = fx() !Int { Problem() }
last = fx() !Int { debug(6)
 7 }
main = fx() !Int { try fail()
 try last() }`, 1, ""},
		{`Problem = error ()
fail = fx() !Int { Problem() }
main = fx() !Int { a = fail()
 a }`, 1, ""},
		{`pass = fx() !Int { debug(5)
 7 }
main = fx() !Int { a = pass()
 a }`, 7, "5\n"},
		{`Problem = error ()
fail = fx() !Nil { Problem() }
after = fx() Int { debug(55)
 9 }
main = fx() !Int { try fail()
 after() }`, 1, ""},
		{`Problem = error ()
fail = fx() !Nil { Problem() }
main = fx() !Int { try fail()
 try fail()
 7 }`, 1, ""},
		{`Problem = error ()
fail = fx() !Nil { Problem() }
main = fx() !Nil { try fail()
 nil }`, 1, ""},
		{`main = fn() !Int { 0 }`, 0, ""},
		{`main = fn() !Nil { Nil() }`, 0, ""},
		{`main = fn() Nil { Nil() }`, 0, ""},
		{`main = fn() _ { Nil() }`, 0, ""},
		{`f = fn(x: Int) !Int { x }
main = fn() !Int { a = f(add(3,4)); a }`, 7, ""},
		{`f = fn(x: Int) !Int { x }
main = fn() !Int { a = f(7); a }`, 7, ""},
		{`Problem = error ()
f = fx() !Int { Problem() }
main = fx() _ { a = f(); a }`, 1, ""},
		{`f = fx() !Int { debug(5)
 7 }
main = fx() _ { a = f(); a }`, 7, "5\n"},
		{`Problem = error ()
f = fx() !Int { Problem() }
Status = Int | Problem
main = fx() Status { f() }`, 1, ""},
		{`main = fn() _ { nil }`, 0, ""},
		{`return_one = fn() !Int { 1 }
main = fn() !Int { try return_one()
 9 }`, 9, ""},
		{`Problem = error (Int)
trace = fx(n: Int) Int { debug(n)
 n }
main = fx() !Int { Problem(trace(77)) }`, 1, "77\n"},
		{`Problem = error ()
Other = error ()
main = fn() (Other | Nil | Problem) { Problem() }`, 1, ""},
		{`main = fn() !Int { add(8,9) }`, 17, ""},
		{`main = fn() Nil { nil }`, 0, ""},
		{`Problem = error ()
main = fn() !Nil { return Problem() }`, 1, ""},
		{`Problem = error ()
main = fn() (Int | Problem) { Problem() }`, 1, ""},
		{`Problem = error (Int)
main = fn() !Int { Problem(77) }`, 1, ""},
		{`Problem = error ()
fail = fn() !Int { Problem() }
main = fn() _ { fail() }`, 1, ""},
		{`report = fx() !Nil { debug(5) }
main = fx() !Int { try report()
 debug(6)
 23 }`, 23, "5\n6\n"},
		{`Problem = error ()
fail = fx() !Nil { Problem() }
main = fx() !Int { fail()
 8 }`, 8, ""},
		{`Problem = error ()
fail = fx() !Nil { Problem() }
main = fx() !Int { try fail()
 debug(6)
 23 }`, 1, ""},
		{`Problem = error ()
fail = fx() !Nil { Problem() }
main = fx() !Nil { try fail() }`, 1, ""},
		{`main = fn() !Nil { nil }`, 0, ""},
		{`main = fx() !Nil { debug(42) }`, 0, "42\n"},
		{`Problem = error ()
main = fn() !Int { Problem() }`, 1, ""},
		{`Problem = error ()
fail = fx() !Nil { debug(3)
 Problem() }
main = fx() !Int { try fail()
 7 }`, 1, "3\n"},
	} {
		t.Run(tc.src, func(t *testing.T) {
			t.Parallel()
			p, g := executableFixture(t, map[string]string{"app.tup": tc.src})
			ssa, err := LowerExecutable(p, g)
			if err != nil {
				t.Fatal(err)
			}
			if strings.Contains(tc.src, "main = fx() _") && strings.Contains(tc.src, "try ") {
				fn, ok := p.Functions.Find(ssa.Entry)
				if !ok || !fn.ResultPending || fn.Result.Valid() {
					t.Fatal("lowering must leave the inferred entry signature pending")
				}
			}
			code, err := cgen.EmitSSA(ssa)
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
			var stderr bytes.Buffer
			cmd.Stderr = &stderr
			out, err := cmd.Output()
			if cmd.ProcessState == nil || cmd.ProcessState.ExitCode() != tc.status || string(out) != tc.stdout || stderr.Len() != 0 {
				t.Fatalf("run %v %v stdout %q stderr %q", cmd.ProcessState, err, out, stderr.String())
			}
		})
	}
}
