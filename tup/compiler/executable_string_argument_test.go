package compiler

import (
	"strings"
	"testing"

	"github.com/rowland/tuppence/tup/ir"
)

const byteArgumentReader = `probe = fn(data: String, n: Int) Int {
    item = data[n] || { return -9 }
    int(item)
}
`

func TestConcatBytesLocalEvidence(t *testing.T) {
	p, g := executableFixture(t, map[string]string{"app.tup": byteArgumentReader + `main = fx() _ {
 a = "A\0"
 b = "é"
 debug(probe(add(a,b),0))
 debug(probe(a+b,1))
 debug(probe(a.add(b),2))
}`})
	program, err := LowerExecutable(p, g)
	if err != nil {
		t.Fatal(err)
	}
	var ids []ir.SSAValueID
	joins := 0
	for _, fn := range program.Functions {
		if fn.ID == program.Entry {
			for _, ins := range fn.Blocks[0].Instructions {
				switch ins.Op {
				case ir.SSAConstBytes:
					ids = append(ids, ins.Result.ID)
				case ir.SSAConcatBytes:
					if len(ids) != 2 || len(ins.Args) != 2 || ins.Args[0] != ids[0] || ins.Args[1] != ids[1] {
						t.Fatal(program.Dump())
					}
					joins++
				}
			}
		}
	}
	if joins != 3 || len(ids) != 2 {
		t.Fatal(program.Dump())
	}
	ops := entryBody(t, p).Operations
	ops[0].StringLiteral.Value = "B\x00"
	if p.Valid() {
		t.Fatal("accepted changed literal bytes")
	}
	ops[0].StringLiteral.Value = "A\x00"
	if !p.Valid() {
		t.Fatal("not restored")
	}
	var receiver *ir.BodyOperation
	for i := range ops {
		if call, ok := p.Calls.Find(ops[i].Call); ok && call.Receiver == "a" {
			receiver = &ops[i]
		}
	}
	if receiver == nil || receiver.Uses[0].Definition != 1 {
		t.Fatal("missing first local receiver")
	}
	receiver.Uses[0].Definition = 2
	receiver.Uses[0].Name = "b"
	if p.Valid() {
		t.Fatal("accepted retargeted receiver")
	}
}

func TestStringIndexCallEvidence(t *testing.T) {
	p, g := executableFixture(t, map[string]string{"app.tup": byteArgumentReader + `main = fx() _ { debug(probe(n: 1, data: "X\0")) }`})
	program, err := LowerExecutable(p, g)
	if err != nil {
		t.Fatal(err)
	}
	main, _ := p.Functions.Find(program.Entry)
	op := main.StraightLine.Operations[0]
	for _, fn := range program.Functions {
		if fn.ID == program.Entry {
			ins := fn.Blocks[0].Instructions
			if len(ins) != 4 || ins[0].Op != ir.SSAConstI64 || ins[1].Op != ir.SSAConstBytes ||
				string(ins[1].Bytes) != "X\x00" || ins[1].Origin != op.Uses[1].Origin ||
				ins[2].Op != ir.SSACall || ins[2].Callee != op.Plan.Function ||
				ins[2].Args[0] != ins[1].Result.ID || ins[2].Args[1] != ins[0].Result.ID {
				t.Fatal(program.Dump())
			}
		}
	}
	// A consistent same-length substitution in both tables still differs from the source.
	call, _ := p.Calls.Find(op.Call)
	for _, s := range []*ir.StringLiteralTemplate{call.Arguments[1].StringLiteral, op.Plan.Arguments[1].Source.StringLiteral} {
		s.Text = `"Y\0"`
		s.Value = "Y\x00"
	}
	if !p.Valid() {
		t.Fatal("expected internally consistent evidence")
	}
	if _, err := LowerExecutable(p, g); err == nil || !strings.Contains(err.Error(), "source graph") {
		t.Fatalf("stale argument: %v", err)
	}
}

const updateLoopSource = `build = fn(n: Int) String {
    text = "AB"
    _, result = for j, out = (0, array(Byte, 1)); j < n {
        pos = j + 0
        b = text[pos] || { return "!" }
        (j + 1, out << b)
    }
    String(result)
}
main = fx() _ { debug(probe(build(2), 0)) }`

func TestByteUpdateRejectStaleProvider(t *testing.T) {
	for _, op := range []string{"append", "prepend"} {
		t.Run(op, func(t *testing.T) {
			src := `insert[a] = fn(xs: []a, x: a) []a { internal.` + op + `(xs, x) }
` + byteArgumentReader + strings.Replace(updateLoopSource, "out << b", "insert(out, b)", 1)
			p, g := executableFixture(t, map[string]string{"app.tup": src})
			if _, err := LowerExecutable(p, g); err != nil {
				t.Fatal(err)
			}
			for i, body := range p.Intrinsics {
				fn, _ := p.Functions.Find(body.Owner)
				decl, _ := p.Declarations.Find(fn.Declaration)
				if decl.Name != "insert" || body.Signature.Name != op {
					continue
				}
				replacement := "append"
				if op == replacement {
					replacement = "prepend"
				}
				p.Intrinsics[i].Signature.Name = replacement
				if !p.Valid() {
					t.Fatal("expected internally valid substitution")
				}
				if program, err := LowerExecutable(p, g); err == nil || len(program.Functions) != 0 {
					t.Fatalf("accepted stale %s: %v", op, err)
				}
				return
			}
			t.Fatal("missing insert implementation")
		})
	}
}

func TestStringLoopRejectProviders(t *testing.T) {
	const body = updateLoopSource
	for stub, want := range map[string]string{
		`shl = fn(xs: []Byte, b: Byte) []Byte { xs }`:      "expected a byte array update provider",
		`index = fn(xs: String, i: Int) !Byte { Byte(0) }`: "expected a byte indexing intrinsic provider",
	} {
		p, g := executableFixture(t, map[string]string{"app.tup": stub + "\n" + byteArgumentReader + body})
		if _, err := LowerExecutable(p, g); err == nil || !strings.Contains(err.Error(), "CGEN_UNSUPPORTED: "+want) {
			t.Errorf("%s: %v", stub, err)
		}
	}
}

func TestStringSignatureOtherWrapper(t *testing.T) {
	// The caller has already emitted Other as its lexical String. It is
	// still not String in the imported helper's declaration scope.
	const lib = `Other: type([]Byte)
skip: fn(text: Other) Int { 3 }`
	const src = `lib = import("lib")
(String: Other) = import("lib")
prime = fn(text: String) Int { 1 }
main = fx() _ {
    debug(prime("x"))
    debug(lib.skip("y"))
}`
	p, g := executableFixture(t, map[string]string{"app.tup": src, "lib.tup": lib})
	prog, err := LowerExecutable(p, g)
	if err == nil || !strings.Contains(err.Error(), "unsupported helper signature") || len(prog.Functions) != 0 || prog.Bytes.Valid() {
		t.Fatalf("%v: %s", err, prog.Dump())
	}
}

func TestStringIndexForwardArguments(t *testing.T) {
	for _, src := range []string{
		byteArgumentReader + `skip = fn(text: String) Int { 3 }
main = fx() _ {
    debug(probe("x", 0))
    debug(skip("y"))
}`,
		byteArgumentReader + `relay = fn(s: String) Int { probe(s, 0) }
main = fx() _ { debug(relay("Z")) }`,
	} {
		p, g := executableFixture(t, map[string]string{"app.tup": src})
		if prog, err := LowerExecutable(p, g); err != nil || !prog.Bytes.Valid() || len(prog.Functions) != 3 {
			t.Errorf("%s: %v\n%s", src, err, prog.Dump())
		}
	}
}
