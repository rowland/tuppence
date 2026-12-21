package main

import (
	"fmt"
	"testing"
)

func TestArrayUpdateStepLocalNative(t *testing.T) {
	const program = `push[a] = fn(xs: []a, item: a) []a { %s(x: item, xs: xs) }
copy = fn(n: Int) String {
    text = "AB"
    _, result = for i, out = (0, array(Byte, 1)); i < n {
        pos = i + 0
        b = text[pos] || { return "!" }
        %s
    }
    String(result)
}
` + stringLoopReader + `main = fx() _ {
    empty = copy(0)
    debug(read(empty, 0))
    value = copy(2)
    debug(read(value, 0))
    debug(read(value, 1))
    debug(read(value, 2))
    failed = copy(3)
    debug(read(failed, 0))
    debug(read(failed, 1))
}`
	for _, dir := range []struct{ name, op, shift, bytes string }{
		{"append", "shl", "out << b", "65\n66\n"},
		{"prepend", "shr", "out >> b", "66\n65\n"},
	} {
		for _, form := range []struct{ name, update string }{
			{"positional", "push(out, b)"},
			{"named", "push(item: b, xs: out)"},
			{"ufcs", "out.push(item: b)"},
			{"operator", dir.shift},
		} {
			check := func(name, body string) {
				t.Run(dir.name+"/"+form.name+"/"+name, func(t *testing.T) {
					checkEmbedded(t, fmt.Sprintf(program, dir.op, body), "-1\n"+dir.bytes+"-1\n33\n-1\n")
				})
			}
			bound := "next = " + form.update + "\n        "
			check("inline", "(i + 1, "+form.update+")")
			check("bound", bound+"(i + 1, next)")
			// Alias handling is independent of the update spelling.
			if form.name == "named" {
				alias := bound + "alias = next\n        "
				check("alias", alias+"(i + 1, alias)")
				check("two-hop", alias+"again = alias\n        (i + 1, again)")
			}
		}
	}
}
