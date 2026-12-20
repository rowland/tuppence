package compiler

import (
	"github.com/rowland/tuppence/tup/ir"
	"testing"
)

func TestConcatBytesProvider(t *testing.T) {
	for _, body := range []string{"internal.concat(a.0, b.0)", "internal.concat(b.0, a.0)", "a"} {
		src := byteArgumentReader + `join = fn(a: String, b: String) String { ` + body + ` }
main = fx() _ { debug(probe(join(b: "B", a: "A"), 0)) }`
		p, g := executableFixture(t, map[string]string{"app.tup": src})
		prog, err := LowerExecutable(p, g)
		if body == "internal.concat(b.0, a.0)" {
			if err == nil || len(prog.Functions) != 0 {
				t.Errorf("accepted %s", body)
			}
			continue
		}
		if err != nil {
			t.Fatal(err)
		}
		// A parameter return is an ordinary call, never an intrinsic.
		want := ir.SSAConcatBytes
		if body == "a" {
			want = ir.SSACall
		}
		found := false
		for _, fn := range prog.Functions {
			if fn.ID == prog.Entry {
				ops := fn.Blocks[0].Instructions
				found = len(ops) >= 3 && string(ops[0].Bytes) == "B" && string(ops[1].Bytes) == "A" && ops[2].Op == want && ops[2].Args[0] == ops[1].Result.ID && ops[2].Args[1] == ops[0].Result.ID
			}
		}
		if !found {
			t.Fatal("lost evaluation order or formal slots")
		}
	}
}
