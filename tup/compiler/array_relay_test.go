package compiler

import (
	"github.com/rowland/tuppence/tup/ir"
	"strings"
	"testing"
)

func TestArrayRelayLowering(t *testing.T) {
	for _, tc := range []struct {
		body string
		want ir.SSAOpcode
	}{
		{"shl(xs, item)", ir.SSAAppendByte}, {"xs.shr(item)", ir.SSAPrependByte}, {"xs << item", ir.SSAAppendByte}, {"return xs >> item", ir.SSAPrependByte}, {"xs", 0}, {"outer(xs, item)", 0}, {"discard = shl(xs,item)\nshr(xs,item)", 0},
	} {
		t.Run(tc.body, func(t *testing.T) {
			src := `outer = fn(data: []Byte, value: Byte) []Byte { inner(data,value) }
inner = fn(xs: []Byte, item: Byte) []Byte { ` + tc.body + ` }
` + byteArgumentReader + strings.Replace(updateLoopSource, "out << b", "outer(out, b)", 1)
			p, g := executableFixture(t, map[string]string{"app.tup": src})
			s, err := LowerExecutable(p, g)
			if tc.want == 0 {
				if err == nil || len(s.Functions) != 0 {
					t.Fatal("published unsupported relay", err)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			seen := 0
			for _, fn := range s.Functions {
				for _, b := range fn.Blocks {
					for _, ins := range b.Instructions {
						if ins.Op == ir.SSAAppendByte || ins.Op == ir.SSAPrependByte {
							if ins.Op != tc.want {
								t.Fatal(ins)
							}
							seen++
						}
					}
				}
			}
			if seen != 1 {
				t.Fatalf("got %d byte updates", seen)
			}
		})
	}
}
