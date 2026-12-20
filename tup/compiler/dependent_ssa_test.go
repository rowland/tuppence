package compiler

import (
	"testing"

	"github.com/rowland/tuppence/tup/ir"
)

func TestStringLoopGuardSSA(t *testing.T) {
	const src = `convert = fn(x: Int, base: Int) String {
    zero = Int(0)
    if x == zero { return "0" }
    digits = "0123456789ABCDEF"
    max_chars = base + 0
    reversed, _, count = for acc, n, size = (array(Byte, max_chars), x, 0); n != zero {
        digit = n.mod(base).abs().int()
        b = digits[digit] || { return "invalid digit access" }
        (acc << b, n / base, size + 1)
    }
    source = String(reversed)
    ordered, _ = for out, remaining = (array(Byte, max_chars), count); remaining > 0 {
        i = remaining - 1
        next = source[i] || { return "invalid digit access" }
        (out << next, i)
    }
    String(ordered)
}
read = fn(text: String, i: Int) Int {
    b = text[i] || { return -1 }
    int(b)
}
main = fx() _ { debug(read(convert(Int(-123), 10), 0)) }`
	p, g := executableFixture(t, map[string]string{"app.tup": src})
	prog, err := LowerExecutable(p, g)
	if err != nil {
		t.Fatal(err)
	}
	if err := ir.VerifySSA(prog); err != nil {
		t.Fatal(err)
	}
	for _, fn := range prog.Functions {
		if len(fn.Blocks) < 3 {
			continue
		}
		entry, yes, no := fn.Blocks[0], fn.Blocks[1], fn.Blocks[2]
		if len(yes.Instructions) != 1 || string(yes.Instructions[0].Bytes) != "0" {
			continue
		}
		if entry.Branch == nil || entry.Branch.True.Target != yes.ID || entry.Branch.False.Target != no.ID ||
			yes.Return.Value != yes.Instructions[0].Result.ID || no.Jump == nil || len(no.Instructions) == 0 || string(no.Instructions[0].Bytes) != "0123456789ABCDEF" {
			t.Fatal(fn.Blocks)
		}
		return
	}
	t.Fatal("missing early return")
}

func TestDependentStringLoopsSSA(t *testing.T) {
	const src = `flip = fn(n: Int) String {
    digits = "AB"
    cap = n + 1
    reversed, count = for acc, size = (array(Byte, cap), 0); size < n {
        digit = size + 0
        b = digits[digit] || { return "!" }
        (acc << b, size + 1)
    }
    source = String(reversed)
    ordered, _ = for out, remaining = (array(Byte, cap), count); remaining > 0 {
        i = remaining - 1
        next = source[i] || { return "?" }
        (out << next, i)
    }
    String(ordered)
}
read = fn(text: String, i: Int) Int {
    b = text[i] || { return -1 }
    int(b)
}
main = fx() _ { debug(read(flip(2), 0)) }`
	p, g := executableFixture(t, map[string]string{"app.tup": src})
	prog, err := LowerExecutable(p, g)
	if err != nil {
		t.Fatal(err)
	}
	if err := ir.VerifySSA(prog); err != nil {
		t.Fatal(err)
	}
	found := 0
	for _, fn := range prog.Functions {
		var headers []ir.SSABlock
		var packs, reserves, indexes []ir.SSAInstruction
		for _, b := range fn.Blocks {
			if len(b.Parameters) == 2 && b.Parameters[0].Type == prog.ByteArray && b.Branch != nil {
				headers = append(headers, b)
			}
			for _, op := range b.Instructions {
				switch op.Op {
				case ir.SSAReserveBytes:
					reserves = append(reserves, op)
				case ir.SSAPackBytes:
					packs = append(packs, op)
				case ir.SSAIndexBytesI64:
					indexes = append(indexes, op)
				}
			}
		}
		if len(packs) == 0 {
			continue
		}
		found++
		if len(headers) != 2 || len(packs) != 2 || len(reserves) != 2 || len(indexes) != 2 {
			t.Fatalf("missing stages: %+v", fn.Blocks)
		}
		for i, h := range headers {
			if packs[i].Args[0] != h.Parameters[0].ID {
				t.Fatalf("stage %d packed wrong array", i)
			}
		}
		if reserves[0].Args[0] != reserves[1].Args[0] || indexes[1].Args[0] != packs[0].Result.ID {
			t.Fatal("lost capacity or packed source")
		}
		linked := false
		for _, b := range fn.Blocks {
			if b.ID == headers[0].Branch.False.Target && b.Jump != nil && b.Jump.Target == headers[1].ID && b.Jump.Args[0] == reserves[1].Result.ID && b.Jump.Args[1] == headers[0].Parameters[1].ID {
				linked = true
			}
		}
		if !linked {
			t.Fatal("second stage must start with fresh array and first stage count")
		}
	}
	if found != 1 {
		t.Fatalf("got %d packing functions, want one", found)
	}
}
